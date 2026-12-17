package main

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-lambda-go/events"
)

const patchText = `diff --git a/main.go b/main.go
index 1111111..2222222 100644
--- a/main.go
+++ b/main.go
@@ -1 +1,2 @@
 package main
+--- not a header
`

func newAPI() (*api, *fakeStore, *fakeFlow, fakeBlobs) {
	store, fl, blobs := newFakeStore(), &fakeFlow{}, fakeBlobs{}
	return &api{
		ingest: &ingest{store: store, flow: fl, repos: []string{"o-ga09/sample"}, now: func() time.Time { return testNow }},
		store:  store, blobs: blobs,
		config: apiConfig{region: "ap-northeast-1", model: "m"},
	}, store, fl, blobs
}

// apiRequest is a request of a user in the group, with a token API Gateway has
// verified.
func apiRequest(method, path, group, body string) events.APIGatewayV2HTTPRequest {
	req := httpRequest(path, body, nil)
	req.RequestContext.HTTP.Method = method
	req.RequestContext.RequestID = "r1"
	req.RequestContext.Authorizer = &events.APIGatewayV2HTTPRequestContextAuthorizerDescription{
		JWT: &events.APIGatewayV2HTTPRequestContextAuthorizerJWTDescription{
			Claims: map[string]string{"username": "dev", "cognito:groups": "[" + group + "]"},
		},
	}
	return req
}

func call(t *testing.T, a *api, req events.APIGatewayV2HTTPRequest) httpResponse {
	t.Helper()
	res, err := a.handle(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func awaiting(store *fakeStore, blobs fakeBlobs) {
	blobs["artifacts/task_1/patch.diff"] = []byte(patchText)
	store.add(taskRecord{
		PK: "task#task_1", Status: statusAwaitingApproval, Repo: "o-ga09/sample", Branch: "main",
		UserPrompt: "fix", UpdatedAt: testNow.Unix(), PatchSHA256: digest([]byte(patchText)),
		WaitToken: "tok-approval-1", WaitKind: waitKindApproval, Permission: permissionAsk,
	})
}

func approval() string { return `{"patch_sha256":"` + digest([]byte(patchText)) + `"}` }

func TestAPIRefusesARequestWithoutAToken(t *testing.T) {
	a, _, _, _ := newAPI()
	if res := call(t, a, httpRequest("/tasks", "{}", nil)); res.StatusCode != 401 {
		t.Errorf("status %d", res.StatusCode)
	}
}

func TestAPIRoles(t *testing.T) {
	for name, req := range map[string]events.APIGatewayV2HTTPRequest{
		"viewer creates":    apiRequest("POST", "/tasks", "viewer", `{"repo":"o-ga09/sample","prompt":"x"}`),
		"viewer approves":   apiRequest("POST", "/tasks/task_1/approve", "viewer", approval()),
		"approver settings": apiRequest("PUT", "/security", "approver", `{}`),
	} {
		a, store, fl, blobs := newAPI()
		awaiting(store, blobs)
		if res := call(t, a, req); res.StatusCode != 403 || len(fl.started) != 0 || len(fl.resumed) != 0 {
			t.Errorf("%s: status %d, started %d, resumed %d", name, res.StatusCode, len(fl.started), len(fl.resumed))
		}
	}
}

func TestAPICreatesATask(t *testing.T) {
	a, store, fl, _ := newAPI()
	res := call(t, a, apiRequest("POST", "/tasks", "approver",
		`{"repo":"o-ga09/sample","branch":"main","prompt":"x","title":"T","run_tests":true,"permission":"auto_edit"}`))
	if res.StatusCode != 202 || res.Body != "task_1" {
		t.Fatalf("status %d: %s", res.StatusCode, res.Body)
	}
	if len(fl.started) != 1 || fl.started[0].Input.TaskID != "task_1" {
		t.Fatalf("started %+v", fl.started)
	}
	r := store.records["task_1"]
	if r.TimeoutMinutes != 10 || !r.AddTests || r.Requester != "dev" || r.Permission != permissionAutoEdit {
		t.Errorf("record %+v", r)
	}
	for _, body := range []string{
		`{"repo":"other/repo","prompt":"x"}`,
		`{"repo":"o-ga09/sample","branch":"--upload-pack=x","prompt":"x"}`,
		`{"repo":"o-ga09/sample","prompt":"x","permission":"root"}`,
	} {
		if res := call(t, a, apiRequest("POST", "/tasks", "admin", body)); res.StatusCode != 400 {
			t.Errorf("%s: status %d", body, res.StatusCode)
		}
	}
}

func TestAPIApprovesOnlyThePatchThatWasShownAndOnlyOnce(t *testing.T) {
	a, store, fl, blobs := newAPI()
	awaiting(store, blobs)
	other := apiRequest("POST", "/tasks/task_1/approve", "approver", `{"patch_sha256":"abc"}`)
	if res := call(t, a, other); res.StatusCode != 409 || len(fl.resumed) != 0 {
		t.Fatalf("status %d", res.StatusCode)
	}
	req := apiRequest("POST", "/tasks/task_1/approve", "approver", approval())
	if res := call(t, a, req); res.StatusCode != 204 {
		t.Fatalf("status %d: %s", res.StatusCode, res.Body)
	}
	if res := call(t, a, req); res.StatusCode != 409 {
		t.Errorf("second approval: status %d", res.StatusCode)
	}
	if len(fl.resumed) != 1 || fl.resumed[0].Token != "tok-approval-1" || fl.resumed[0].Output != `{"action":"approve"}` {
		t.Errorf("resumed %+v", fl.resumed)
	}
	r := store.records["task_1"]
	if r.ApprovedBy != "dev" || r.WaitToken != "" || r.WaitKind != "" {
		t.Errorf("record %+v", r)
	}
}

func TestAPIApproveRefusesWrongWaitKindAndRollsBackOnError(t *testing.T) {
	a, store, fl, blobs := newAPI()
	awaiting(store, blobs)
	r := store.records["task_1"]
	r.WaitKind = waitKindCI
	store.add(r)
	if res := call(t, a, apiRequest("POST", "/tasks/task_1/approve", "approver", approval())); res.StatusCode != 409 || len(fl.resumed) != 0 {
		t.Fatalf("ci wait kind: status %d", res.StatusCode)
	}

	// Transient error rolls back status and token so approval can be retried.
	a, store, fl, blobs = newAPI()
	awaiting(store, blobs)
	fl.resumeErr = errors.New("sfn unavailable")
	if res := call(t, a, apiRequest("POST", "/tasks/task_1/approve", "approver", approval())); res.StatusCode != 500 {
		t.Fatalf("transient error: status %d", res.StatusCode)
	}
	if store.status["task_1"] != statusAwaitingApproval || store.records["task_1"].WaitToken != "tok-approval-1" || store.records["task_1"].ApprovedBy != "" {
		t.Errorf("after rollback: status %q, record %+v", store.status["task_1"], store.records["task_1"])
	}

	// Stale / timed-out token returns 409 Conflict.
	fl.resumeErr = errStaleToken
	if res := call(t, a, apiRequest("POST", "/tasks/task_1/approve", "approver", approval())); res.StatusCode != 409 {
		t.Fatalf("stale token: status %d", res.StatusCode)
	}
}

func TestAPIDoesNotApproveAfterTheRetention(t *testing.T) {
	a, store, fl, blobs := newAPI()
	awaiting(store, blobs)
	a.ingest.now = func() time.Time { return testNow.Add(25 * time.Hour) }
	if res := call(t, a, apiRequest("POST", "/tasks/task_1/approve", "admin", approval())); res.StatusCode != 409 || len(fl.resumed) != 0 {
		t.Errorf("status %d", res.StatusCode)
	}
}

func TestAPIRevisionResumesFlowAndUpdatesPermission(t *testing.T) {
	a, store, fl, blobs := newAPI()
	awaiting(store, blobs)
	res := call(t, a, apiRequest("POST", "/tasks/task_1/messages", "approver", `{"text":"also this","permission":"bypass"}`))
	if res.StatusCode != 204 || len(fl.resumed) != 1 || fl.resumed[0].Token != "tok-approval-1" {
		t.Fatalf("status %d, resumed %+v", res.StatusCode, fl.resumed)
	}
	if fl.resumed[0].Output != `{"action":"revise","revise":true}` {
		t.Errorf("output %s", fl.resumed[0].Output)
	}
	r := store.records["task_1"]
	if store.status["task_1"] != statusQueued || r.Permission != permissionBypass || r.WaitToken != "" || r.request().UserPrompt != "fix\n\nalso this" {
		t.Errorf("record %+v", r)
	}
	if res := call(t, a, apiRequest("POST", "/tasks/task_1/messages", "approver", `{"text":"x","permission":"nope"}`)); res.StatusCode != 400 {
		t.Errorf("bad permission: status %d", res.StatusCode)
	}
}

func TestAPIDiscardAndRetryFromAwaitingAndEndedStates(t *testing.T) {
	a, store, fl, blobs := newAPI()
	awaiting(store, blobs)
	r := store.records["task_1"]
	r.AutofixStatus = autofixStatusAwaitingApproval
	store.add(r)
	if res := call(t, a, apiRequest("POST", "/tasks/task_1/discard", "approver", "")); res.StatusCode != 204 {
		t.Fatalf("discard awaiting: status %d", res.StatusCode)
	}
	if len(fl.resumed) != 1 || fl.resumed[0].Output != `{"action":"discard"}` || store.status["task_1"] != statusDiscarded || store.records["task_1"].AutofixStatus != autofixStatusDiscarded {
		t.Errorf("discard awaiting: status %q, autofix %q, resumed %+v", store.status["task_1"], store.records["task_1"].AutofixStatus, fl.resumed)
	}

	// Retry from expired starts a new execution.
	store.add(taskRecord{PK: "task#task_2", Status: statusExpired, Repo: "o-ga09/sample", Branch: "main", UserPrompt: "x"})
	if res := call(t, a, apiRequest("POST", "/tasks/task_2/retry", "approver", "")); res.StatusCode != 204 {
		t.Fatalf("retry expired: status %d", res.StatusCode)
	}
	if len(fl.started) != 1 || fl.started[0].Input.TaskID != "task_2" || store.status["task_2"] != statusQueued {
		t.Errorf("retry expired: status %q, started %+v", store.status["task_2"], fl.started)
	}

	// Discard from failed updates the table directly without calling Resume.
	store.add(taskRecord{PK: "task#task_3", Status: statusFailed, Repo: "o-ga09/sample", Branch: "main", UserPrompt: "x"})
	if res := call(t, a, apiRequest("POST", "/tasks/task_3/discard", "approver", "")); res.StatusCode != 204 {
		t.Fatalf("discard failed: status %d", res.StatusCode)
	}
	if store.status["task_3"] != statusDiscarded || len(fl.resumed) != 1 {
		t.Errorf("discard failed: status %q, resumed %d", store.status["task_3"], len(fl.resumed))
	}
}

func TestAPIDetailShowsTheArtifactsAndHidesWaitToken(t *testing.T) {
	a, store, _, blobs := newAPI()
	awaiting(store, blobs)
	blobs["artifacts/task_1/test.log"] = []byte("time=2027-01-15T08:00:00Z level=INFO msg=tool\n--- FAIL: TestA (0s)\n--- PASS: TestA (0s)\nok  \texample\t1s\ntoken ghp_abcdefghijklmnopqrstuvwxyz\n")
	res := call(t, a, apiRequest("GET", "/tasks/task_1", "viewer", ""))
	if strings.Contains(res.Body, "tok-approval-1") || strings.Contains(res.Body, "wait_token") {
		t.Fatalf("wait token leaked in response: %s", res.Body)
	}
	var out struct {
		PatchSHA256 string              `json:"patchSha256"`
		Files       []fileChange        `json:"files"`
		Diffs       []fileDiff          `json:"diffs"`
		Logs        []logLine           `json:"logs"`
		Tests       []map[string]string `json:"tests"`
	}
	if err := json.Unmarshal([]byte(res.Body), &out); err != nil {
		t.Fatalf("%v: %s", err, res.Body)
	}
	if len(out.Files) != 1 || out.Files[0] != (fileChange{Path: "main.go", Added: 1}) || out.PatchSHA256 == "" {
		t.Errorf("files %+v", out.Files)
	}
	if len(out.Diffs) != 1 || len(out.Diffs[0].Lines) != 3 {
		t.Errorf("diffs %+v", out.Diffs)
	}
	if len(out.Tests) != 2 || out.Tests[0]["result"] != "passed" {
		t.Errorf("tests %+v", out.Tests)
	}
	if out.Logs[0].Tag != "LLM" || strings.Contains(res.Body, "ghp_") {
		t.Errorf("logs %+v", out.Logs)
	}
}

func TestAPIListsAndCounts(t *testing.T) {
	a, store, _, _ := newAPI()
	for _, id := range []string{"task_2", "task_10"} {
		store.add(taskRecord{PK: "task#" + id, Status: statusFailed, Repo: "o-ga09/sample", UserPrompt: "x"})
	}
	res := call(t, a, apiRequest("GET", "/tasks", "viewer", ""))
	// The newest first, by number.
	if strings.Index(res.Body, "task_10") > strings.Index(res.Body, `"task_2"`) || !strings.Contains(res.Body, `"successRate":0`) {
		t.Errorf("body %s", res.Body)
	}
}

func TestAPISavesSettings(t *testing.T) {
	a, _, _, _ := newAPI()
	good := `{"maskLogs":true,"restrictPaths":true,"protectBranches":true,"allowedPaths":["a/**"],"deniedPaths":[],"fetchDomains":[]}`
	if res := call(t, a, apiRequest("PUT", "/security", "admin", good)); res.StatusCode != 204 {
		t.Fatalf("status %d: %s", res.StatusCode, res.Body)
	}
	if res := call(t, a, apiRequest("GET", "/security", "viewer", "")); !strings.Contains(res.Body, "a/**") {
		t.Errorf("body %s", res.Body)
	}
	bad := strings.Replace(good, "a/**", "../x", 1)
	if res := call(t, a, apiRequest("PUT", "/security", "admin", bad)); res.StatusCode != 400 {
		t.Errorf("status %d", res.StatusCode)
	}
}

func TestAPIIntegrationsAndDashboardShowDailyUsageCost(t *testing.T) {
	a, store, _, _ := newAPI()
	today := testNow.UTC().Format("2006-01-02")
	store.usage[today] = dailyUsage{PK: "usage#" + today, TotalTokens: 12000, CostMicrosUSD: 1_230_000}

	res := call(t, a, apiRequest("GET", "/integrations", "viewer", ""))
	if res.StatusCode != 200 || !strings.Contains(res.Body, "本日のコスト") || !strings.Contains(res.Body, "推定 $1.23 (12000 tokens)") {
		t.Errorf("integrations = %d %s", res.StatusCode, res.Body)
	}
	dash := call(t, a, apiRequest("GET", "/dashboard", "viewer", ""))
	if dash.StatusCode != 200 || !strings.Contains(dash.Body, `"llmCostUsd":1.23`) {
		t.Errorf("dashboard = %d %s", dash.StatusCode, dash.Body)
	}
}
