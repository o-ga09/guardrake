package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-lambda-go/events"
)

var testNow = time.Unix(1_800_000_000, 0)

func sign(secret, body string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(body))
	return hex.EncodeToString(mac.Sum(nil))
}

func newIngest() (*ingest, *fakeStore, *fakeFlow) {
	store, fl := newFakeStore(), &fakeFlow{}
	return &ingest{
		store:    store,
		flow:     fl,
		settings: store,
		repos:    []string{"o-ga09/sample"},
		secret:   func(_ context.Context, name string) (string, error) { return name + "-secret", nil },
		now:      func() time.Time { return testNow },
	}, store, fl
}

func httpRequest(path, body string, headers map[string]string) events.APIGatewayV2HTTPRequest {
	req := events.APIGatewayV2HTTPRequest{RawPath: path, Body: body, Headers: headers}
	req.RequestContext.HTTP.Method = "POST"
	return req
}

func githubRequest(event, body string) events.APIGatewayV2HTTPRequest {
	return httpRequest("/webhooks/github", body, map[string]string{
		"x-github-event":      event,
		"x-github-delivery":   "delivery-1",
		"x-hub-signature-256": "sha256=" + sign("github-secret", body),
	})
}

func slackRequest(body string, at time.Time) events.APIGatewayV2HTTPRequest {
	ts := strconv.FormatInt(at.Unix(), 10)
	return httpRequest("/webhooks/slack", body, map[string]string{
		"x-slack-request-timestamp": ts,
		"x-slack-signature":         "v0=" + sign("slack-secret", "v0:"+ts+":"+body),
	})
}

func handle(t *testing.T, i *ingest, req events.APIGatewayV2HTTPRequest) events.APIGatewayV2HTTPResponse {
	t.Helper()
	res, err := i.handle(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

const labeled = `{"action":"labeled","label":{"name":"guardrake"},
"repository":{"full_name":"o-ga09/sample","default_branch":"main"},
"issue":{"number":84,"title":"Fix offset","body":"page 0"}}`

func comment(association, body string) string {
	b, _ := json.Marshal(map[string]any{
		"action":     "created",
		"repository": map[string]any{"full_name": "o-ga09/sample", "default_branch": "main"},
		"issue":      map[string]any{"number": 84},
		"comment":    map[string]any{"body": body, "author_association": association},
	})
	return string(b)
}

func TestGitHubLabelStartsAFlow(t *testing.T) {
	i, store, fl := newIngest()
	if res := handle(t, i, githubRequest("issues", labeled)); res.StatusCode != 202 {
		t.Fatalf("status %d: %s", res.StatusCode, res.Body)
	}
	if len(fl.started) != 1 {
		t.Fatalf("%d executions", len(fl.started))
	}
	if fl.started[0].Input.TaskID != "task_1" || fl.started[0].Name != executionName("github:delivery-1") {
		t.Errorf("started %+v", fl.started[0])
	}
	r := store.records["task_1"]
	if r.SourceChannel != "github" || r.UserPrompt != "Fix offset\n\npage 0" || r.Permission != permissionAsk {
		t.Errorf("record %+v", r)
	}
	if r.Repo != "o-ga09/sample" || r.Branch != "main" || r.IssueNumber != 84 {
		t.Errorf("metadata %+v", r)
	}
	if store.status["task_1"] != statusQueued {
		t.Errorf("status %q", store.status["task_1"])
	}
}

func TestGitHubCommentOfACollaboratorStartsAFlow(t *testing.T) {
	i, store, fl := newIngest()
	handle(t, i, githubRequest("issue_comment", comment("COLLABORATOR", "/guardrake add a test")))
	if len(fl.started) != 1 || store.records["task_1"].UserPrompt != "add a test" {
		t.Errorf("started %+v, record %+v", fl.started, store.records["task_1"])
	}
}

func TestGitHubEventsThatAreNotRequests(t *testing.T) {
	for name, req := range map[string]events.APIGatewayV2HTTPRequest{
		"comment of a stranger": githubRequest("issue_comment", comment("NONE", "/guardrake do it")),
		"ordinary comment":      githubRequest("issue_comment", comment("OWNER", "looks good")),
		"ping":                  githubRequest("ping", `{}`),
		"other repository": githubRequest("issues", `{"action":"labeled","label":{"name":"guardrake"},
"repository":{"full_name":"someone/else","default_branch":"main"},"issue":{"number":1,"title":"x"}}`),
	} {
		i, _, fl := newIngest()
		if res := handle(t, i, req); res.StatusCode != 200 || len(fl.started) != 0 {
			t.Errorf("%s: status %d, %d executions", name, res.StatusCode, len(fl.started))
		}
	}
}

func TestBadSignaturesAreRefused(t *testing.T) {
	forged := githubRequest("issues", labeled)
	forged.Headers["x-hub-signature-256"] = "sha256=" + sign("wrong", labeled)
	old := slackRequest(`{}`, testNow.Add(-6*time.Minute))
	for name, req := range map[string]events.APIGatewayV2HTTPRequest{
		"github":          forged,
		"replay of slack": old,
		"unsigned github": httpRequest("/webhooks/github", labeled, nil),
		"unsigned slack":  httpRequest("/webhooks/slack", `{}`, nil),
	} {
		i, _, fl := newIngest()
		if res := handle(t, i, req); res.StatusCode != 401 || len(fl.started) != 0 {
			t.Errorf("%s: status %d, %d executions", name, res.StatusCode, len(fl.started))
		}
	}
}

func TestSlackMentionStartsAFlow(t *testing.T) {
	i, store, fl := newIngest()
	body := `{"type":"event_callback","event_id":"Ev1","event":{"type":"app_mention",
"text":"<@U1> o-ga09/sample@develop fix the offset","ts":"1718293.001"}}`
	if res := handle(t, i, slackRequest(body, testNow)); res.StatusCode != 202 {
		t.Fatalf("status %d: %s", res.StatusCode, res.Body)
	}
	if len(fl.started) != 1 || fl.started[0].Input.TaskID != "task_1" {
		t.Fatalf("started %+v", fl.started)
	}
	r := store.records["task_1"]
	if r.UserPrompt != "fix the offset" || r.Branch != "develop" || r.SlackThreadTS != "1718293.001" || r.Permission != permissionAsk {
		t.Errorf("record %+v", r)
	}
}

func TestSlackURLVerification(t *testing.T) {
	i, _, _ := newIngest()
	res := handle(t, i, slackRequest(`{"type":"url_verification","challenge":"abc"}`, testNow))
	if res.StatusCode != 200 || res.Body != "abc" {
		t.Errorf("status %d body %q", res.StatusCode, res.Body)
	}
}

func TestADeliveryIsStartedOnce(t *testing.T) {
	i, _, fl := newIngest()
	handle(t, i, githubRequest("issues", labeled))
	handle(t, i, githubRequest("issues", labeled))
	if len(fl.started) != 1 {
		t.Errorf("%d executions", len(fl.started))
	}
}

func TestADeliveryCanBeRepeatedAfterAFailure(t *testing.T) {
	i, _, fl := newIngest()
	fl.startErr = errors.New("unavailable")
	if _, err := i.handle(context.Background(), githubRequest("issues", labeled)); err == nil {
		t.Fatal("no error")
	}
	fl.startErr = nil
	handle(t, i, githubRequest("issues", labeled))
	if len(fl.started) != 1 {
		t.Error("the repeated delivery was dropped")
	}
}

func TestExecutionNameIsDeterministicAndValid(t *testing.T) {
	valid := regexp.MustCompile(`^[0-9A-Za-z_-]{1,80}$`)
	for _, delivery := range []string{"", "github:delivery-1", "web:" + strings.Repeat("a/b:", 40)} {
		name := executionName(delivery)
		if !valid.MatchString(name) {
			t.Errorf("%q -> %q invalid", delivery, name)
		}
		if name != executionName(delivery) {
			t.Errorf("%q is not deterministic", delivery)
		}
	}
	if executionName("github:a") == executionName("github:b") {
		t.Error("different deliveries produced the same execution name")
	}
}
