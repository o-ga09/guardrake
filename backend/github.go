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

// codeHost is where the repositories are.
type codeHost interface {
	// Token returns a credential for one repository, to read it or to write.
	Token(ctx context.Context, repo string, write bool) (string, error)
	// Remote is the URL git fetches the repository from.
	Remote(repo string) string
	// FindPullRequest returns the pull request of a branch, if there is one.
	FindPullRequest(ctx context.Context, token, repo, head string) (*pullRequest, error)
	OpenPullRequest(ctx context.Context, token, repo, head, base, title, body string) (*pullRequest, error)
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
func (g *githubApp) Token(ctx context.Context, repo string, write bool) (string, error) {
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
	permissions := map[string]string{"contents": "read"}
	if write {
		permissions = map[string]string{"contents": "write", "pull_requests": "write"}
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
