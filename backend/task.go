package main

import (
	"context"
	"io"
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

	// actionPublish asks the function of the repository to open the pull
	// request. Without it, the message asks for a workspace.
	actionPublish = "publish"
)

// Request is a task as the intake puts it on the queue.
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
	Action      string `json:"action,omitempty"`
	// Revise has the worker start from the patch the task already has.
	Revise bool `json:"revise,omitempty"`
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
	// Transition changes the state of a task that is in the state from, and
	// reports whether it was.
	Transition(ctx context.Context, id, from, to, reason string) (bool, error)
	// Update sets attributes of a task that is in one of the states from, and
	// reports whether it was.
	Update(ctx context.Context, id string, from []string, set map[string]any) (bool, error)
}

type queue interface {
	Send(ctx context.Context, body string) error
}

// blobs keeps the files of tasks.
type blobs interface {
	Get(ctx context.Context, key string) (io.ReadCloser, error)
	Put(ctx context.Context, key string, data []byte) error
}
