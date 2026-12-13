package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/goccy/go-linux/oci"
)

func TestTailBufferKeepsTheEnd(t *testing.T) {
	b := &tailBuffer{limit: 4}
	b.Write([]byte("ab"))
	if got := b.String(); got != "ab" {
		t.Errorf("short output = %q", got)
	}
	for range 10 {
		b.Write([]byte("xyz"))
	}
	if got := b.String(); got != "[truncated]\nzxyz" {
		t.Errorf("long output = %q", got)
	}
}

// TestSandbox boots a real machine. It pulls an image and needs 4 GiB, so it
// runs only when asked for.
func TestSandbox(t *testing.T) {
	if os.Getenv("GUARDRAKE_SANDBOX_TEST") == "" {
		t.Skip("set GUARDRAKE_SANDBOX_TEST=1 to boot a machine")
	}
	ctx := context.Background()
	image, err := oci.Pull(ctx, "golang:1.27-alpine", oci.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { image.Close() })

	ws, modCache := t.TempDir(), t.TempDir()
	writeFile(t, ws, "a.txt", "before\n")
	t.Setenv("GUARDRAKE_HOST_SECRET", "TOPSECRET")
	s, err := StartSandbox(ctx, SandboxConfig{Image: image, Workspace: ws, ModCache: modCache})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })

	sh := func(t *testing.T, script string) CommandResult {
		t.Helper()
		res, err := s.Run(ctx, "sh", "-c", script)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}

	t.Run("output and exit code", func(t *testing.T) {
		res := sh(t, "echo out; echo err >&2; exit 3")
		if res.Stdout != "out\n" || res.Stderr != "err\n" || res.ExitCode != 3 {
			t.Errorf("result = %+v", res)
		}
	})
	t.Run("unprivileged, without the host's environment", func(t *testing.T) {
		res := sh(t, "id -u; env")
		if !strings.HasPrefix(res.Stdout, "1000\n") || strings.Contains(res.Stdout, "TOPSECRET") {
			t.Errorf("result = %+v", res)
		}
	})
	t.Run("no external network", func(t *testing.T) {
		for _, host := range []string{"169.254.169.254", "1.1.1.1", "proxy.golang.org"} {
			if res := sh(t, "wget -T 3 -qO- http://"+host+"/"); res.ExitCode == 0 {
				t.Errorf("reached %s", host)
			}
		}
	})
	t.Run("only the workspace and /tmp are writable", func(t *testing.T) {
		for _, path := range []string{"/x", "/etc/x", "/usr/local/go/x", guestModCache + "/x"} {
			if res := sh(t, "touch "+path); res.ExitCode == 0 {
				t.Errorf("wrote %s", path)
			}
		}
		if res := sh(t, "touch /tmp/x"); res.ExitCode != 0 {
			t.Errorf("/tmp: %+v", res)
		}
	})
	// The agent edits the files on the host while the machine runs, and runs
	// the tests right after.
	t.Run("sees the host's edits", func(t *testing.T) {
		writeFile(t, ws, "b.txt", "one\n")
		var script string
		w, err := newWorkspaceTools(ws, func(ctx context.Context) (CommandResult, error) {
			return s.Run(ctx, "sh", "-c", script)
		}, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer w.close()
		check := func(command, want string) {
			t.Helper()
			script = command
			if err := w.runTests(ctx); err != nil {
				t.Fatal(err)
			}
			if w.last.Stdout != want {
				t.Errorf("%s = %+v, want %q", command, w.last, want)
			}
		}
		check("cat b.txt; ls new 2>/dev/null; true", "one\n")
		// The same size as before.
		if err := os.WriteFile(filepath.Join(ws, "b.txt"), []byte("two\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(filepath.Join(ws, "new"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(ws, "new/c.txt"), []byte("new\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		w.changed = time.Now()
		check("cat b.txt new/c.txt", "two\nnew\n")
		for _, name := range []string{"b.txt", "new/c.txt"} {
			if err := os.Remove(filepath.Join(ws, name)); err != nil {
				t.Fatal(err)
			}
		}
		w.changed = time.Now()
		check("cat b.txt new/c.txt 2>/dev/null; true", "")
	})
	t.Run("deadline", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(ctx, time.Second)
		defer cancel()
		res, err := s.Run(ctx, "sh", "-c", "echo started; sleep 60")
		if !errors.Is(err, context.DeadlineExceeded) || res.Stdout != "started\n" {
			t.Errorf("result = %+v, %v", res, err)
		}
	})
	t.Run("diff", func(t *testing.T) {
		sh(t, "echo after > a.txt")
		patch, err := s.Diff(ctx)
		if err != nil || !strings.Contains(string(patch), "+after") {
			t.Errorf("patch = %q, %v", patch, err)
		}
		if _, err := s.Run(ctx, "true"); err == nil {
			t.Error("ran a command after Diff")
		}
	})
}
