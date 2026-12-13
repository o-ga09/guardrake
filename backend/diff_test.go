package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func writeFile(t *testing.T, dir, name, content string) {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func snapshot(t *testing.T, ws string) *baseline {
	t.Helper()
	b, err := newBaseline(context.Background(), ws)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { b.close() })
	return b
}

func patchOf(t *testing.T, b *baseline) string {
	t.Helper()
	p, err := b.patch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return string(p)
}

func TestPatchAppliesToTheOriginalTree(t *testing.T) {
	files := map[string]string{"keep.go": "package a\n", "edit.go": "package a\n", "del.go": "package a\n"}
	ws, orig := t.TempDir(), t.TempDir()
	for name, content := range files {
		writeFile(t, ws, name, content)
		writeFile(t, orig, name, content)
	}
	b := snapshot(t, ws)

	writeFile(t, ws, "edit.go", "package b\n")
	writeFile(t, ws, "sub/new.go", "package sub\n")
	if err := os.Remove(filepath.Join(ws, "del.go")); err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command("git", "apply")
	cmd.Dir, cmd.Stdin = orig, strings.NewReader(patchOf(t, b))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git apply: %v: %s", err, out)
	}
	for name, want := range map[string]string{"edit.go": "package b\n", "sub/new.go": "package sub\n", "keep.go": "package a\n"} {
		if got, err := os.ReadFile(filepath.Join(orig, name)); err != nil || string(got) != want {
			t.Errorf("%s = %q, %v; want %q", name, got, err, want)
		}
	}
	if _, err := os.Stat(filepath.Join(orig, "del.go")); !os.IsNotExist(err) {
		t.Errorf("del.go remains: %v", err)
	}
}

func TestPatchIsEmptyWithoutChanges(t *testing.T) {
	ws := t.TempDir()
	writeFile(t, ws, "a.go", "package a\n")
	if got := patchOf(t, snapshot(t, ws)); got != "" {
		t.Errorf("patch = %q", got)
	}
}

func TestPatchFollowsIgnoreRulesForNewFilesOnly(t *testing.T) {
	ws := t.TempDir()
	writeFile(t, ws, ".gitignore", "*.log\n")
	writeFile(t, ws, "tracked.log", "old\n")
	b := snapshot(t, ws)

	writeFile(t, ws, "tracked.log", "new\n")
	writeFile(t, ws, "build.log", "noise\n")

	got := patchOf(t, b)
	if !strings.Contains(got, "tracked.log") || strings.Contains(got, "build.log") {
		t.Errorf("patch = %s", got)
	}
}

func TestPatchKeepsTextReadableDespiteGitattributes(t *testing.T) {
	ws := t.TempDir()
	writeFile(t, ws, "a.go", "package a\n")
	b := snapshot(t, ws)

	writeFile(t, ws, ".gitattributes", "*.go binary\n")
	writeFile(t, ws, "a.go", "package hidden\n")

	if got := patchOf(t, b); !strings.Contains(got, "+package hidden") {
		t.Errorf("patch = %s", got)
	}
}

func TestPatchDoesNotReadThroughSymlinks(t *testing.T) {
	outside := t.TempDir()
	writeFile(t, outside, "secret", "TOPSECRET\n")
	ws := t.TempDir()
	b := snapshot(t, ws)

	if err := os.Symlink(filepath.Join(outside, "secret"), filepath.Join(ws, "link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(ws, "dirlink")); err != nil {
		t.Fatal(err)
	}

	if got := patchOf(t, b); strings.Contains(got, "TOPSECRET") {
		t.Errorf("patch leaks a file outside the workspace: %s", got)
	}
}

func TestDotGitIsRefused(t *testing.T) {
	for _, name := range []string{".git/config", "sub/.git/config", "sub/.GIT/config"} {
		ws := t.TempDir()
		writeFile(t, ws, name, "")
		if _, err := newBaseline(context.Background(), ws); err == nil {
			t.Errorf("newBaseline accepted %s", name)
		}

		ws = t.TempDir()
		b := snapshot(t, ws)
		writeFile(t, ws, name, "")
		if _, err := b.patch(context.Background()); err == nil {
			t.Errorf("patch accepted %s", name)
		}
	}
}

func TestFetchDomains(t *testing.T) {
	for domain, ok := range map[string]bool{
		"pkg.go.dev": true, "example.com": true,
		"*": false, "*.example.com": false, "169.254.169.254": false, "localhost": false,
		"https://example.com": false, "example.com:443": false,
	} {
		s := defaultSecuritySettings()
		s.FetchDomains = []string{domain}
		if err := s.validate(); (err == nil) != ok {
			t.Errorf("%s: %v", domain, err)
		}
	}
}
