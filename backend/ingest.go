package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/aws/aws-lambda-go/events"
)

const (
	// githubLabel on an issue asks for a task, and so does a comment that
	// begins with githubCommand.
	githubLabel   = "guardrake"
	githubCommand = "/guardrake"
	// slackTolerance is how old a signed request of Slack may be.
	slackTolerance = 5 * time.Minute

	secretGitHub = "github"
	secretSlack  = "slack"
)

// githubTrusted are the authors whose comments are requests: anyone can comment
// on a public repository, and a task costs money and reads the code.
var githubTrusted = []string{"OWNER", "MEMBER", "COLLABORATOR"}

// ingest verifies requests, gives them one form and queues them.
type ingest struct {
	store taskStore
	queue queue
	// repos are the repositories a task may work on.
	repos []string
	// secret returns the signing secret of a source.
	secret func(ctx context.Context, name string) (string, error)
	now    func() time.Time
}

type httpResponse = events.APIGatewayV2HTTPResponse

func reply(code int, body string) httpResponse {
	return httpResponse{StatusCode: code, Body: body}
}

func (i *ingest) handle(ctx context.Context, req events.APIGatewayV2HTTPRequest) (httpResponse, error) {
	body := []byte(req.Body)
	if req.IsBase64Encoded {
		var err error
		if body, err = base64.StdEncoding.DecodeString(req.Body); err != nil {
			return reply(http.StatusBadRequest, "bad body"), nil
		}
	}
	if req.RequestContext.HTTP.Method != http.MethodPost {
		return reply(http.StatusMethodNotAllowed, "use POST"), nil
	}
	switch req.RawPath {
	case "/webhooks/github":
		return i.github(ctx, req.Headers, body)
	case "/webhooks/slack":
		return i.slack(ctx, req.Headers, body)
	case "/tasks":
		return i.web(ctx, req, body)
	}
	return reply(http.StatusNotFound, "not found"), nil
}

// signed reports whether signature is prefix followed by the HMAC of message
// with the secret of the source.
func (i *ingest) signed(ctx context.Context, source, prefix, signature string, message []byte) (bool, error) {
	secret, err := i.secret(ctx, source)
	if err != nil {
		return false, fmt.Errorf("signing secret of %s: %w", source, err)
	}
	if secret == "" {
		return false, errors.New("empty signing secret of " + source)
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(message)
	return hmac.Equal([]byte(signature), []byte(prefix+hex.EncodeToString(mac.Sum(nil)))), nil
}

func (i *ingest) github(ctx context.Context, headers map[string]string, body []byte) (httpResponse, error) {
	ok, err := i.signed(ctx, secretGitHub, "sha256=", headers["x-hub-signature-256"], body)
	if err != nil || !ok {
		return reply(http.StatusUnauthorized, "bad signature"), err
	}
	var e struct {
		Action string `json:"action"`
		Label  struct {
			Name string `json:"name"`
		} `json:"label"`
		Repository struct {
			FullName      string `json:"full_name"`
			DefaultBranch string `json:"default_branch"`
		} `json:"repository"`
		Issue struct {
			Number      int       `json:"number"`
			Title       string    `json:"title"`
			Body        string    `json:"body"`
			PullRequest *struct{} `json:"pull_request"`
		} `json:"issue"`
		Comment struct {
			Body              string `json:"body"`
			AuthorAssociation string `json:"author_association"`
		} `json:"comment"`
	}
	if err := json.Unmarshal(body, &e); err != nil {
		return reply(http.StatusBadRequest, "bad JSON"), nil
	}
	var prompt string
	// The payload of a comment on a pull request does not name its branch, so
	// only issues are taken.
	switch event := headers["x-github-event"]; {
	case e.Issue.PullRequest != nil:
	case event == "issues" && e.Action == "labeled" && e.Label.Name == githubLabel:
		prompt = strings.TrimSpace(e.Issue.Title + "\n\n" + e.Issue.Body)
	case event == "issue_comment" && e.Action == "created" && slices.Contains(githubTrusted, e.Comment.AuthorAssociation):
		if rest, ok := strings.CutPrefix(e.Comment.Body, githubCommand+" "); ok {
			prompt = strings.TrimSpace(rest)
		}
	}
	return i.accept(ctx, "github:"+headers["x-github-delivery"], Request{
		SourceChannel: "github",
		SourceMetadata: SourceMetadata{
			Repo:        e.Repository.FullName,
			Branch:      e.Repository.DefaultBranch,
			IssueNumber: e.Issue.Number,
		},
		UserPrompt: prompt,
	})
}

func (i *ingest) slack(ctx context.Context, headers map[string]string, body []byte) (httpResponse, error) {
	ts := headers["x-slack-request-timestamp"]
	seconds, err := strconv.ParseInt(ts, 10, 64)
	if err != nil || i.now().Sub(time.Unix(seconds, 0)).Abs() > slackTolerance {
		return reply(http.StatusUnauthorized, "bad timestamp"), nil
	}
	ok, err := i.signed(ctx, secretSlack, "v0=", headers["x-slack-signature"], []byte("v0:"+ts+":"+string(body)))
	if err != nil || !ok {
		return reply(http.StatusUnauthorized, "bad signature"), err
	}
	var e struct {
		Type      string `json:"type"`
		Challenge string `json:"challenge"`
		EventID   string `json:"event_id"`
		Event     struct {
			Type     string `json:"type"`
			Text     string `json:"text"`
			TS       string `json:"ts"`
			ThreadTS string `json:"thread_ts"`
		} `json:"event"`
	}
	if err := json.Unmarshal(body, &e); err != nil {
		return reply(http.StatusBadRequest, "bad JSON"), nil
	}
	if e.Type == "url_verification" {
		return reply(http.StatusOK, e.Challenge), nil
	}
	// The text is "<@bot> owner/repo[@branch] request".
	fields := strings.Fields(e.Event.Text)
	if e.Event.Type != "app_mention" || len(fields) < 3 {
		return reply(http.StatusOK, "ignored"), nil
	}
	repo, branch, ok := strings.Cut(fields[1], "@")
	if !ok {
		branch = "main"
	}
	_, prompt, _ := strings.Cut(e.Event.Text, fields[1])
	thread := e.Event.ThreadTS
	if thread == "" {
		thread = e.Event.TS
	}
	return i.accept(ctx, "slack:"+e.EventID, Request{
		SourceChannel:  "slack",
		SourceMetadata: SourceMetadata{Repo: repo, Branch: branch, SlackThreadTS: thread},
		UserPrompt:     strings.TrimSpace(prompt),
	})
}

// web takes a request that API Gateway has authorized with IAM.
func (i *ingest) web(ctx context.Context, req events.APIGatewayV2HTTPRequest, body []byte) (httpResponse, error) {
	if a := req.RequestContext.Authorizer; a == nil || a.IAM == nil {
		return reply(http.StatusUnauthorized, "not authorized"), nil
	}
	var in struct {
		Repo           string `json:"repo"`
		Branch         string `json:"branch"`
		Prompt         string `json:"prompt"`
		TimeoutMinutes int    `json:"timeout_minutes"`
	}
	if err := json.Unmarshal(body, &in); err != nil || in.Prompt == "" {
		return reply(http.StatusBadRequest, "repo and prompt are required"), nil
	}
	if in.Branch == "" {
		in.Branch = "main"
	}
	return i.accept(ctx, "web:"+req.RequestContext.RequestID, Request{
		SourceChannel:  "web",
		SourceMetadata: SourceMetadata{Repo: in.Repo, Branch: in.Branch},
		UserPrompt:     in.Prompt,
		TimeoutMinutes: in.TimeoutMinutes,
	})
}

// accept queues a request once per delivery. An event without a prompt or of
// another repository is answered with 200, so that the source does not send it
// again.
func (i *ingest) accept(ctx context.Context, delivery string, r Request) (_ httpResponse, err error) {
	if r.UserPrompt == "" || !slices.Contains(i.repos, r.SourceMetadata.Repo) {
		return reply(http.StatusOK, "ignored"), nil
	}
	first, err := i.store.Claim(ctx, delivery)
	if err != nil {
		return httpResponse{}, err
	}
	if !first {
		return reply(http.StatusOK, "duplicate"), nil
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, i.store.Release(context.WithoutCancel(ctx), delivery))
		}
	}()
	if r.TaskID, err = i.store.NextID(ctx); err != nil {
		return httpResponse{}, err
	}
	r.Status = "pending"
	body, err := json.Marshal(r)
	if err != nil {
		return httpResponse{}, err
	}
	if err = i.store.Create(ctx, r); err != nil {
		return httpResponse{}, err
	}
	if err = i.queue.Send(ctx, string(body)); err != nil {
		return httpResponse{}, err
	}
	return reply(http.StatusAccepted, r.TaskID), nil
}
