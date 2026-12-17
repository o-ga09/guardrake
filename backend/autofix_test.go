package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-lambda-go/events"
)

func newAutofixIngest() (*ingest, *fakeStore, *fakeFlow, fakeBlobs, *fakeHost) {
	i, store, fl := newIngest()
	blobs := fakeBlobs{}
	host := &fakeHost{
		checks: []failedCheck{{ID: 10, Name: "go-test", Conclusion: "failure", Log: "FAIL TestAdd\nexpected 3 got 2"}},
		reviews: []reviewComment{{
			Author: "owner", AuthorType: "User", AuthorAssociation: "OWNER",
			Path: "main.go", Line: 12, State: "CHANGES_REQUESTED", Body: "handle nil error",
		}},
	}
	i.blobs = blobs
	i.host = host
	store.add(taskRecord{
		PK: "task#task_42", Status: statusCompleted, Repo: "o-ga09/sample", Branch: "main",
		PRNumber: 7, HeadSHA: "sha-1", WaitKind: waitKindCI, WaitToken: "tok-ci-1",
		Permission: permissionAsk, UpdatedAt: testNow.Unix(),
	})
	return i, store, fl, blobs, host
}

func githubDelivery(event, delivery, body string) events.APIGatewayV2HTTPRequest {
	req := githubRequest(event, body)
	req.Headers["x-github-delivery"] = delivery
	return req
}

func checkSuiteBody(repo, branch, sha, conclusion string, pr int) string {
	prs := []map[string]any{}
	if pr > 0 {
		prs = append(prs, map[string]any{"number": pr})
	}
	b, _ := json.Marshal(map[string]any{
		"action":     "completed",
		"repository": map[string]any{"full_name": repo},
		"check_suite": map[string]any{
			"conclusion":    conclusion,
			"head_branch":   branch,
			"head_sha":      sha,
			"pull_requests": prs,
		},
	})
	return string(b)
}

func prReviewBody(repo, branch, sha, state, login, userType, assoc, body string, pr int) string {
	b, _ := json.Marshal(map[string]any{
		"action":     "submitted",
		"repository": map[string]any{"full_name": repo},
		"pull_request": map[string]any{
			"number": pr,
			"head":   map[string]any{"ref": branch, "sha": sha},
		},
		"review": map[string]any{
			"state":              state,
			"body":               body,
			"author_association": assoc,
			"user":               map[string]any{"login": login, "type": userType},
		},
	})
	return string(b)
}

func prReviewCommentBody(repo, branch, sha, login, userType, assoc, path, body string, pr, line int) string {
	b, _ := json.Marshal(map[string]any{
		"action":     "created",
		"repository": map[string]any{"full_name": repo},
		"pull_request": map[string]any{
			"number": pr,
			"head":   map[string]any{"ref": branch, "sha": sha},
		},
		"comment": map[string]any{
			"body":               body,
			"path":               path,
			"line":               line,
			"author_association": assoc,
			"user":               map[string]any{"login": login, "type": userType},
		},
	})
	return string(b)
}

func prClosedBody(repo, branch, sha string, pr int, merged bool) string {
	b, _ := json.Marshal(map[string]any{
		"action":     "closed",
		"repository": map[string]any{"full_name": repo},
		"pull_request": map[string]any{
			"number": pr,
			"merged": merged,
			"head":   map[string]any{"ref": branch, "sha": sha},
		},
	})
	return string(b)
}

func TestAutofixWebhookTriggersOnFailedCheckSuite(t *testing.T) {
	i, store, fl, blobs, _ := newAutofixIngest()
	res := handle(t, i, githubDelivery("check_suite", "d-ci-1", checkSuiteBody("o-ga09/sample", "agent/task-42", "sha-1", "failure", 7)))
	if res.StatusCode != 202 || res.Body != "task_42" {
		t.Fatalf("status %d: %s", res.StatusCode, res.Body)
	}
	if len(fl.resumed) != 1 || fl.resumed[0].Token != "tok-ci-1" || fl.resumed[0].Output != `{"action":"autofix"}` {
		t.Fatalf("resumed %+v", fl.resumed)
	}
	r := store.records["task_42"]
	if r.AutofixAttempt != 1 || r.AutofixStatus != autofixStatusFixing || r.AutofixReason != "CI が失敗: go-test" || r.LastAutofixSHA != "sha-1" {
		t.Errorf("record %+v", r)
	}
	if r.WaitToken != "" || r.WaitKind != "" {
		t.Errorf("wait token not cleared: %+v", r)
	}
	logKey := "artifacts/task_42/ci-1.log"
	if got := string(blobs[logKey]); !strings.Contains(got, "FAIL TestAdd") {
		t.Errorf("S3 log %q = %q", logKey, got)
	}
	if len(r.Messages) != 1 || !strings.Contains(r.Messages[0].Text, logKey) {
		t.Errorf("messages %+v", r.Messages)
	}
}

func TestAutofixWebhookTriggersOnOwnerReviewAndComment(t *testing.T) {
	t.Run("changes_requested review", func(t *testing.T) {
		i, store, fl, blobs, _ := newAutofixIngest()
		body := prReviewBody("o-ga09/sample", "agent/task-42", "sha-1", "changes_requested", "o-ga09", "User", "OWNER", "please add nil check", 7)
		res := handle(t, i, githubDelivery("pull_request_review", "d-rev-1", body))
		if res.StatusCode != 202 || len(fl.resumed) != 1 {
			t.Fatalf("status %d, resumed %+v", res.StatusCode, fl.resumed)
		}
		r := store.records["task_42"]
		if r.AutofixReason != "レビューの指摘: o-ga09" || r.AutofixAttempt != 1 || r.AutofixStatus != autofixStatusFixing {
			t.Errorf("record %+v", r)
		}
		if len(blobs["artifacts/task_42/ci-1.log"]) == 0 {
			t.Error("expected review artifact saved in S3")
		}
	})

	t.Run("review comment", func(t *testing.T) {
		i, store, fl, _, _ := newAutofixIngest()
		body := prReviewCommentBody("o-ga09/sample", "agent/task-42", "sha-1", "o-ga09", "User", "OWNER", "main.go", "rename var", 7, 15)
		res := handle(t, i, githubDelivery("pull_request_review_comment", "d-rc-1", body))
		if res.StatusCode != 202 || len(fl.resumed) != 1 {
			t.Fatalf("status %d, resumed %+v", res.StatusCode, fl.resumed)
		}
		if store.records["task_42"].AutofixReason != "レビューの指摘: o-ga09" {
			t.Errorf("reason %q", store.records["task_42"].AutofixReason)
		}
	})
}

func TestAutofixWebhookIgnoresInvalidOrUntrustedEvents(t *testing.T) {
	cases := map[string]struct {
		setup func(*fakeStore)
		req   events.APIGatewayV2HTTPRequest
	}{
		"other repo": {
			req: githubDelivery("check_suite", "d1", checkSuiteBody("other/repo", "agent/task-42", "sha-1", "failure", 7)),
		},
		"unrelated branch": {
			req: githubDelivery("check_suite", "d2", checkSuiteBody("o-ga09/sample", "main", "sha-1", "failure", 7)),
		},
		"non-numeric agent branch": {
			req: githubDelivery("check_suite", "d3", checkSuiteBody("o-ga09/sample", "agent/task-abc", "sha-1", "failure", 7)),
		},
		"mismatched PR number": {
			req: githubDelivery("check_suite", "d4", checkSuiteBody("o-ga09/sample", "agent/task-42", "sha-1", "failure", 99)),
		},
		"stale head sha": {
			req: githubDelivery("check_suite", "d5", checkSuiteBody("o-ga09/sample", "agent/task-42", "sha-old", "failure", 7)),
		},
		"successful check suite": {
			req: githubDelivery("check_suite", "d6", checkSuiteBody("o-ga09/sample", "agent/task-42", "sha-1", "success", 7)),
		},
		"not waiting for CI": {
			setup: func(s *fakeStore) {
				r := s.records["task_42"]
				r.WaitKind = waitKindApproval
				s.add(r)
			},
			req: githubDelivery("check_suite", "d7", checkSuiteBody("o-ga09/sample", "agent/task-42", "sha-1", "failure", 7)),
		},
		"plan permission": {
			setup: func(s *fakeStore) {
				r := s.records["task_42"]
				r.Permission = permissionPlan
				s.add(r)
			},
			req: githubDelivery("check_suite", "d8", checkSuiteBody("o-ga09/sample", "agent/task-42", "sha-1", "failure", 7)),
		},
		"bot review": {
			req: githubDelivery("pull_request_review", "d9", prReviewBody("o-ga09/sample", "agent/task-42", "sha-1", "changes_requested", "guardrake[bot]", "Bot", "OWNER", "fix", 7)),
		},
		"bot review comment": {
			req: githubDelivery("pull_request_review_comment", "d10", prReviewCommentBody("o-ga09/sample", "agent/task-42", "sha-1", "guardrake[bot]", "User", "OWNER", "main.go", "fix", 7, 1)),
		},
		"MEMBER review is ignored": {
			req: githubDelivery("pull_request_review", "d11", prReviewBody("o-ga09/sample", "agent/task-42", "sha-1", "changes_requested", "member", "User", "MEMBER", "fix", 7)),
		},
		"COLLABORATOR review comment is ignored": {
			req: githubDelivery("pull_request_review_comment", "d12", prReviewCommentBody("o-ga09/sample", "agent/task-42", "sha-1", "collab", "User", "COLLABORATOR", "main.go", "fix", 7, 1)),
		},
		"approved review is ignored": {
			req: githubDelivery("pull_request_review", "d13", prReviewBody("o-ga09/sample", "agent/task-42", "sha-1", "approved", "o-ga09", "User", "OWNER", "lgtm", 7)),
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			i, store, fl, _, _ := newAutofixIngest()
			if tc.setup != nil {
				tc.setup(store)
			}
			res := handle(t, i, tc.req)
			if res.StatusCode != 200 || len(fl.resumed) != 0 {
				t.Errorf("status %d (%s), resumed %d", res.StatusCode, res.Body, len(fl.resumed))
			}
		})
	}
}

func TestAutofixWebhookPreventsDuplicateDeliveryAndSameSHAReentry(t *testing.T) {
	i, store, fl, _, _ := newAutofixIngest()
	body := checkSuiteBody("o-ga09/sample", "agent/task-42", "sha-1", "failure", 7)

	if res := handle(t, i, githubDelivery("check_suite", "dup-1", body)); res.StatusCode != 202 {
		t.Fatalf("first: status %d", res.StatusCode)
	}
	// Duplicate delivery ID.
	if res := handle(t, i, githubDelivery("check_suite", "dup-1", body)); res.StatusCode != 200 || len(fl.resumed) != 1 {
		t.Fatalf("duplicate delivery: status %d, resumed %d", res.StatusCode, len(fl.resumed))
	}
	// Even if WaitForCI was somehow re-entered on the same sha-1, another delivery for sha-1 must not trigger again.
	r := store.records["task_42"]
	r.WaitKind, r.WaitToken = waitKindCI, "tok-ci-2"
	store.add(r)
	if res := handle(t, i, githubDelivery("check_suite", "dup-2", body)); res.StatusCode != 200 || len(fl.resumed) != 1 {
		t.Fatalf("same sha: status %d, resumed %d", res.StatusCode, len(fl.resumed))
	}
}

func TestAutofixWebhookEnforcesMaxFiveAttempts(t *testing.T) {
	i, store, fl, _, _ := newAutofixIngest()
	for attempt := 1; attempt <= autofixMaxAttempts; attempt++ {
		sha := fmt.Sprintf("sha-%d", attempt)
		r := store.records["task_42"]
		r.HeadSHA, r.WaitKind, r.WaitToken = sha, waitKindCI, fmt.Sprintf("tok-%d", attempt)
		store.add(r)
		res := handle(t, i, githubDelivery("check_suite", fmt.Sprintf("d-%d", attempt), checkSuiteBody("o-ga09/sample", "agent/task-42", sha, "failure", 7)))
		if res.StatusCode != 202 {
			t.Fatalf("attempt %d: status %d (%s)", attempt, res.StatusCode, res.Body)
		}
	}
	if len(fl.resumed) != autofixMaxAttempts || store.records["task_42"].AutofixAttempt != autofixMaxAttempts {
		t.Fatalf("after 5 attempts: resumed %d, attempt %d", len(fl.resumed), store.records["task_42"].AutofixAttempt)
	}

	// 6th failure marks limit_reached and does not resume the workflow.
	r := store.records["task_42"]
	r.HeadSHA, r.WaitKind, r.WaitToken = "sha-6", waitKindCI, "tok-6"
	store.add(r)
	res := handle(t, i, githubDelivery("check_suite", "d-6", checkSuiteBody("o-ga09/sample", "agent/task-42", "sha-6", "failure", 7)))
	if res.StatusCode != 200 || len(fl.resumed) != autofixMaxAttempts {
		t.Fatalf("6th attempt: status %d, resumed %d", res.StatusCode, len(fl.resumed))
	}
	if got := store.records["task_42"]; got.AutofixStatus != autofixStatusLimitReached || got.AutofixAttempt != autofixMaxAttempts {
		t.Errorf("record %+v", got)
	}
}

func TestAutofixWebhookRecordsReasonAndSkipsOnLogFetchFailure(t *testing.T) {
	i, store, fl, _, host := newAutofixIngest()
	host.err = errors.New("403 forbidden")
	res := handle(t, i, githubDelivery("check_suite", "d-err", checkSuiteBody("o-ga09/sample", "agent/task-42", "sha-1", "failure", 7)))
	if res.StatusCode != 200 || len(fl.resumed) != 0 {
		t.Fatalf("status %d, resumed %d", res.StatusCode, len(fl.resumed))
	}
	if !strings.Contains(store.records["task_42"].AutofixReason, "取得できませんでした") {
		t.Errorf("reason %q", store.records["task_42"].AutofixReason)
	}
}

func TestAutofixWebhookPullRequestClosedEndsWaitAndDiscardsInFlightAutofix(t *testing.T) {
	i, store, fl, _, _ := newAutofixIngest()
	r := store.records["task_42"]
	r.AutofixStatus = autofixStatusFixing
	store.add(r)
	res := handle(t, i, githubDelivery("pull_request", "d-close-1", prClosedBody("o-ga09/sample", "agent/task-42", "sha-1", 7, false)))
	if res.StatusCode != 200 || len(fl.resumed) != 1 || fl.resumed[0].Output != `{"action":"close"}` {
		t.Fatalf("status %d, resumed %+v", res.StatusCode, fl.resumed)
	}
	if got := store.records["task_42"]; got.AutofixStatus != autofixStatusDiscarded || got.WaitToken != "" {
		t.Errorf("record %+v", got)
	}

	// Also discard if PR is closed while awaiting approval of an auto-fix patch.
	i, store, fl, _, _ = newAutofixIngest()
	r = store.records["task_42"]
	r.Status = statusAwaitingApproval
	r.WaitKind = waitKindApproval
	r.WaitToken = "tok-app-1"
	r.AutofixStatus = autofixStatusAwaitingApproval
	store.add(r)
	res = handle(t, i, githubDelivery("pull_request", "d-close-2", prClosedBody("o-ga09/sample", "agent/task-42", "sha-2", 7, true)))
	if res.StatusCode != 200 || len(fl.resumed) != 1 || fl.resumed[0].Output != `{"action":"discard"}` {
		t.Fatalf("awaiting close: status %d, resumed %+v", res.StatusCode, fl.resumed)
	}
	if got := store.records["task_42"]; got.AutofixStatus != autofixStatusDiscarded || got.Status != statusDiscarded {
		t.Errorf("record %+v", got)
	}
}

func TestAutofixWebhookRejectsBadSignature(t *testing.T) {
	i, _, fl, _, _ := newAutofixIngest()
	req := githubDelivery("check_suite", "d-bad", checkSuiteBody("o-ga09/sample", "agent/task-42", "sha-1", "failure", 7))
	req.Headers["x-hub-signature-256"] = "sha256=" + sign("wrong", req.Body)
	if res := handle(t, i, req); res.StatusCode != 401 || len(fl.resumed) != 0 {
		t.Fatalf("status %d, resumed %d", res.StatusCode, len(fl.resumed))
	}
}

func TestAutofixWebhookRollsBackOnResumeError(t *testing.T) {
	i, store, fl, _, _ := newAutofixIngest()
	i.now = func() time.Time { return testNow }
	fl.resumeErr = errors.New("sfn unavailable")
	if _, err := i.handle(t.Context(), githubDelivery("check_suite", "d-fail", checkSuiteBody("o-ga09/sample", "agent/task-42", "sha-1", "failure", 7))); err == nil {
		t.Fatal("expected error")
	}
	r := store.records["task_42"]
	if r.LastAutofixSHA != "" || r.AutofixAttempt != 0 || r.WaitToken != "tok-ci-1" || r.WaitKind != waitKindCI {
		t.Errorf("not rolled back: %+v", r)
	}
}
