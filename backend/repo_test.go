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
	remote string
	opened []string
	found  *pullRequest
	err    error
}

func (h *fakeHost) Token(context.Context, string, bool) (string, error) { return "", h.err }
func (h *fakeHost) Remote(string) string                                { return h.remote }
func (h *fakeHost) FindPullRequest(context.Context, string, string, string) (*pullRequest, error) {
	return h.found, nil
}
func (h *fakeHost) OpenPullRequest(_ context.Context, _, _, head, base, _, _ string) (*pullRequest, error) {
	h.opened = append(h.opened, head+" -> "+base)
	return &pullRequest{Number: 7, URL: "https://example.test/pr/7"}, nil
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

func newRepoWorker(t *testing.T) (*repoWorker, *fakeStore, *fakeQueue, fakeBlobs, *fakeHost) {
	t.Helper()
	store, queue, blobs := newFakeStore(), &fakeQueue{}, fakeBlobs{}
	host := &fakeHost{remote: newRemote(t)}
	return &repoWorker{store: store, blobs: blobs, tasks: queue, repos: []string{"o-ga09/sample"}, host: host},
		store, queue, blobs, host
}

func TestPrepareArchivesTheBranchAndQueuesTheTask(t *testing.T) {
	w, store, queue, blobs, host := newRepoWorker(t)
	store.add(taskRecord{PK: "task#task_1", Status: statusQueued, Repo: "o-ga09/sample", Branch: "main"})
	if err := w.prepare(context.Background(), Request{TaskID: "task_1"}); err != nil {
		t.Fatal(err)
	}
	want := strings.TrimSpace(gitIn(t, host.remote, "rev-parse", "main"))
	if store.records["task_1"].BaseSHA != want || len(queue.bodies) != 1 {
		t.Fatalf("record %+v, %d messages, reason %q", store.records["task_1"], len(queue.bodies), store.reason["task_1"])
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

func TestPrepareFailsTheTask(t *testing.T) {
	w, store, queue, _, host := newRepoWorker(t)
	host.err = errNoApp
	store.add(taskRecord{PK: "task#task_1", Status: statusQueued, Repo: "o-ga09/sample", Branch: "main"})
	if err := w.prepare(context.Background(), Request{TaskID: "task_1"}); err != nil {
		t.Fatal(err)
	}
	if store.status["task_1"] != statusFailed || len(queue.bodies) != 0 {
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
	w, store, _, blobs, host := newRepoWorker(t)
	approved(t, store, blobs, host.remote, map[string]string{"main.go": "package main\n\n// fixed\n"})
	// Twice: a message may be delivered again after the push.
	for range 2 {
		if err := w.publish(context.Background(), "task_1"); err != nil {
			t.Fatal(err)
		}
		if store.status["task_1"] != statusCompleted {
			t.Fatalf("status %q: %s", store.status["task_1"], store.reason["task_1"])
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

func TestPublishRefuses(t *testing.T) {
	for name, files := range map[string]map[string]string{
		"a workflow": {".github/workflows/ci.yml": "on: push\n"},
		"a secret":   {".env": "A=1\n"},
		"a binary":   {"blob.bin": "\x00\x01"},
	} {
		w, store, _, blobs, host := newRepoWorker(t)
		approved(t, store, blobs, host.remote, files)
		if err := w.publish(context.Background(), "task_1"); err != nil {
			t.Fatal(err)
		}
		if store.status["task_1"] != statusFailed || len(host.opened) != 0 {
			t.Errorf("%s: status %q: %s", name, store.status["task_1"], store.reason["task_1"])
		}
		if out := gitIn(t, host.remote, "branch", "--list", "agent/*"); out != "" {
			t.Errorf("%s: pushed %s", name, out)
		}
	}
}

func TestPublishRefusesAPatchThatWasNotApproved(t *testing.T) {
	w, store, _, blobs, host := newRepoWorker(t)
	approved(t, store, blobs, host.remote, map[string]string{"main.go": "package main\n// a\n"})
	blobs["artifacts/task_1/patch.diff"] = append(blobs["artifacts/task_1/patch.diff"], '\n')
	if err := w.publish(context.Background(), "task_1"); err != nil {
		t.Fatal(err)
	}
	if store.status["task_1"] != statusFailed || len(host.opened) != 0 {
		t.Errorf("status %q", store.status["task_1"])
	}
}

func TestPublishCanBeApprovedAgainAfterAFailure(t *testing.T) {
	w, store, _, blobs, host := newRepoWorker(t)
	approved(t, store, blobs, host.remote, map[string]string{"main.go": "package main\n// a\n"})
	host.err = errors.New("unavailable")
	if err := w.publish(context.Background(), "task_1"); err != nil {
		t.Fatal(err)
	}
	if store.status["task_1"] != statusAwaitingApproval || store.records["task_1"].ApprovedBy != "" {
		t.Errorf("status %q", store.status["task_1"])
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
	token, err := app.Token(context.Background(), "o-ga09/sample", false)
	if err != nil || token != "t" {
		t.Fatal(token, err)
	}
	if want := `/app/installations/5/access_tokens {"permissions":{"contents":"read"},"repositories":["sample"]}`; asked != want {
		t.Errorf("asked %s", asked)
	}
	app.appID = ""
	if _, err := app.Token(context.Background(), "o-ga09/sample", false); !errors.Is(err, errNoApp) {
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
