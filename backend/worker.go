package main

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"time"

	"github.com/aws/aws-lambda-go/events"
)

const (
	// maxTaskTimeout leaves the function, which stops after 30 minutes, time
	// to save what the task did.
	maxTaskTimeout = 28 * time.Minute
	// saveTime is kept at the end of an invocation to save the outcome.
	saveTime = time.Minute
	// workspaceLimit bounds the unpacked size of a workspace.
	workspaceLimit = 1 << 30
)

// taskResult is what a task leaves behind.
type taskResult struct {
	patch  []byte
	log    []byte
	passed bool
}

// worker runs the tasks of the queue.
type worker struct {
	store taskStore
	blobs blobs
	run   func(ctx context.Context, workspace, prompt string, timeout time.Duration) (taskResult, error)
}

// handle reports a message as failed only when the state of its task could not
// be read or written. A task that fails is a finished one: running it again
// would pay the model again.
func (w *worker) handle(ctx context.Context, e events.SQSEvent) (events.SQSEventResponse, error) {
	var res events.SQSEventResponse
	for _, m := range e.Records {
		if err := w.process(ctx, m); err != nil {
			slog.Error("message", "id", m.MessageId, "error", err)
			res.BatchItemFailures = append(res.BatchItemFailures, events.SQSBatchItemFailure{ItemIdentifier: m.MessageId})
		}
	}
	return res, nil
}

func (w *worker) process(ctx context.Context, m events.SQSMessage) error {
	var r Request
	if err := json.Unmarshal([]byte(m.Body), &r); err != nil {
		return fmt.Errorf("read the request: %w", err)
	}
	started, err := w.store.Transition(ctx, r.TaskID, statusQueued, statusRunning, "")
	if err != nil {
		return err
	}
	if !started {
		// The message is back although the task is still running: the function
		// stopped before it could say how the task ended.
		if m.Attributes["ApproximateReceiveCount"] != "1" {
			_, err = w.store.Transition(ctx, r.TaskID, statusRunning, statusFailed, "the worker stopped during the task")
		}
		return err
	}

	runCtx := ctx
	if end, ok := ctx.Deadline(); ok {
		var stop context.CancelFunc
		runCtx, stop = context.WithDeadline(ctx, end.Add(-saveTime))
		defer stop()
	}
	result, runErr := w.execute(runCtx, r)
	// The outcome is saved even when the time of the invocation is over.
	save, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()

	status, reason := statusAwaitingApproval, ""
	switch {
	case runErr != nil:
		status, reason = statusFailed, runErr.Error()
		result.log = append(result.log, []byte("\n"+reason+"\n")...)
	case !result.passed:
		status, reason = statusFailed, "the tests failed"
	case len(result.patch) == 0:
		status, reason = statusFailed, "nothing was changed"
	}
	prefix := "artifacts/" + r.TaskID + "/"
	if err := errors.Join(
		w.blobs.Put(save, prefix+"patch.diff", result.patch),
		w.blobs.Put(save, prefix+"test.log", result.log),
	); err != nil {
		status, reason = statusFailed, "the artifacts could not be saved: "+err.Error()
	}
	_, err = w.store.Transition(save, r.TaskID, statusRunning, status, reason)
	return err
}

func (w *worker) execute(ctx context.Context, r Request) (taskResult, error) {
	dir, err := os.MkdirTemp("", "guardrake-workspace-")
	if err != nil {
		return taskResult{}, err
	}
	defer os.RemoveAll(dir)
	// The workspace is put there by whoever holds the credentials of the
	// repository; the worker has none.
	archive, err := w.blobs.Get(ctx, "workspaces/"+r.TaskID+".tar.gz")
	if err != nil {
		return taskResult{}, fmt.Errorf("get the workspace: %w", err)
	}
	defer archive.Close()
	if err := extract(archive, dir); err != nil {
		return taskResult{}, fmt.Errorf("unpack the workspace: %w", err)
	}
	return w.run(ctx, dir, r.UserPrompt, taskTimeout(r.TimeoutMinutes))
}

func taskTimeout(minutes int) time.Duration {
	switch minutes {
	case 5:
		return 5 * time.Minute
	case 30:
		return maxTaskTimeout
	}
	return 10 * time.Minute
}

// extract unpacks a .tar.gz of a tree into dir. Only directories and regular
// files are taken: a link could name something of the host.
func extract(archive io.Reader, dir string) error {
	gz, err := gzip.NewReader(archive)
	if err != nil {
		return err
	}
	defer gz.Close()
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	tr := tar.NewReader(gz)
	var size int64
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if h.Typeflag != tar.TypeDir && h.Typeflag != tar.TypeReg {
			continue
		}
		if !filepath.IsLocal(h.Name) {
			return fmt.Errorf("%q leaves the workspace", h.Name)
		}
		name := path.Clean(h.Name)
		if h.Typeflag == tar.TypeDir {
			if err := root.MkdirAll(name, 0o755); err != nil {
				return err
			}
			continue
		}
		if size += h.Size; size > workspaceLimit {
			return errors.New("the workspace is too large")
		}
		if err := root.MkdirAll(path.Dir(name), 0o755); err != nil {
			return err
		}
		f, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, fs.FileMode(h.Mode)&0o755|0o600)
		if err != nil {
			return err
		}
		_, err = io.Copy(f, tr)
		if err := errors.Join(err, f.Close()); err != nil {
			return err
		}
	}
}
