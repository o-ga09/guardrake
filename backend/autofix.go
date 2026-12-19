package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
)

// autofixTrusted limits review-triggered Auto-fix to the repository OWNER only
// (separate from githubTrusted used for issue comments).
var autofixTrusted = []string{"OWNER"}

const autofixMessageLimit = 2000

// parseAgentBranch maps "agent/task-<n>" to "task_<n>".
func parseAgentBranch(branch string) (string, bool) {
	rest, ok := strings.CutPrefix(branch, "agent/task-")
	if !ok || rest == "" {
		return "", false
	}
	n, err := strconv.Atoi(rest)
	if err != nil || n <= 0 || strconv.Itoa(n) != rest {
		return "", false
	}
	return "task_" + rest, true
}

func isBotUser(userType, login string) bool {
	return strings.EqualFold(userType, "Bot") || strings.HasSuffix(strings.ToLower(login), "[bot]")
}

type autofixEvent struct {
	kind              string // "ci", "review", "close"
	repo              string
	branch            string
	headSHA           string
	prNumbers         []int
	reviewer          string
	reviewerType      string
	authorAssociation string
	eventBody         string
	eventPath         string
	eventLine         int
}

func parseAutofixWebhook(event string, body []byte) (autofixEvent, bool, error) {
	switch event {
	case "check_suite":
		var e struct {
			Action     string `json:"action"`
			Repository struct {
				FullName string `json:"full_name"`
			} `json:"repository"`
			CheckSuite struct {
				Conclusion   string `json:"conclusion"`
				HeadBranch   string `json:"head_branch"`
				HeadSHA      string `json:"head_sha"`
				PullRequests []struct {
					Number int `json:"number"`
				} `json:"pull_requests"`
			} `json:"check_suite"`
		}
		if err := json.Unmarshal(body, &e); err != nil {
			return autofixEvent{}, false, err
		}
		if e.Action != "completed" || e.CheckSuite.Conclusion != "failure" {
			return autofixEvent{}, false, nil
		}
		var prs []int
		for _, pr := range e.CheckSuite.PullRequests {
			if pr.Number > 0 {
				prs = append(prs, pr.Number)
			}
		}
		return autofixEvent{
			kind: "ci", repo: e.Repository.FullName,
			branch: e.CheckSuite.HeadBranch, headSHA: e.CheckSuite.HeadSHA, prNumbers: prs,
		}, true, nil

	case "pull_request_review":
		var e struct {
			Action     string `json:"action"`
			Repository struct {
				FullName string `json:"full_name"`
			} `json:"repository"`
			PullRequest struct {
				Number int `json:"number"`
				Head   struct {
					Ref string `json:"ref"`
					SHA string `json:"sha"`
				} `json:"head"`
			} `json:"pull_request"`
			Review struct {
				State             string `json:"state"`
				Body              string `json:"body"`
				AuthorAssociation string `json:"author_association"`
				User              struct {
					Login string `json:"login"`
					Type  string `json:"type"`
				} `json:"user"`
			} `json:"review"`
		}
		if err := json.Unmarshal(body, &e); err != nil {
			return autofixEvent{}, false, err
		}
		if e.Action != "submitted" || !strings.EqualFold(e.Review.State, "changes_requested") {
			return autofixEvent{}, false, nil
		}
		return autofixEvent{
			kind: "review", repo: e.Repository.FullName,
			branch: e.PullRequest.Head.Ref, headSHA: e.PullRequest.Head.SHA,
			prNumbers: []int{e.PullRequest.Number},
			reviewer:  e.Review.User.Login, reviewerType: e.Review.User.Type,
			authorAssociation: e.Review.AuthorAssociation, eventBody: e.Review.Body,
		}, true, nil

	case "pull_request_review_comment":
		var e struct {
			Action     string `json:"action"`
			Repository struct {
				FullName string `json:"full_name"`
			} `json:"repository"`
			PullRequest struct {
				Number int `json:"number"`
				Head   struct {
					Ref string `json:"ref"`
					SHA string `json:"sha"`
				} `json:"head"`
			} `json:"pull_request"`
			Comment struct {
				Body              string `json:"body"`
				Path              string `json:"path"`
				Line              int    `json:"line"`
				OriginalLine      int    `json:"original_line"`
				AuthorAssociation string `json:"author_association"`
				User              struct {
					Login string `json:"login"`
					Type  string `json:"type"`
				} `json:"user"`
			} `json:"comment"`
		}
		if err := json.Unmarshal(body, &e); err != nil {
			return autofixEvent{}, false, err
		}
		if e.Action != "created" {
			return autofixEvent{}, false, nil
		}
		line := e.Comment.Line
		if line == 0 {
			line = e.Comment.OriginalLine
		}
		return autofixEvent{
			kind: "review", repo: e.Repository.FullName,
			branch: e.PullRequest.Head.Ref, headSHA: e.PullRequest.Head.SHA,
			prNumbers: []int{e.PullRequest.Number},
			reviewer:  e.Comment.User.Login, reviewerType: e.Comment.User.Type,
			authorAssociation: e.Comment.AuthorAssociation,
			eventBody:         e.Comment.Body, eventPath: e.Comment.Path, eventLine: line,
		}, true, nil

	case "pull_request":
		var e struct {
			Action     string `json:"action"`
			Repository struct {
				FullName string `json:"full_name"`
			} `json:"repository"`
			PullRequest struct {
				Number int `json:"number"`
				Head   struct {
					Ref string `json:"ref"`
					SHA string `json:"sha"`
				} `json:"head"`
			} `json:"pull_request"`
		}
		if err := json.Unmarshal(body, &e); err != nil {
			return autofixEvent{}, false, err
		}
		if e.Action != "closed" {
			return autofixEvent{}, false, nil
		}
		return autofixEvent{
			kind: "close", repo: e.Repository.FullName,
			branch: e.PullRequest.Head.Ref, headSHA: e.PullRequest.Head.SHA,
			prNumbers: []int{e.PullRequest.Number},
		}, true, nil
	}
	return autofixEvent{}, false, nil
}

func (i *ingest) githubAutofix(ctx context.Context, event, deliveryID string, body []byte) (_ httpResponse, err error) {
	ev, matched, parseErr := parseAutofixWebhook(event, body)
	if parseErr != nil {
		return reply(http.StatusBadRequest, "bad JSON"), nil
	}
	if !matched || !slices.Contains(i.repos, ev.repo) {
		return reply(http.StatusOK, "ignored"), nil
	}
	taskID, ok := parseAgentBranch(ev.branch)
	if !ok {
		return reply(http.StatusOK, "ignored"), nil
	}
	task, exists, err := i.store.Get(ctx, taskID)
	if err != nil {
		return httpResponse{}, err
	}
	if !exists || task.Repo != ev.repo || task.PRNumber <= 0 {
		return reply(http.StatusOK, "ignored"), nil
	}
	if len(ev.prNumbers) > 0 && !slices.Contains(ev.prNumbers, task.PRNumber) {
		return reply(http.StatusOK, "ignored"), nil
	}
	delivery := "github:" + deliveryID
	if ev.kind == "close" {
		return i.closePRWait(ctx, delivery, task)
	}

	on, err := triggerEnabled(ctx, i.settings, "github")
	if err != nil {
		return httpResponse{}, err
	}
	if !on {
		return reply(http.StatusOK, "ignored"), nil
	}
	if !i.autoTriggerBudgetOK(ctx, "github") {
		return reply(http.StatusOK, "daily_limit"), nil
	}
	if ev.kind == "review" {
		if isBotUser(ev.reviewerType, ev.reviewer) || !slices.Contains(autofixTrusted, ev.authorAssociation) {
			return reply(http.StatusOK, "ignored"), nil
		}
	}
	if ev.headSHA == "" || ev.headSHA != task.HeadSHA {
		return reply(http.StatusOK, "ignored"), nil
	}
	if task.WaitKind != waitKindCI || task.WaitToken == "" {
		return reply(http.StatusOK, "ignored"), nil
	}
	if task.LastAutofixSHA == ev.headSHA {
		return reply(http.StatusOK, "ignored"), nil
	}
	if task.permission() == permissionPlan {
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

	// Enforce the per-PR attempt cap (5) before fetching logs or resuming.
	if task.AutofixAttempt >= autofixMaxAttempts {
		reason := "CI が失敗しました（自動修正の上限に到達）"
		if ev.kind == "review" {
			reason = "レビューの指摘: " + ev.reviewer
		}
		_, err = i.store.ClaimAutofix(ctx, task.id(), ev.headSHA, map[string]any{
			"last_autofix_sha": ev.headSHA,
			"autofix_status":   autofixStatusLimitReached,
			"autofix_reason":   reason,
		})
		if err != nil {
			return httpResponse{}, err
		}
		return reply(http.StatusOK, "limit_reached"), nil
	}

	allowed, err := i.consumeAutoTriggerQuota(ctx, "github")
	if err != nil {
		return httpResponse{}, err
	}
	if !allowed {
		return reply(http.StatusOK, "trigger_limit"), nil
	}

	if i.host == nil || i.blobs == nil {
		return reply(http.StatusOK, "ignored"), nil
	}
	attempt := task.AutofixAttempt + 1
	reason, fullLog, summary, ok, fetchErr := i.collectAutofixContext(ctx, ev, task)
	if fetchErr != nil {
		_, updateErr := i.store.Update(ctx, task.id(), []string{task.Status}, map[string]any{
			"autofix_reason": reason,
		})
		return reply(http.StatusOK, "ignored"), updateErr
	}
	if !ok {
		return reply(http.StatusOK, "ignored"), nil
	}

	logKey := fmt.Sprintf("artifacts/%s/ci-%d.log", task.id(), attempt)
	if err = i.blobs.Put(ctx, logKey, []byte(fullLog)); err != nil {
		return httpResponse{}, err
	}

	msgText := fmt.Sprintf("[PR Auto-fix #%d] %s\n詳細ログ: %s\n\n%s",
		attempt, reason, logKey, trimHeadTail(summary, autofixMessageLimit/2, autofixMessageLimit/2))
	updatedMessages := append(slices.Clone(task.Messages), taskMessage{
		Text: msgText, At: i.now().Unix(), Kind: messageKindAutofix,
	})

	claimed, err := i.store.ClaimAutofix(ctx, task.id(), ev.headSHA, map[string]any{
		"last_autofix_sha":   ev.headSHA,
		"autofix_attempt":    attempt,
		"autofix_reason":     reason,
		"autofix_status":     autofixStatusFixing,
		"autofix_started_at": i.now().Unix(),
		"messages":           updatedMessages,
		"wait_token":         nil,
		"wait_kind":          nil,
	})
	if err != nil {
		return httpResponse{}, err
	}
	if !claimed {
		return reply(http.StatusOK, "duplicate"), nil
	}

	if err = i.flow.Resume(ctx, task.WaitToken, map[string]string{"action": "autofix"}); err != nil {
		rollback := map[string]any{
			"last_autofix_sha":   task.LastAutofixSHA,
			"autofix_attempt":    task.AutofixAttempt,
			"autofix_reason":     task.AutofixReason,
			"autofix_status":     task.AutofixStatus,
			"autofix_started_at": task.AutofixStartedAt,
			"messages":           task.Messages,
			"wait_token":         task.WaitToken,
			"wait_kind":          task.WaitKind,
		}
		_, undo := i.store.Update(context.WithoutCancel(ctx), task.id(), []string{task.Status}, rollback)
		if errors.Is(err, errStaleToken) {
			err = undo
			return reply(http.StatusOK, "ignored"), err
		}
		err = errors.Join(err, undo)
		return httpResponse{}, err
	}
	return reply(http.StatusAccepted, task.id()), nil
}

func (i *ingest) collectAutofixContext(ctx context.Context, ev autofixEvent, task taskRecord) (reason, fullLog, summary string, ok bool, err error) {
	token, err := i.host.Token(ctx, ev.repo, tokenReadAutofix)
	if err != nil {
		return "GitHub から情報を取得できませんでした", "", "", false, err
	}
	if ev.kind == "ci" {
		checks, err := i.host.FailedChecks(ctx, token, ev.repo, ev.headSHA)
		if err != nil {
			return "CI ログを取得できませんでした", "", "", false, err
		}
		if len(checks) == 0 {
			return "", "", "", false, nil
		}
		var full, brief strings.Builder
		for _, c := range checks {
			fmt.Fprintf(&full, "=== %s (%s) ===\n%s\n\n", c.Name, c.Conclusion, c.Log)
			fmt.Fprintf(&brief, "- %s (%s)\n%s\n", c.Name, c.Conclusion, trimHeadTail(c.Log, 300, 700))
		}
		return "CI が失敗: " + checks[0].Name, full.String(), brief.String(), true, nil
	}

	comments, err := i.host.ReviewComments(ctx, token, ev.repo, task.PRNumber)
	if err != nil {
		return "レビュー内容を取得できませんでした", "", "", false, err
	}
	var full, brief strings.Builder
	if body := strings.TrimSpace(ev.eventBody); body != "" {
		masked := sanitizeReviewBody(body)
		loc := ""
		if ev.eventPath != "" {
			loc = fmt.Sprintf(" (%s:%d)", ev.eventPath, ev.eventLine)
		}
		fmt.Fprintf(&full, "=== %s%s ===\n%s\n\n", ev.reviewer, loc, masked)
		fmt.Fprintf(&brief, "- %s%s: %s\n", ev.reviewer, loc, masked)
	}
	for _, c := range comments {
		if isBotUser(c.AuthorType, c.Author) || !slices.Contains(autofixTrusted, c.AuthorAssociation) {
			continue
		}
		loc := ""
		if c.Path != "" {
			loc = fmt.Sprintf(" (%s:%d)", c.Path, c.Line)
		}
		fmt.Fprintf(&full, "=== %s%s ===\n%s\n\n", c.Author, loc, c.Body)
		fmt.Fprintf(&brief, "- %s%s: %s\n", c.Author, loc, c.Body)
	}
	if full.Len() == 0 {
		return "", "", "", false, nil
	}
	return "レビューの指摘: " + ev.reviewer, full.String(), brief.String(), true, nil
}

func (i *ingest) closePRWait(ctx context.Context, delivery string, task taskRecord) (_ httpResponse, err error) {
	if task.WaitToken == "" {
		return reply(http.StatusOK, "ignored"), nil
	}
	action := ""
	set := map[string]any{"wait_token": nil, "wait_kind": nil}
	switch task.WaitKind {
	case waitKindCI:
		action = "close"
		if task.AutofixStatus == autofixStatusFixing || task.AutofixStatus == autofixStatusAwaitingApproval {
			set["autofix_status"] = autofixStatusDiscarded
		}
	case waitKindApproval:
		if task.AutofixStatus != autofixStatusAwaitingApproval {
			return reply(http.StatusOK, "ignored"), nil
		}
		action = "discard"
		set["status"] = statusDiscarded
		set["autofix_status"] = autofixStatusDiscarded
	default:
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

	updated, err := i.store.Update(ctx, task.id(), []string{task.Status}, set)
	if err != nil {
		return httpResponse{}, err
	}
	if !updated {
		return reply(http.StatusOK, "ignored"), nil
	}
	if err = i.flow.Resume(ctx, task.WaitToken, map[string]string{"action": action}); err != nil {
		rollback := map[string]any{
			"status": task.Status, "autofix_status": task.AutofixStatus,
			"wait_token": task.WaitToken, "wait_kind": task.WaitKind,
		}
		toStatus := task.Status
		if s, ok := set["status"].(string); ok {
			toStatus = s
		}
		_, undo := i.store.Update(context.WithoutCancel(ctx), task.id(), []string{toStatus}, rollback)
		if errors.Is(err, errStaleToken) {
			err = undo
			return reply(http.StatusOK, "ignored"), err
		}
		err = errors.Join(err, undo)
		return httpResponse{}, err
	}
	return reply(http.StatusOK, "closed"), nil
}
