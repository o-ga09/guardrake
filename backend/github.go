package main

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// pullRequest is one that was opened.
type pullRequest struct {
	Number int    `json:"number"`
	URL    string `json:"html_url"`
}

// tokenScope selects the least-privilege permission set requested for a GitHub
// App installation token.
type tokenScope int

const (
	// tokenReadContents reads repository contents to archive a workspace.
	tokenReadContents tokenScope = iota
	// tokenWritePR pushes a branch and opens or updates a pull request.
	tokenWritePR
	// tokenReadAutofix reads CI check runs, Actions logs, and pull request reviews.
	tokenReadAutofix
)

const (
	// checkLogMaxDownload bounds how much of one job log is downloaded.
	checkLogMaxDownload = 2 << 20
	// checkLogHead and checkLogTail keep the start and end of a failed check log.
	checkLogHead       = 2000
	checkLogTail       = 6000
	reviewCommentLimit = 4000
)

// failedCheck is a failed GitHub check run and its sanitized log summary.
type failedCheck struct {
	ID         int64
	Name       string
	Conclusion string
	Log        string
}

// reviewComment is a pull request review or inline review comment.
type reviewComment struct {
	Author            string
	AuthorType        string
	AuthorAssociation string
	Path              string
	Line              int
	State             string
	Body              string
}

// codeHost is where the repositories are.
type codeHost interface {
	// Token returns a credential for one repository with the requested scope.
	Token(ctx context.Context, repo string, scope tokenScope) (string, error)
	// Remote is the URL git fetches the repository from.
	Remote(repo string) string
	// FindPullRequest returns the pull request of a branch, if there is one.
	FindPullRequest(ctx context.Context, token, repo, head string) (*pullRequest, error)
	OpenPullRequest(ctx context.Context, token, repo, head, base, title, body string) (*pullRequest, error)
	// FailedChecks returns failed check runs on sha with masked, truncated logs.
	FailedChecks(ctx context.Context, token, repo, sha string) ([]failedCheck, error)
	// ReviewComments returns non-empty reviews and inline comments on pr.
	ReviewComments(ctx context.Context, token, repo string, pr int) ([]reviewComment, error)
	// PullRequestHead returns the current head commit SHA of pr.
	PullRequestHead(ctx context.Context, token, repo string, pr int) (string, error)
}

// githubApp acts as an installation of a GitHub App.
type githubApp struct {
	appID      string
	privateKey func(ctx context.Context) (string, error)
	apiURL     string
	gitURL     string
	now        func() time.Time
}

var errNoApp = errors.New("the GitHub App is not registered")

func (g *githubApp) Remote(repo string) string { return g.gitURL + "/" + repo + ".git" }

// jwt signs the identity of the App, which GitHub takes for up to ten minutes.
func (g *githubApp) jwt(ctx context.Context) (string, error) {
	if g.appID == "" {
		return "", errNoApp
	}
	text, err := g.privateKey(ctx)
	if err != nil {
		return "", fmt.Errorf("%w: read the private key: %w", errNoApp, err)
	}
	block, _ := pem.Decode([]byte(text))
	if block == nil {
		return "", errors.New("the private key of the GitHub App is not PEM")
	}
	key, err := x509.ParsePKCS1PrivateKey(block.Bytes)
	if err != nil {
		return "", fmt.Errorf("read the private key: %w", err)
	}
	encode := base64.RawURLEncoding.EncodeToString
	claims, err := json.Marshal(map[string]any{
		// Backdated for a clock that runs ahead of GitHub's.
		"iat": g.now().Add(-time.Minute).Unix(),
		"exp": g.now().Add(9 * time.Minute).Unix(),
		"iss": g.appID,
	})
	if err != nil {
		return "", err
	}
	signed := encode([]byte(`{"alg":"RS256","typ":"JWT"}`)) + "." + encode(claims)
	sum := sha256.Sum256([]byte(signed))
	signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum[:])
	if err != nil {
		return "", err
	}
	return signed + "." + encode(signature), nil
}

func (g *githubApp) call(ctx context.Context, method, path, token string, in, out any) error {
	var body io.Reader
	if in != nil {
		data, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, g.apiURL+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		message, _ := io.ReadAll(io.LimitReader(res.Body, 1024))
		return fmt.Errorf("GitHub %s %s: %d: %s", method, path, res.StatusCode, message)
	}
	return json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(out)
}

// Token asks for no more than the call needs, on the one repository.
func (g *githubApp) Token(ctx context.Context, repo string, scope tokenScope) (string, error) {
	jwt, err := g.jwt(ctx)
	if err != nil {
		return "", err
	}
	var installation struct {
		ID int64 `json:"id"`
	}
	if err := g.call(ctx, http.MethodGet, "/repos/"+repo+"/installation", jwt, nil, &installation); err != nil {
		return "", err
	}
	var permissions map[string]string
	switch scope {
	case tokenReadContents:
		permissions = map[string]string{"contents": "read"}
	case tokenWritePR:
		permissions = map[string]string{"contents": "write", "pull_requests": "write"}
	case tokenReadAutofix:
		permissions = map[string]string{"checks": "read", "actions": "read", "pull_requests": "read"}
	default:
		return "", fmt.Errorf("unknown token scope %d", scope)
	}
	_, name, _ := strings.Cut(repo, "/")
	var out struct {
		Token string `json:"token"`
	}
	path := "/app/installations/" + strconv.FormatInt(installation.ID, 10) + "/access_tokens"
	err = g.call(ctx, http.MethodPost, path, jwt, map[string]any{"repositories": []string{name}, "permissions": permissions}, &out)
	return out.Token, err
}

func (g *githubApp) FindPullRequest(ctx context.Context, token, repo, head string) (*pullRequest, error) {
	owner, _, _ := strings.Cut(repo, "/")
	var out []pullRequest
	query := url.Values{"head": {owner + ":" + head}, "state": {"all"}}
	if err := g.call(ctx, http.MethodGet, "/repos/"+repo+"/pulls?"+query.Encode(), token, nil, &out); err != nil || len(out) == 0 {
		return nil, err
	}
	return &out[0], nil
}

func (g *githubApp) OpenPullRequest(ctx context.Context, token, repo, head, base, title, body string) (*pullRequest, error) {
	var out pullRequest
	err := g.call(ctx, http.MethodPost, "/repos/"+repo+"/pulls", token,
		map[string]string{"head": head, "base": base, "title": title, "body": body}, &out)
	return &out, err
}

var logHTTPClient = &http.Client{
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return errors.New("too many redirects")
		}
		if len(via) > 0 && req.URL.Host != via[0].URL.Host {
			req.Header.Del("Authorization")
		}
		return nil
	},
}

// callText reads a plain-text endpoint (such as Actions job logs), returning
// ok=false on 404/410 so callers can fall back to check run output.
func (g *githubApp) callText(ctx context.Context, path, token string) (string, bool, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, g.apiURL+path, nil)
	if err != nil {
		return "", false, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	res, err := logHTTPClient.Do(req)
	if err != nil {
		return "", false, err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusGone {
		return "", false, nil
	}
	if res.StatusCode >= 300 {
		message, _ := io.ReadAll(io.LimitReader(res.Body, 1024))
		return "", false, fmt.Errorf("GitHub GET %s: %d: %s", path, res.StatusCode, message)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, checkLogMaxDownload))
	return string(data), err == nil, err
}

func trimHeadTail(s string, head, tail int) string {
	r := []rune(s)
	if len(r) <= head+tail {
		return s
	}
	return string(r[:head]) + "\n...(省略)...\n" + string(r[len(r)-tail:])
}

func sanitizeCheckLog(raw string) string {
	return trimHeadTail(secretPattern.ReplaceAllString(raw, "***"), checkLogHead, checkLogTail)
}

func sanitizeReviewBody(raw string) string {
	return trimHeadTail(secretPattern.ReplaceAllString(raw, "***"), reviewCommentLimit/2, reviewCommentLimit/2)
}

func (g *githubApp) FailedChecks(ctx context.Context, token, repo, sha string) ([]failedCheck, error) {
	var resp struct {
		CheckRuns []struct {
			ID         int64  `json:"id"`
			Name       string `json:"name"`
			Conclusion string `json:"conclusion"`
			Output     struct {
				Title   string `json:"title"`
				Summary string `json:"summary"`
				Text    string `json:"text"`
			} `json:"output"`
		} `json:"check_runs"`
	}
	path := "/repos/" + repo + "/commits/" + url.PathEscape(sha) + "/check-runs?per_page=100"
	if err := g.call(ctx, http.MethodGet, path, token, nil, &resp); err != nil {
		return nil, err
	}
	var failed []failedCheck
	for _, run := range resp.CheckRuns {
		if run.Conclusion != "failure" && run.Conclusion != "timed_out" {
			continue
		}
		logPath := "/repos/" + repo + "/actions/jobs/" + strconv.FormatInt(run.ID, 10) + "/logs"
		raw, ok, err := g.callText(ctx, logPath, token)
		if err != nil {
			return nil, err
		}
		if !ok {
			var parts []string
			for _, p := range []string{run.Output.Title, run.Output.Summary, run.Output.Text} {
				if t := strings.TrimSpace(p); t != "" {
					parts = append(parts, t)
				}
			}
			raw = strings.Join(parts, "\n")
		}
		failed = append(failed, failedCheck{
			ID:         run.ID,
			Name:       run.Name,
			Conclusion: run.Conclusion,
			Log:        sanitizeCheckLog(raw),
		})
	}
	return failed, nil
}

func (g *githubApp) ReviewComments(ctx context.Context, token, repo string, pr int) ([]reviewComment, error) {
	prPath := "/repos/" + repo + "/pulls/" + strconv.Itoa(pr)
	var reviews []struct {
		User struct {
			Login string `json:"login"`
			Type  string `json:"type"`
		} `json:"user"`
		Body              string `json:"body"`
		State             string `json:"state"`
		AuthorAssociation string `json:"author_association"`
	}
	if err := g.call(ctx, http.MethodGet, prPath+"/reviews?per_page=100", token, nil, &reviews); err != nil {
		return nil, err
	}
	var comments []struct {
		User struct {
			Login string `json:"login"`
			Type  string `json:"type"`
		} `json:"user"`
		Body              string `json:"body"`
		Path              string `json:"path"`
		Line              int    `json:"line"`
		OriginalLine      int    `json:"original_line"`
		AuthorAssociation string `json:"author_association"`
	}
	if err := g.call(ctx, http.MethodGet, prPath+"/comments?per_page=100", token, nil, &comments); err != nil {
		return nil, err
	}
	var out []reviewComment
	for _, r := range reviews {
		if strings.TrimSpace(r.Body) == "" {
			continue
		}
		out = append(out, reviewComment{
			Author:            r.User.Login,
			AuthorType:        r.User.Type,
			AuthorAssociation: r.AuthorAssociation,
			State:             r.State,
			Body:              sanitizeReviewBody(r.Body),
		})
	}
	for _, c := range comments {
		if strings.TrimSpace(c.Body) == "" {
			continue
		}
		line := c.Line
		if line == 0 {
			line = c.OriginalLine
		}
		out = append(out, reviewComment{
			Author:            c.User.Login,
			AuthorType:        c.User.Type,
			AuthorAssociation: c.AuthorAssociation,
			Path:              c.Path,
			Line:              line,
			Body:              sanitizeReviewBody(c.Body),
		})
	}
	return out, nil
}

func (g *githubApp) PullRequestHead(ctx context.Context, token, repo string, pr int) (string, error) {
	var out struct {
		Head struct {
			SHA string `json:"sha"`
		} `json:"head"`
	}
	path := "/repos/" + repo + "/pulls/" + strconv.Itoa(pr)
	if err := g.call(ctx, http.MethodGet, path, token, nil, &out); err != nil {
		return "", err
	}
	if out.Head.SHA == "" {
		return "", fmt.Errorf("GitHub PR #%d has no head sha", pr)
	}
	return out.Head.SHA, nil
}
