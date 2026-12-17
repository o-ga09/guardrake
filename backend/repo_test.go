package main

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeHost keeps the repository in a bare repository of the host.
type fakeHost struct {
	remote  string
	opened  []string
	found   *pullRequest
	checks  []failedCheck
	reviews []reviewComment
	headSHA string
	err     error
}

func (h *fakeHost) Token(context.Context, string, tokenScope) (string, error) { return "", h.err }
func (h *fakeHost) Remote(string) string                                      { return h.remote }
func (h *fakeHost) FindPullRequest(context.Context, string, string, string) (*pullRequest, error) {
	return h.found, nil
}
func (h *fakeHost) OpenPullRequest(_ context.Context, _, _, head, base, _, _ string) (*pullRequest, error) {
	h.opened = append(h.opened, head+" -> "+base)
	return &pullRequest{Number: 7, URL: "https://example.test/pr/7"}, nil
}
func (h *fakeHost) FailedChecks(context.Context, string, string, string) ([]failedCheck, error) {
	return h.checks, h.err
}
func (h *fakeHost) ReviewComments(context.Context, string, string, int) ([]reviewComment, error) {
	return h.reviews, h.err
}
func (h *fakeHost) PullRequestHead(context.Context, string, string, int) (string, error) {
	return h.headSHA, h.err
}

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	g := git{dir: dir, env: []string{
		"GIT_AUTHOR_NAME=a", "GIT_AUTHOR_EMAIL=a@example.test",
		"GIT_COMMITTER_NAME=a", "GIT_COMMITTER_EMAIL=a@example.test",
	}}
	out, err := g.run(context.Background(), nil, args...)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

// newRemote makes a bare repository with one commit on main.
func newRemote(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	remote, work := filepath.Join(root, "remote.git"), filepath.Join(root, "work")
	for _, dir := range []string{remote, work} {
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	gitIn(t, remote, "init", "--quiet", "--bare", "--initial-branch=main")
	gitIn(t, work, "init", "--quiet", "--initial-branch=main")
	if err := os.WriteFile(filepath.Join(work, "main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, work, "add", "--all")
	gitIn(t, work, "commit", "--quiet", "-m", "first")
	gitIn(t, work, "push", "--quiet", remote, "main")
	return remote
}

func newRepoWorker(t *testing.T) (*repoWorker, *fakeStore, fakeBlobs, *fakeHost) {
	t.Helper()
	store, blobs := newFakeStore(), fakeBlobs{}
	host := &fakeHost{remote: newRemote(t)}
	return &repoWorker{store: store, blobs: blobs, repos: []string{"o-ga09/sample"}, host: host},
		store, blobs, host
}

func TestPrepareArchivesTheBranchAndReturnsRequest(t *testing.T) {
	w, store, blobs, host := newRepoWorker(t)
	store.add(taskRecord{
		PK: "task#task_1", Status: statusQueued, Repo: "o-ga09/sample", Branch: "main",
		UserPrompt: "fix", Messages: []taskMessage{{Text: "also this", At: 1}},
	})
	out, err := w.handle(context.Background(), repoInput{Action: actionPrepare, TaskID: "task_1", Revise: true})
	if err != nil {
		t.Fatal(err)
	}
	want := strings.TrimSpace(gitIn(t, host.remote, "rev-parse", "main"))
	if store.records["task_1"].BaseSHA != want || out.Request == nil || !out.Request.Revise || out.Request.UserPrompt != "fix\n\nalso this" || out.RetentionSeconds != 24*3600 {
		t.Fatalf("record %+v, out %+v", store.records["task_1"], out)
	}
	data, err := blobs.Get(context.Background(), "workspaces/task_1.tar.gz")
	if err != nil {
		t.Fatal(err)
	}
	gz, err := gzip.NewReader(data)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for tr := tar.NewReader(gz); ; {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if h.Typeflag == tar.TypeReg {
			names = append(names, h.Name)
		}
	}
	if len(names) != 1 || names[0] != "main.go" {
		t.Errorf("files %v", names)
	}
}

func TestPrepareReturnsErrorForStateMachineCatch(t *testing.T) {
	w, store, _, host := newRepoWorker(t)
	host.err = errNoApp
	store.add(taskRecord{PK: "task#task_1", Status: statusQueued, Repo: "o-ga09/sample", Branch: "main"})
	if _, err := w.handle(context.Background(), repoInput{Action: actionPrepare, TaskID: "task_1"}); !errors.Is(err, errNoApp) {
		t.Fatalf("err %v, want %v", err, errNoApp)
	}
	// State machine Catch updates status; prepare itself does not.
	if store.status["task_1"] != statusQueued {
		t.Errorf("status %q", store.status["task_1"])
	}
}

// approved puts an approved task with a patch of the files in the store.
func approved(t *testing.T, store *fakeStore, blobs fakeBlobs, remote string, files map[string]string) {
	t.Helper()
	dir := t.TempDir()
	clone := filepath.Join(dir, "clone")
	if err := os.Mkdir(clone, 0o700); err != nil {
		t.Fatal(err)
	}
	gitIn(t, clone, "clone", "--quiet", remote, ".")
	for name, content := range files {
		path := filepath.Join(clone, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	gitIn(t, clone, "add", "--all")
	patch := []byte(gitIn(t, clone, "diff", "--cached", "--binary", "--full-index", "--no-renames"))
	blobs["artifacts/task_1/patch.diff"] = patch
	store.add(taskRecord{
		PK: "task#task_1", Status: statusApproved, Repo: "o-ga09/sample", Branch: "main", UserPrompt: "fix",
		BaseSHA: strings.TrimSpace(gitIn(t, clone, "rev-parse", "HEAD")), PatchSHA256: digest(patch),
		ApprovedBy: "dev", ApprovedAt: time.Now().Unix(),
	})
}

func TestPublishPushesThePatchAndOpensAPullRequest(t *testing.T) {
	w, store, blobs, host := newRepoWorker(t)
	approved(t, store, blobs, host.remote, map[string]string{"main.go": "package main\n\n// fixed\n"})
	// Twice: a retry after the push must remain idempotent.
	for range 2 {
		out, err := w.handle(context.Background(), repoInput{Action: actionPublish, TaskID: "task_1"})
		if err != nil {
			t.Fatal(err)
		}
		if out.Outcome != "published" || store.status["task_1"] != statusCompleted || store.records["task_1"].HeadSHA == "" {
			t.Fatalf("out %+v, status %q, record %+v", out, store.status["task_1"], store.records["task_1"])
		}
		store.status["task_1"] = statusApproved
	}
	if got := gitIn(t, host.remote, "show", "agent/task-1:main.go"); got != "package main\n\n// fixed\n" {
		t.Errorf("pushed %q", got)
	}
	if main := gitIn(t, host.remote, "show", "main:main.go"); main != "package main\n" {
		t.Errorf("main was changed: %q", main)
	}
	if host.opened[0] != "agent/task-1 -> main" {
		t.Errorf("opened %v", host.opened)
	}
}

func TestPublishAutoFixAddsCommitAndAuditsPermissionLevel(t *testing.T) {
	w, store, blobs, host := newRepoWorker(t)
	approved(t, store, blobs, host.remote, map[string]string{"main.go": "package main\n\n// first\n"})
	if _, err := w.handle(context.Background(), repoInput{Action: actionPublish, TaskID: "task_1"}); err != nil {
		t.Fatal(err)
	}
	firstSHA := store.records["task_1"].HeadSHA
	host.found = &pullRequest{Number: 7, URL: "https://example.test/pr/7"}

	// Create a second patch on top of agent/task-1.
	clone := t.TempDir()
	gitIn(t, clone, "clone", "--quiet", "--branch", "agent/task-1", host.remote, ".")
	if err := os.WriteFile(filepath.Join(clone, "main.go"), []byte("package main\n\n// first\n// autofix\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, clone, "add", "--all")
	patch := []byte(gitIn(t, clone, "diff", "--cached", "--binary", "--full-index", "--no-renames"))
	blobs["artifacts/task_1/patch.diff"] = patch
	store.add(taskRecord{
		PK: "task#task_1", Status: statusRunning, Repo: "o-ga09/sample", Branch: "main", UserPrompt: "fix",
		BaseSHA: store.records["task_1"].BaseSHA, HeadSHA: firstSHA, PatchSHA256: digest(patch),
		Permission: permissionAutoEdit, UpdatedAt: testNow.Unix(),
	})

	out, err := w.handle(context.Background(), repoInput{Action: actionPublish, TaskID: "task_1", Autofix: true})
	if err != nil {
		t.Fatal(err)
	}
	if out.Outcome != "published" || out.HeadSHA == "" || out.HeadSHA == firstSHA {
		t.Fatalf("out %+v, first %s", out, firstSHA)
	}
	// Parent of the new commit must be the previous PR head (no force-push).
	if parent := strings.TrimSpace(gitIn(t, host.remote, "rev-parse", "agent/task-1^")); parent != firstSHA {
		t.Errorf("parent %s, want %s", parent, firstSHA)
	}
	if last := store.audit[len(store.audit)-1]; last.Actor != permissionAutoEdit || last.Result != "done" {
		t.Errorf("audit %+v", last)
	}
	if store.records["task_1"].AutofixStatus != autofixStatusApplied {
		t.Errorf("autofix_status %q, want %q", store.records["task_1"].AutofixStatus, autofixStatusApplied)
	}
}

func makePatchFromBranch(t *testing.T, remote, branch string, files map[string]string) []byte {
	t.Helper()
	clone := t.TempDir()
	gitIn(t, clone, "clone", "--quiet", "--branch", branch, remote, ".")
	for name, content := range files {
		path := filepath.Join(clone, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	gitIn(t, clone, "add", "--all")
	return []byte(gitIn(t, clone, "diff", "--cached", "--binary", "--full-index", "--no-renames"))
}

func pushCommitToBranch(t *testing.T, remote, branch string, files map[string]string, message string) string {
	t.Helper()
	clone := t.TempDir()
	gitIn(t, clone, "clone", "--quiet", "--branch", branch, remote, ".")
	for name, content := range files {
		path := filepath.Join(clone, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	gitIn(t, clone, "add", "--all")
	gitIn(t, clone, "commit", "--quiet", "-m", message)
	gitIn(t, clone, "push", "--quiet", "origin", branch)
	return strings.TrimSpace(gitIn(t, clone, "rev-parse", "HEAD"))
}

func TestPrepareAutofixArchivesPRHeadAndUpdatesHeadSHA(t *testing.T) {
	w, store, blobs, host := newRepoWorker(t)
	approved(t, store, blobs, host.remote, map[string]string{"main.go": "package main\n\n// first\n"})
	if _, err := w.handle(context.Background(), repoInput{Action: actionPublish, TaskID: "task_1"}); err != nil {
		t.Fatal(err)
	}
	reviewerSHA := pushCommitToBranch(t, host.remote, "agent/task-1", map[string]string{"notes.txt": "reviewer\n"}, "reviewer commit")

	out, err := w.handle(context.Background(), repoInput{Action: actionPrepare, TaskID: "task_1", Revise: true, Autofix: true})
	if err != nil {
		t.Fatal(err)
	}
	if store.records["task_1"].HeadSHA != reviewerSHA || !out.Request.Autofix {
		t.Fatalf("head_sha %q want %q, req %+v", store.records["task_1"].HeadSHA, reviewerSHA, out.Request)
	}
	data, err := blobs.Get(context.Background(), "workspaces/task_1.tar.gz")
	if err != nil {
		t.Fatal(err)
	}
	gz, err := gzip.NewReader(data)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for tr := tar.NewReader(gz); ; {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if h.Typeflag == tar.TypeReg {
			names = append(names, h.Name)
		}
	}
	if !strings.Contains(strings.Join(names, ","), "notes.txt") {
		t.Errorf("archive did not come from PR head: %v", names)
	}
}

func TestPublishAutoFixIsIdempotentOnRetry(t *testing.T) {
	w, store, blobs, host := newRepoWorker(t)
	approved(t, store, blobs, host.remote, map[string]string{"main.go": "package main\n\n// first\n"})
	if _, err := w.handle(context.Background(), repoInput{Action: actionPublish, TaskID: "task_1"}); err != nil {
		t.Fatal(err)
	}
	firstSHA := store.records["task_1"].HeadSHA
	host.found = &pullRequest{Number: 7, URL: "https://example.test/pr/7"}

	patch := makePatchFromBranch(t, host.remote, "agent/task-1", map[string]string{"main.go": "package main\n\n// first\n// autofix\n"})
	blobs["artifacts/task_1/patch.diff"] = patch
	startedAt := testNow.Unix()
	store.add(taskRecord{
		PK: "task#task_1", Status: statusRunning, Repo: "o-ga09/sample", Branch: "main", UserPrompt: "fix",
		BaseSHA: store.records["task_1"].BaseSHA, HeadSHA: firstSHA, PatchSHA256: digest(patch),
		Permission: permissionAutoEdit, AutofixStartedAt: startedAt, UpdatedAt: startedAt + 60,
	})

	out1, err := w.handle(context.Background(), repoInput{Action: actionPublish, TaskID: "task_1", Autofix: true})
	if err != nil || out1.Outcome != "published" {
		t.Fatalf("first publish: out %+v, err %v", out1, err)
	}
	// Simulate a retry after push succeeded before DynamoDB was updated.
	r := store.records["task_1"]
	r.Status = statusRunning
	r.HeadSHA = firstSHA
	r.UpdatedAt = startedAt + 120
	store.add(r)

	out2, err := w.handle(context.Background(), repoInput{Action: actionPublish, TaskID: "task_1", Autofix: true})
	if err != nil || out2.Outcome != "published" {
		t.Fatalf("retry publish: out %+v, err %v", out2, err)
	}
	if out1.HeadSHA != out2.HeadSHA {
		t.Errorf("retry produced different commit: %s vs %s", out1.HeadSHA, out2.HeadSHA)
	}
	// Commit count from main to agent/task-1 should be 2 (initial + 1 autofix), not 3.
	if count := strings.TrimSpace(gitIn(t, host.remote, "rev-list", "--count", "main..agent/task-1")); count != "2" {
		t.Errorf("commit count = %s, want 2", count)
	}
}

func TestPublishAutoFixAppliesOnReviewerCommitOrRejectsConflict(t *testing.T) {
	t.Run("non-conflicting reviewer commit is preserved", func(t *testing.T) {
		w, store, blobs, host := newRepoWorker(t)
		approved(t, store, blobs, host.remote, map[string]string{"main.go": "package main\n\n// first\n"})
		if _, err := w.handle(context.Background(), repoInput{Action: actionPublish, TaskID: "task_1"}); err != nil {
			t.Fatal(err)
		}
		startSHA := store.records["task_1"].HeadSHA
		host.found = &pullRequest{Number: 7, URL: "https://example.test/pr/7"}

		// Auto-fix patch modifies main.go based on startSHA.
		patch := makePatchFromBranch(t, host.remote, "agent/task-1", map[string]string{"main.go": "package main\n\n// first\n// autofix\n"})
		blobs["artifacts/task_1/patch.diff"] = patch

		// Reviewer adds an unrelated file on the PR branch before publish runs.
		reviewerSHA := pushCommitToBranch(t, host.remote, "agent/task-1", map[string]string{"review.txt": "note\n"}, "reviewer note")

		store.add(taskRecord{
			PK: "task#task_1", Status: statusRunning, Repo: "o-ga09/sample", Branch: "main", UserPrompt: "fix",
			BaseSHA: store.records["task_1"].BaseSHA, HeadSHA: startSHA, PatchSHA256: digest(patch),
			Permission: permissionAutoEdit, AutofixStartedAt: testNow.Unix(),
		})
		out, err := w.handle(context.Background(), repoInput{Action: actionPublish, TaskID: "task_1", Autofix: true})
		if err != nil || out.Outcome != "published" {
			t.Fatalf("out %+v, err %v", out, err)
		}
		if parent := strings.TrimSpace(gitIn(t, host.remote, "rev-parse", "agent/task-1^")); parent != reviewerSHA {
			t.Errorf("reviewer commit lost: parent %s, want %s", parent, reviewerSHA)
		}
		if got := gitIn(t, host.remote, "show", "agent/task-1:review.txt"); got != "note\n" {
			t.Errorf("review.txt = %q", got)
		}
	})

	t.Run("conflicting reviewer commit rejects cleanly", func(t *testing.T) {
		w, store, blobs, host := newRepoWorker(t)
		approved(t, store, blobs, host.remote, map[string]string{"main.go": "package main\n\n// first\n"})
		if _, err := w.handle(context.Background(), repoInput{Action: actionPublish, TaskID: "task_1"}); err != nil {
			t.Fatal(err)
		}
		startSHA := store.records["task_1"].HeadSHA
		host.found = &pullRequest{Number: 7, URL: "https://example.test/pr/7"}

		patch := makePatchFromBranch(t, host.remote, "agent/task-1", map[string]string{"main.go": "package main\n\n// autofix change\n"})
		blobs["artifacts/task_1/patch.diff"] = patch
		reviewerSHA := pushCommitToBranch(t, host.remote, "agent/task-1", map[string]string{"main.go": "package main\n\n// reviewer rewrite\n"}, "reviewer conflict")

		store.add(taskRecord{
			PK: "task#task_1", Status: statusRunning, Repo: "o-ga09/sample", Branch: "main", UserPrompt: "fix",
			BaseSHA: store.records["task_1"].BaseSHA, HeadSHA: startSHA, PatchSHA256: digest(patch),
			Permission: permissionAutoEdit, AutofixStartedAt: testNow.Unix(),
		})
		out, err := w.handle(context.Background(), repoInput{Action: actionPublish, TaskID: "task_1", Autofix: true})
		if err != nil {
			t.Fatal(err)
		}
		if out.Outcome != "rejected" {
			t.Fatalf("out %+v, want rejected", out)
		}
		if head := strings.TrimSpace(gitIn(t, host.remote, "rev-parse", "agent/task-1")); head != reviewerSHA {
			t.Errorf("branch modified on conflict: %s vs %s", head, reviewerSHA)
		}
	})
}

func TestPublishAutoFixBypassStillEnforcesInspect(t *testing.T) {
	w, store, blobs, host := newRepoWorker(t)
	approved(t, store, blobs, host.remote, map[string]string{"main.go": "package main\n\n// first\n"})
	if _, err := w.handle(context.Background(), repoInput{Action: actionPublish, TaskID: "task_1"}); err != nil {
		t.Fatal(err)
	}
	firstSHA := store.records["task_1"].HeadSHA
	host.found = &pullRequest{Number: 7, URL: "https://example.test/pr/7"}

	patch := makePatchFromBranch(t, host.remote, "agent/task-1", map[string]string{".github/workflows/ci.yml": "on: push\n"})
	blobs["artifacts/task_1/patch.diff"] = patch
	store.add(taskRecord{
		PK: "task#task_1", Status: statusRunning, Repo: "o-ga09/sample", Branch: "main", UserPrompt: "fix",
		BaseSHA: store.records["task_1"].BaseSHA, HeadSHA: firstSHA, PatchSHA256: digest(patch),
		Permission: permissionBypass, AutofixStartedAt: testNow.Unix(),
	})

	out, err := w.handle(context.Background(), repoInput{Action: actionPublish, TaskID: "task_1", Autofix: true})
	if err != nil {
		t.Fatal(err)
	}
	if out.Outcome != "rejected" {
		t.Fatalf("out %+v, want rejected", out)
	}
	if last := store.audit[len(store.audit)-1]; last.Actor != permissionBypass || last.Result != "blocked" {
		t.Errorf("audit %+v", last)
	}
	if head := strings.TrimSpace(gitIn(t, host.remote, "rev-parse", "agent/task-1")); head != firstSHA {
		t.Errorf("forbidden patch was pushed: %s", head)
	}
}

func TestPublishRefuses(t *testing.T) {
	for name, files := range map[string]map[string]string{
		"a workflow": {".github/workflows/ci.yml": "on: push\n"},
		"a secret":   {".env": "A=1\n"},
		"a binary":   {"blob.bin": "\x00\x01"},
	} {
		w, store, blobs, host := newRepoWorker(t)
		approved(t, store, blobs, host.remote, files)
		out, err := w.handle(context.Background(), repoInput{Action: actionPublish, TaskID: "task_1"})
		if err != nil {
			t.Fatal(err)
		}
		if out.Outcome != "rejected" || out.Reason == "" || len(host.opened) != 0 {
			t.Errorf("%s: out %+v", name, out)
		}
		if len(store.audit) != 1 || store.audit[0].Result != "blocked" {
			t.Errorf("%s: audit %+v", name, store.audit)
		}
		if out := gitIn(t, host.remote, "branch", "--list", "agent/*"); out != "" {
			t.Errorf("%s: pushed %s", name, out)
		}
	}
}

func TestPublishRefusesAPatchThatWasNotApproved(t *testing.T) {
	w, store, blobs, host := newRepoWorker(t)
	approved(t, store, blobs, host.remote, map[string]string{"main.go": "package main\n// a\n"})
	blobs["artifacts/task_1/patch.diff"] = append(blobs["artifacts/task_1/patch.diff"], '\n')
	out, err := w.handle(context.Background(), repoInput{Action: actionPublish, TaskID: "task_1"})
	if err != nil {
		t.Fatal(err)
	}
	if out.Outcome != "rejected" || len(host.opened) != 0 {
		t.Errorf("out %+v", out)
	}
}

func TestPublishReturnsTransientErrorForStateMachineRetry(t *testing.T) {
	w, store, blobs, host := newRepoWorker(t)
	approved(t, store, blobs, host.remote, map[string]string{"main.go": "package main\n// a\n"})
	host.err = errors.New("unavailable")
	if _, err := w.handle(context.Background(), repoInput{Action: actionPublish, TaskID: "task_1"}); !errors.Is(err, host.err) {
		t.Fatalf("err %v, want %v", err, host.err)
	}
	if len(store.audit) != 1 || store.audit[0].Result != "failed" {
		t.Errorf("audit %+v", store.audit)
	}
}

func TestRevisionPatchIsApplied(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a"), []byte("1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	patch := "diff --git a/a b/a\n--- a/a\n+++ b/a\n@@ -1 +1 @@\n-1\n+2\n"
	if err := applyPatch(context.Background(), dir, []byte(patch)); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "a")); string(got) != "2\n" {
		t.Errorf("content %q", got)
	}
}

func TestGitHubAppAsksForATokenOfOneRepository(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	var asked string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ey") {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.Method == http.MethodGet {
			io.WriteString(w, `{"id":5}`)
			return
		}
		body, _ := io.ReadAll(r.Body)
		asked = r.URL.Path + " " + string(body)
		io.WriteString(w, `{"token":"t"}`)
	}))
	defer server.Close()
	app := &githubApp{
		appID: "1", apiURL: server.URL, now: time.Now,
		privateKey: func(context.Context) (string, error) {
			return string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})), nil
		},
	}
	token, err := app.Token(context.Background(), "o-ga09/sample", tokenReadContents)
	if err != nil || token != "t" {
		t.Fatal(token, err)
	}
	if want := `/app/installations/5/access_tokens {"permissions":{"contents":"read"},"repositories":["sample"]}`; asked != want {
		t.Errorf("asked %s", asked)
	}
	app.appID = ""
	if _, err := app.Token(context.Background(), "o-ga09/sample", tokenReadContents); !errors.Is(err, errNoApp) {
		t.Errorf("err %v", err)
	}
}

func TestMatchPath(t *testing.T) {
	for _, tc := range []struct {
		pattern, name string
		want          bool
	}{
		{".github/**", ".github/a/b", true},
		{"**/*_test.go", "a_test.go", true},
		{"**/*_test.go", "a/b/c_test.go", true},
		{"handlers/**", "other/handlers/a", false},
		{"*.go", "a/b.go", false},
	} {
		if got := matchPath(tc.pattern, tc.name); got != tc.want {
			t.Errorf("%s %s: %v", tc.pattern, tc.name, got)
		}
	}
}
