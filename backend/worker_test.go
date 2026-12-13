package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/aws/aws-lambda-go/events"
)

func archive(t *testing.T, headers ...*tar.Header) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, h := range headers {
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(make([]byte, h.Size)); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(tw.Close(), gz.Close()); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func file(name string) *tar.Header {
	return &tar.Header{Name: name, Typeflag: tar.TypeReg, Mode: 0o644, Size: 1}
}

func message(t *testing.T, r Request, receives string) events.SQSEvent {
	t.Helper()
	body, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	return events.SQSEvent{Records: []events.SQSMessage{{
		MessageId: "m1", Body: string(body),
		Attributes: map[string]string{"ApproximateReceiveCount": receives},
	}}}
}

func newWorker(t *testing.T, result taskResult, err error) (*worker, *fakeStore, fakeBlobs) {
	t.Helper()
	store := newFakeStore()
	store.status["task_1"] = statusQueued
	blobs := fakeBlobs{"workspaces/task_1.tar.gz": archive(t, file("go.mod"))}
	return &worker{
		store: store,
		blobs: blobs,
		run: func(_ context.Context, workspace, _ string, _ []byte, _ time.Duration) (taskResult, error) {
			if _, statErr := os.Stat(filepath.Join(workspace, "go.mod")); statErr != nil {
				t.Errorf("workspace: %v", statErr)
			}
			return result, err
		},
	}, store, blobs
}

func work(t *testing.T, w *worker, e events.SQSEvent) {
	t.Helper()
	res, err := w.handle(context.Background(), e)
	if err != nil || len(res.BatchItemFailures) != 0 {
		t.Fatalf("err %v, failures %v", err, res.BatchItemFailures)
	}
}

var request = Request{TaskID: "task_1", UserPrompt: "x"}

func TestWorkerWaitsForApprovalAfterPassingTests(t *testing.T) {
	w, store, blobs := newWorker(t, taskResult{patch: []byte("diff"), log: []byte("ok"), passed: true}, nil)
	work(t, w, message(t, request, "1"))
	if store.status["task_1"] != statusAwaitingApproval {
		t.Errorf("status %q", store.status["task_1"])
	}
	if string(blobs["artifacts/task_1/patch.diff"]) != "diff" || string(blobs["artifacts/task_1/test.log"]) != "ok" {
		t.Errorf("artifacts %q", blobs)
	}
}

func TestWorkerFails(t *testing.T) {
	for name, tc := range map[string]struct {
		result taskResult
		err    error
	}{
		"failing tests": {result: taskResult{patch: []byte("diff")}},
		"no change":     {result: taskResult{passed: true}},
		"error":         {err: errors.New("boot")},
	} {
		w, store, blobs := newWorker(t, tc.result, tc.err)
		work(t, w, message(t, request, "1"))
		if store.status["task_1"] != statusFailed || store.reason["task_1"] == "" {
			t.Errorf("%s: status %q, reason %q", name, store.status["task_1"], store.reason["task_1"])
		}
		if _, ok := blobs["artifacts/task_1/test.log"]; !ok {
			t.Errorf("%s: no log", name)
		}
	}
}

func TestWorkerFailsWithoutAWorkspace(t *testing.T) {
	w, store, blobs := newWorker(t, taskResult{}, nil)
	delete(blobs, "workspaces/task_1.tar.gz")
	work(t, w, message(t, request, "1"))
	if store.status["task_1"] != statusFailed {
		t.Errorf("status %q", store.status["task_1"])
	}
}

func TestWorkerDoesNotRunATaskTwice(t *testing.T) {
	w, store, blobs := newWorker(t, taskResult{}, nil)
	store.status["task_1"] = statusAwaitingApproval
	work(t, w, message(t, request, "2"))
	if store.status["task_1"] != statusAwaitingApproval || len(blobs) != 1 {
		t.Errorf("status %q, %d objects", store.status["task_1"], len(blobs))
	}
}

func TestWorkerFailsATaskThatWasCutOff(t *testing.T) {
	w, store, _ := newWorker(t, taskResult{}, nil)
	store.status["task_1"] = statusRunning
	work(t, w, message(t, request, "2"))
	if store.status["task_1"] != statusFailed {
		t.Errorf("status %q", store.status["task_1"])
	}
}

func TestTaskTimeout(t *testing.T) {
	for minutes, want := range map[int]time.Duration{
		0: 10 * time.Minute, 5: 5 * time.Minute, 30: 28 * time.Minute, 7: 10 * time.Minute,
	} {
		if got := taskTimeout(minutes); got != want {
			t.Errorf("%d: %s, want %s", minutes, got, want)
		}
	}
}

func TestExtractStaysInTheDirectory(t *testing.T) {
	for name, h := range map[string]*tar.Header{
		"parent":   file("../escape"),
		"absolute": file("/escape"),
	} {
		if err := extract(bytes.NewReader(archive(t, h)), t.TempDir()); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	dir := t.TempDir()
	link := &tar.Header{Name: "link", Typeflag: tar.TypeSymlink, Linkname: "/etc/hosts"}
	if err := extract(bytes.NewReader(archive(t, link)), dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(dir, "link")); err == nil {
		t.Error("a symlink was created")
	}
}

func TestWorkerStopsATaskBeforeTheFunctionDoes(t *testing.T) {
	w, _, _ := newWorker(t, taskResult{}, nil)
	var got time.Time
	w.run = func(ctx context.Context, _, _ string, _ []byte, _ time.Duration) (taskResult, error) {
		got, _ = ctx.Deadline()
		return taskResult{}, nil
	}
	end := time.Now().Add(30 * time.Minute)
	ctx, cancel := context.WithDeadline(context.Background(), end)
	defer cancel()
	if _, err := w.handle(ctx, message(t, request, "1")); err != nil {
		t.Fatal(err)
	}
	if !got.Equal(end.Add(-saveTime)) {
		t.Errorf("deadline %s, want %s", got, end.Add(-saveTime))
	}
}
