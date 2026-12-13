package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strconv"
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

func newIngest() (*ingest, *fakeStore, *fakeQueue) {
	store, queue := newFakeStore(), &fakeQueue{}
	return &ingest{
		store:  store,
		queue:  queue,
		repos:  []string{"o-ga09/sample"},
		secret: func(_ context.Context, name string) (string, error) { return name + "-secret", nil },
		now:    func() time.Time { return testNow },
	}, store, queue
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

func sent(t *testing.T, q *fakeQueue) []Request {
	t.Helper()
	var out []Request
	for _, body := range q.bodies {
		var r Request
		if err := json.Unmarshal([]byte(body), &r); err != nil {
			t.Fatal(err)
		}
		out = append(out, r)
	}
	return out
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

func TestGitHubLabelQueuesATask(t *testing.T) {
	i, store, queue := newIngest()
	if res := handle(t, i, githubRequest("issues", labeled)); res.StatusCode != 202 {
		t.Fatalf("status %d: %s", res.StatusCode, res.Body)
	}
	got := sent(t, queue)
	if len(got) != 1 {
		t.Fatalf("%d messages", len(got))
	}
	r := got[0]
	if r.TaskID != "task_1" || r.SourceChannel != "github" || r.Status != "pending" || r.UserPrompt != "Fix offset\n\npage 0" {
		t.Errorf("request %+v", r)
	}
	if m := r.SourceMetadata; m.Repo != "o-ga09/sample" || m.Branch != "main" || m.IssueNumber != 84 {
		t.Errorf("metadata %+v", m)
	}
	if store.status["task_1"] != statusQueued {
		t.Errorf("status %q", store.status["task_1"])
	}
}

func TestGitHubCommentOfACollaboratorQueuesATask(t *testing.T) {
	i, _, queue := newIngest()
	handle(t, i, githubRequest("issue_comment", comment("COLLABORATOR", "/guardrake add a test")))
	if got := sent(t, queue); len(got) != 1 || got[0].UserPrompt != "add a test" {
		t.Errorf("sent %+v", got)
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
		i, _, queue := newIngest()
		if res := handle(t, i, req); res.StatusCode != 200 || len(queue.bodies) != 0 {
			t.Errorf("%s: status %d, %d messages", name, res.StatusCode, len(queue.bodies))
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
		"web without IAM": httpRequest("/tasks", `{"repo":"o-ga09/sample","prompt":"x"}`, nil),
	} {
		i, _, queue := newIngest()
		if res := handle(t, i, req); res.StatusCode != 401 || len(queue.bodies) != 0 {
			t.Errorf("%s: status %d, %d messages", name, res.StatusCode, len(queue.bodies))
		}
	}
}

func TestSlackMentionQueuesATask(t *testing.T) {
	i, _, queue := newIngest()
	body := `{"type":"event_callback","event_id":"Ev1","event":{"type":"app_mention",
"text":"<@U1> o-ga09/sample@develop fix the offset","ts":"1718293.001"}}`
	if res := handle(t, i, slackRequest(body, testNow)); res.StatusCode != 202 {
		t.Fatalf("status %d: %s", res.StatusCode, res.Body)
	}
	got := sent(t, queue)
	if len(got) != 1 {
		t.Fatalf("%d messages", len(got))
	}
	m := got[0].SourceMetadata
	if got[0].UserPrompt != "fix the offset" || m.Branch != "develop" || m.SlackThreadTS != "1718293.001" {
		t.Errorf("sent %+v", got[0])
	}
}

func TestSlackURLVerification(t *testing.T) {
	i, _, _ := newIngest()
	res := handle(t, i, slackRequest(`{"type":"url_verification","challenge":"abc"}`, testNow))
	if res.StatusCode != 200 || res.Body != "abc" {
		t.Errorf("status %d body %q", res.StatusCode, res.Body)
	}
}

func TestWebRequest(t *testing.T) {
	i, _, queue := newIngest()
	req := httpRequest("/tasks", `{"repo":"o-ga09/sample","prompt":"x","timeout_minutes":30}`, nil)
	req.RequestContext.Authorizer = &events.APIGatewayV2HTTPRequestContextAuthorizerDescription{
		IAM: &events.APIGatewayV2HTTPRequestContextAuthorizerIAMDescription{UserARN: "arn:aws:iam::1:user/a"},
	}
	res := handle(t, i, req)
	got := sent(t, queue)
	if res.StatusCode != 202 || len(got) != 1 || got[0].TimeoutMinutes != 30 || got[0].SourceMetadata.Branch != "main" {
		t.Errorf("status %d, sent %+v", res.StatusCode, got)
	}
}

func TestADeliveryIsQueuedOnce(t *testing.T) {
	i, _, queue := newIngest()
	handle(t, i, githubRequest("issues", labeled))
	handle(t, i, githubRequest("issues", labeled))
	if len(queue.bodies) != 1 {
		t.Errorf("%d messages", len(queue.bodies))
	}
}

func TestADeliveryCanBeRepeatedAfterAFailure(t *testing.T) {
	i, _, queue := newIngest()
	queue.err = errors.New("unavailable")
	if _, err := i.handle(context.Background(), githubRequest("issues", labeled)); err == nil {
		t.Fatal("no error")
	}
	queue.err = nil
	handle(t, i, githubRequest("issues", labeled))
	if len(queue.bodies) != 1 {
		t.Error("the repeated delivery was dropped")
	}
}
