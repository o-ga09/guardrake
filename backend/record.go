package main

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"
)

// auditTTL is how long an entry of the audit log is kept.
const auditTTL = 90 * 24 * time.Hour

// taskRecord is a task as the table holds it.
type taskRecord struct {
	PK              string        `dynamodbav:"pk"`
	Status          string        `dynamodbav:"status"`
	Reason          string        `dynamodbav:"reason,omitempty"`
	SourceChannel   string        `dynamodbav:"source_channel"`
	Repo            string        `dynamodbav:"repo"`
	Branch          string        `dynamodbav:"branch"`
	UserPrompt      string        `dynamodbav:"user_prompt"`
	CreatedAt       int64         `dynamodbav:"created_at"`
	UpdatedAt       int64         `dynamodbav:"updated_at"`
	Title           string        `dynamodbav:"title,omitempty"`
	Origin          string        `dynamodbav:"origin,omitempty"`
	IssueNumber     int           `dynamodbav:"issue_number,omitempty"`
	SlackThreadTS   string        `dynamodbav:"slack_thread_ts,omitempty"`
	SlackNotify     bool          `dynamodbav:"slack_notify,omitempty"`
	AddTests        bool          `dynamodbav:"add_tests,omitempty"`
	TimeoutMinutes  int           `dynamodbav:"timeout_minutes,omitempty"`
	Requester       string        `dynamodbav:"requester,omitempty"`
	Permission      string        `dynamodbav:"permission,omitempty"`
	BaseSHA         string        `dynamodbav:"base_sha,omitempty"`
	HeadSHA         string        `dynamodbav:"head_sha,omitempty"`
	LastAutofixSHA  string        `dynamodbav:"last_autofix_sha,omitempty"`
	WaitToken       string        `dynamodbav:"wait_token,omitempty"`
	WaitKind        string        `dynamodbav:"wait_kind,omitempty"`
	ExecutionARN    string        `dynamodbav:"execution_arn,omitempty"`
	PatchSHA256     string        `dynamodbav:"patch_sha256,omitempty"`
	DurationSeconds int           `dynamodbav:"duration_seconds,omitempty"`
	Summary         string        `dynamodbav:"summary,omitempty"`
	Messages        []taskMessage `dynamodbav:"messages,omitempty"`
	ApprovedBy      string        `dynamodbav:"approved_by,omitempty"`
	ApprovedAt      int64         `dynamodbav:"approved_at,omitempty"`
	PRNumber        int           `dynamodbav:"pr_number,omitempty"`
	PRURL           string        `dynamodbav:"pr_url,omitempty"`
	AutofixAttempt   int           `dynamodbav:"autofix_attempt,omitempty"`
	AutofixReason    string        `dynamodbav:"autofix_reason,omitempty"`
	AutofixStatus    string        `dynamodbav:"autofix_status,omitempty"`
	AutofixStartedAt int64         `dynamodbav:"autofix_started_at,omitempty"`
	Usage            *taskUsage    `dynamodbav:"usage,omitempty"`
	AllowedDomains   []string      `dynamodbav:"allowed_domains,omitempty"`
	BlockedHosts     []string      `dynamodbav:"blocked_hosts,omitempty"`
}

// taskMessage is a later instruction of the user or an Auto-fix trigger note.
type taskMessage struct {
	Text string `dynamodbav:"text"`
	At   int64  `dynamodbav:"at"`
	Kind string `dynamodbav:"kind,omitempty"`
}

func newTaskRecord(r Request, now time.Time) taskRecord {
	return taskRecord{
		PK: "task#" + r.TaskID, Status: statusQueued,
		SourceChannel: r.SourceChannel, Repo: r.SourceMetadata.Repo, Branch: r.SourceMetadata.Branch,
		IssueNumber: r.SourceMetadata.IssueNumber, SlackThreadTS: r.SourceMetadata.SlackThreadTS,
		UserPrompt: r.UserPrompt, CreatedAt: now.Unix(), UpdatedAt: now.Unix(),
		Title: r.Title, Origin: r.Origin, AddTests: r.AddTests, SlackNotify: r.SlackNotify,
		TimeoutMinutes: r.TimeoutMinutes, Requester: r.Requester,
		Permission: cmp.Or(r.Permission, permissionAsk),
	}
}

func (t taskRecord) id() string { return strings.TrimPrefix(t.PK, "task#") }

// number is the part of the ID that people use.
func (t taskRecord) number() string { return strings.TrimPrefix(t.id(), "task_") }

// permission returns the task's permission level, defaulting to ask.
func (t taskRecord) permission() string { return cmp.Or(t.Permission, permissionAsk) }

// title is the one the user gave, or the first line of the request.
func (t taskRecord) title() string {
	if t.Title != "" {
		return t.Title
	}
	line, _, _ := strings.Cut(t.UserPrompt, "\n")
	if r := []rune(line); len(r) > 80 {
		return string(r[:80]) + "…"
	}
	return line
}

// request is the task as a message of a queue. Untrusted Auto-fix inputs are
// kept separate from user instructions.
func (t taskRecord) request() Request {
	prompt := t.UserPrompt
	var autofixInput string
	for _, m := range t.Messages {
		if m.Kind == messageKindAutofix {
			autofixInput = m.Text
			continue
		}
		prompt += "\n\n" + m.Text
	}
	return Request{
		TaskID: t.id(), SourceChannel: t.SourceChannel, Status: "pending", UserPrompt: prompt,
		SourceMetadata: SourceMetadata{Repo: t.Repo, Branch: t.Branch, IssueNumber: t.IssueNumber, SlackThreadTS: t.SlackThreadTS},
		TimeoutMinutes: t.TimeoutMinutes, AddTests: t.AddTests, AutofixInput: autofixInput,
		AllowedDomains: slices.Clone(t.AllowedDomains),
	}
}

type auditEntry struct {
	PK        string `dynamodbav:"pk" json:"-"`
	At        string `dynamodbav:"at" json:"at"`
	Action    string `dynamodbav:"action" json:"action"`
	Target    string `dynamodbav:"target" json:"target"`
	Actor     string `dynamodbav:"actor" json:"actor"`
	Result    string `dynamodbav:"result" json:"result"`
	ExpiresAt int64  `dynamodbav:"expires_at" json:"-"`
}

// appStore is what the web API and the function of the repository keep.
type appStore interface {
	taskStore
	List(ctx context.Context) ([]taskRecord, error)
	// Setting reads into out, which keeps its values when nothing is saved.
	Setting(ctx context.Context, name string, out any) error
	PutSetting(ctx context.Context, name string, value any) error
	AuditLog(ctx context.Context) ([]auditEntry, error)
	ListEgressRequests(ctx context.Context) ([]egressRequest, error)
	GetEgressRequest(ctx context.Context, host string) (egressRequest, bool, error)
	PutEgressRequest(ctx context.Context, req egressRequest) error
	AddTaskAllowedDomain(ctx context.Context, taskID, host string) (bool, error)
}
