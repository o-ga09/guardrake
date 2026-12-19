package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"strings"
	"time"
)

// The states of a task, as docs/spec/03-backend.md names them.
const (
	statusQueued           = "queued"
	statusRunning          = "running"
	statusAwaitingApproval = "awaiting_approval"
	statusFailed           = "failed"
	// statusApproved is a task whose pull request is being made.
	statusApproved  = "approved"
	statusCompleted = "completed"
	statusDiscarded = "discarded"
	statusExpired   = "expired"

	// waitKindApproval and waitKindCI mark which wait state owns wait_token,
	// so that an approval request cannot resume a CI wait and vice versa.
	waitKindApproval = "approval"
	waitKindCI       = "ci"

	// Permission levels, matching web/lib/api/schemas.ts.
	permissionAsk      = "ask"
	permissionAutoEdit = "auto_edit"
	permissionPlan     = "plan"
	permissionBypass   = "bypass"

	// Actions of the repository function invoked by the state machine.
	actionPrepare = "prepare"
	actionPublish = "publish"

	// Auto-fix attempt limit and statuses, matching web/lib/api/schemas.ts.
	autofixMaxAttempts            = 5
	autofixStatusFixing           = "fixing"
	autofixStatusAwaitingApproval = "awaiting_approval"
	autofixStatusLimitReached     = "limit_reached"
	autofixStatusApplied          = "applied"
	autofixStatusDiscarded        = "discarded"

	messageKindAutofix = "autofix"
)

// errStaleToken reports that a task token has already been used or timed out.
var errStaleToken = errors.New("the task token is no longer valid")

func validPermission(p string) bool {
	return p == permissionAsk || p == permissionAutoEdit || p == permissionPlan || p == permissionBypass
}

func validAutofixStatus(s string) bool {
	return s == autofixStatusFixing || s == autofixStatusAwaitingApproval ||
		s == autofixStatusLimitReached || s == autofixStatusApplied || s == autofixStatusDiscarded
}

// executionName turns an arbitrary delivery key into a deterministic Step
// Functions execution name (1..80 characters of [0-9A-Za-z_-]).
func executionName(delivery string) string {
	var b strings.Builder
	for _, r := range delivery {
		if b.Len() >= 60 {
			break
		}
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	sum := sha256.Sum256([]byte(delivery))
	if b.Len() == 0 {
		return "exec-" + hex.EncodeToString(sum[:8])
	}
	return b.String() + "-" + hex.EncodeToString(sum[:8])
}

// Request is a task as the intake creates it and the worker receives it.
type Request struct {
	TaskID         string         `json:"task_id"`
	SourceChannel  string         `json:"source_channel"`
	SourceMetadata SourceMetadata `json:"source_metadata"`
	UserPrompt     string         `json:"user_prompt"`
	Status         string         `json:"status"`
	// TimeoutMinutes is 5, 10 or 30. 0 is the default.
	TimeoutMinutes int    `json:"timeout_minutes,omitempty"`
	Title          string `json:"title,omitempty"`
	// Origin is the issue or pull request the user of the web UI named.
	Origin      string `json:"origin,omitempty"`
	AddTests    bool   `json:"add_tests,omitempty"`
	SlackNotify bool   `json:"slack_notify,omitempty"`
	Requester   string `json:"requester,omitempty"`
	Permission  string `json:"permission,omitempty"`
	Action      string `json:"action,omitempty"`
	// Revise has the worker start from the patch the task already has.
	Revise bool `json:"revise,omitempty"`
	// Autofix marks an automatic fix run triggered after a PR was opened.
	Autofix bool `json:"autofix,omitempty"`
	// AutofixInput holds untrusted CI logs or review comments for Auto-fix.
	AutofixInput string `json:"autofix_input,omitempty"`
	// AllowedDomains are hosts approved specifically for this task (applied on retry/revise).
	AllowedDomains []string `json:"allowed_domains,omitempty"`
}

// flowInput is the input of a state machine execution.
type flowInput struct {
	TaskID  string `json:"task_id"`
	Revise  bool   `json:"revise"`
	Autofix bool   `json:"autofix"`
	Reason  string `json:"reason"`
}

// SourceMetadata is where a request came from.
type SourceMetadata struct {
	Repo          string `json:"repo"`
	Branch        string `json:"branch"`
	IssueNumber   int    `json:"issue_number,omitempty"`
	SlackThreadTS string `json:"slack_thread_ts,omitempty"`
}

// taskStore keeps the state of tasks.
type taskStore interface {
	// Claim records a delivery and reports whether it was not recorded before.
	Claim(ctx context.Context, delivery string) (bool, error)
	Release(ctx context.Context, delivery string) error
	NextID(ctx context.Context) (string, error)
	Create(ctx context.Context, r Request) error
	Get(ctx context.Context, id string) (taskRecord, bool, error)
	// Transition changes the state of a task that is in the state from, and
	// reports whether it was.
	Transition(ctx context.Context, id, from, to, reason string) (bool, error)
	// Update sets attributes of a task that is in one of the states from, and
	// reports whether it was. A nil value removes the attribute.
	Update(ctx context.Context, id string, from []string, set map[string]any) (bool, error)
	// ClaimAutofix atomically updates a task that is waiting on CI for sha and
	// has not yet started auto-fix for that sha.
	ClaimAutofix(ctx context.Context, id, sha string, set map[string]any) (bool, error)
	Audit(ctx context.Context, e auditEntry) error
	DailyUsage(ctx context.Context, date string) (dailyUsage, error)
	AddDailyUsage(ctx context.Context, date string, u taskUsage) (dailyUsage, error)
	MarkDailyWarned(ctx context.Context, date string) (bool, error)
	RecordBlockedEgress(ctx context.Context, host, taskID, repo string, count int, at time.Time) error
	IncrementTriggerRun(ctx context.Context, channel, date string) (int, error)
}

// flow drives tasks through the Step Functions state machine.
type flow interface {
	Start(ctx context.Context, name string, input any) error
	Resume(ctx context.Context, token string, output any) error
	Fail(ctx context.Context, token, cause string) error
}

// blobs keeps the files of tasks.
type blobs interface {
	Get(ctx context.Context, key string) (io.ReadCloser, error)
	Put(ctx context.Context, key string, data []byte) error
}
