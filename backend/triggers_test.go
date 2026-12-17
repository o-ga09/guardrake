package main

import (
	"encoding/json"
	"testing"
)

func decode[T any](t *testing.T, res httpResponse) T {
	t.Helper()
	var v T
	if err := json.Unmarshal([]byte(res.Body), &v); err != nil {
		t.Fatalf("%v: %s", err, res.Body)
	}
	return v
}

func TestTriggersListWhenTheyRanLast(t *testing.T) {
	a, store, _, _ := newAPI()
	store.add(taskRecord{PK: "task#task_1", Status: statusCompleted, SourceChannel: "slack", CreatedAt: 100})
	store.add(taskRecord{PK: "task#task_2", Status: statusCompleted, SourceChannel: "slack", CreatedAt: 300})
	got := decode[[]trigger](t, call(t, a, apiRequest("GET", "/triggers", "viewer", "")))
	if len(got) != 3 || got[0].ID != "web" || got[1].ID != "slack" || got[2].ID != "github" {
		t.Fatalf("triggers %+v", got)
	}
	if got[0].LastRunAt != nil || got[1].LastRunAt == nil || *got[1].LastRunAt != isoTime(300) {
		t.Errorf("last runs %v, %v", got[0].LastRunAt, got[1].LastRunAt)
	}
	for _, g := range got {
		if !g.Enabled {
			t.Errorf("%s starts off", g.ID)
		}
	}
}

func TestTurnedOffTriggerStartsNothing(t *testing.T) {
	a, store, fl, _ := newAPI()
	if res := call(t, a, apiRequest("PUT", "/triggers/web", "admin", `{"enabled":false}`)); res.StatusCode != 204 {
		t.Fatalf("status %d: %s", res.StatusCode, res.Body)
	}
	got := decode[[]trigger](t, call(t, a, apiRequest("GET", "/triggers", "admin", "")))
	if got[0].Enabled || !got[1].Enabled {
		t.Errorf("enabled: %+v", got)
	}
	res := call(t, a, apiRequest("POST", "/tasks", "admin", `{"repo":"o-ga09/sample","prompt":"x"}`))
	if res.StatusCode != 409 || len(fl.started) != 0 || len(store.records) != 0 {
		t.Errorf("status %d, %d executions, %d tasks", res.StatusCode, len(fl.started), len(store.records))
	}
	if len(store.audit) != 1 || store.audit[0].Target != "web" {
		t.Errorf("audit %+v", store.audit)
	}
	call(t, a, apiRequest("PUT", "/triggers/web", "admin", `{"enabled":true}`))
	if res := call(t, a, apiRequest("POST", "/tasks", "admin", `{"repo":"o-ga09/sample","prompt":"x"}`)); res.StatusCode != 202 {
		t.Errorf("status %d after it is on again", res.StatusCode)
	}
}

func TestTurnedOffTriggerIgnoresItsWebhook(t *testing.T) {
	i, store, fl := newIngest()
	store.settings[settingTriggers] = []byte(`{"disabled":["slack"]}`)
	body := `{"type":"event_callback","event_id":"e1","event":{"type":"app_mention","text":"<@U1> o-ga09/sample fix it","ts":"1"}}`
	res := handle(t, i, slackRequest(body, testNow))
	if res.StatusCode != 200 || len(fl.started) != 0 {
		t.Errorf("status %d, %d executions", res.StatusCode, len(fl.started))
	}
	if store.claimed["slack:e1"] {
		t.Error("the delivery was kept, so that it would not be tried again")
	}
}

func TestOnlyAnAdministratorTurnsATriggerOff(t *testing.T) {
	for group, want := range map[string]int{"approver": 403, "viewer": 403, "admin": 204} {
		a, _, _, _ := newAPI()
		if res := call(t, a, apiRequest("PUT", "/triggers/github", group, `{"enabled":false}`)); res.StatusCode != want {
			t.Errorf("%s: status %d, want %d", group, res.StatusCode, want)
		}
	}
	a, _, _, _ := newAPI()
	for name, req := range map[string]string{"unknown": "/triggers/cron", "known": "/triggers/web"} {
		body := `{"enabled":true}`
		want := 404
		if name == "known" {
			body, want = `{}`, 400
		}
		if res := call(t, a, apiRequest("PUT", req, "admin", body)); res.StatusCode != want {
			t.Errorf("%s: status %d, want %d", name, res.StatusCode, want)
		}
	}
}

func TestArtifactsAreWhatTasksLeft(t *testing.T) {
	a, store, _, _ := newAPI()
	store.add(taskRecord{PK: "task#task_1", Status: statusCompleted, SourceChannel: "github", UserPrompt: "old", UpdatedAt: 100, PatchSHA256: "x", Summary: "did it"})
	store.add(taskRecord{PK: "task#task_2", Status: statusFailed, SourceChannel: "web", UserPrompt: "new", UpdatedAt: 200, PatchSHA256: "y"})
	store.add(taskRecord{PK: "task#task_3", Status: statusQueued, SourceChannel: "web", UserPrompt: "not yet"})
	got := decode[[]artifact](t, call(t, a, apiRequest("GET", "/artifacts", "viewer", "")))
	if len(got) != 3 {
		t.Fatalf("artifacts %+v", got)
	}
	if got[0].ID != "art_task_2_log" || got[0].Kind != "log" || got[0].Source != "タスク #2 ・ Web チャット" || got[0].Version != 1 {
		t.Errorf("newest %+v", got[0])
	}
	if got[2].ID != "art_task_1_report" || got[2].Kind != "report" || got[2].Title != "old" {
		t.Errorf("report %+v", got[2])
	}
}

func TestAutofixListsOnlyTasksWithAutofixState(t *testing.T) {
	a, store, _, _ := newAPI()
	// Empty table returns empty JSON array.
	if res := call(t, a, apiRequest("GET", "/autofix", "viewer", "")); res.StatusCode != 200 || res.Body != "[]" {
		t.Fatalf("empty: status %d: %s", res.StatusCode, res.Body)
	}

	// Tasks without autofix_status or without a PR must not appear.
	store.add(taskRecord{PK: "task#task_1", Status: statusCompleted, PRNumber: 11, UserPrompt: "no autofix", UpdatedAt: 100})
	store.add(taskRecord{PK: "task#task_2", Status: statusRunning, PRNumber: 0, AutofixStatus: autofixStatusFixing, UserPrompt: "no pr", UpdatedAt: 150})
	store.add(taskRecord{PK: "task#task_3", Status: statusCompleted, PRNumber: 13, AutofixStatus: "unknown", UserPrompt: "invalid status", UpdatedAt: 160})

	// One task per valid autofix status.
	statuses := []struct {
		id      string
		status  string
		pr      int
		attempt int
		reason  string
		at      int64
	}{
		{"task_10", autofixStatusFixing, 20, 1, "CI が失敗: test", 200},
		{"task_11", autofixStatusAwaitingApproval, 21, 2, "レビューの指摘: owner", 300},
		{"task_12", autofixStatusLimitReached, 22, 5, "CI が失敗: lint", 400},
		{"task_13", autofixStatusApplied, 23, 3, "CI が失敗: build", 500},
		{"task_14", autofixStatusDiscarded, 24, 1, "レビューの指摘: owner", 600},
	}
	for _, s := range statuses {
		store.add(taskRecord{
			PK: "task#" + s.id, Status: statusCompleted, PRNumber: s.pr, Title: "PR " + s.id,
			AutofixStatus: s.status, AutofixAttempt: s.attempt, AutofixReason: s.reason, UpdatedAt: s.at,
		})
	}

	got := decode[[]autofixItem](t, call(t, a, apiRequest("GET", "/autofix", "viewer", "")))
	if len(got) != len(statuses) {
		t.Fatalf("len %d, got %+v", len(got), got)
	}
	// Ordered newest task number first (task_14 .. task_10).
	for i, want := range []int{4, 3, 2, 1, 0} {
		s := statuses[want]
		g := got[i]
		if g.ID != s.id || g.Number != s.pr || g.Title != "PR "+s.id ||
			g.Branch != "agent/task-"+s.id[len("task_"):] || g.Reason != s.reason ||
			g.Status != s.status || g.Attempt != s.attempt || g.MaxAttempts != autofixMaxAttempts ||
			g.UpdatedAt != isoTime(s.at) {
			t.Errorf("[%d] got %+v, want %+v", i, g, s)
		}
	}
}

func TestAUserOfNoGroupGetsNothing(t *testing.T) {
	a, _, _, _ := newAPI()
	for _, path := range []string{"/tasks", "/session", "/triggers"} {
		if res := call(t, a, apiRequest("GET", path, "", "")); res.StatusCode != 403 {
			t.Errorf("%s: status %d", path, res.StatusCode)
		}
	}
}
