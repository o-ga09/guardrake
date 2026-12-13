package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gollem-dev/gollem"
)

func toolsOf(t *testing.T, dir string, test testFunc) (*workspaceTools, func(string, map[string]any) (map[string]any, error)) {
	t.Helper()
	w, err := newWorkspaceTools(dir, test)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { w.close() })
	byName := map[string]gollem.Tool{}
	for _, tool := range w.tools() {
		spec := tool.Spec()
		if err := spec.Validate(); err != nil {
			t.Fatal(err)
		}
		byName[spec.Name] = tool
	}
	return w, func(name string, args map[string]any) (map[string]any, error) {
		return byName[name].Run(context.Background(), args)
	}
}

func TestFileTools(t *testing.T) {
	ws := t.TempDir()
	writeFile(t, ws, "a/b.go", "one two two\n")
	_, call := toolsOf(t, ws, nil)

	if res, err := call("list_files", nil); err != nil || res["files"].(string) != "a/b.go" {
		t.Errorf("list = %v, %v", res, err)
	}
	if res, err := call("read_file", map[string]any{"path": "/workspace/a/b.go"}); err != nil || res["content"] != "one two two\n" {
		t.Errorf("read = %v, %v", res, err)
	}
	if _, err := call("edit_file", map[string]any{"path": "a/b.go", "old": "two", "new": "2"}); err == nil {
		t.Error("edited a text that occurs twice")
	}
	if _, err := call("edit_file", map[string]any{"path": "a/b.go", "old": "three", "new": "3"}); err == nil {
		t.Error("edited a text that does not occur")
	}
	if _, err := call("edit_file", map[string]any{"path": "a/b.go", "old": "one", "new": "1"}); err != nil {
		t.Fatal(err)
	}
	if _, err := call("write_file", map[string]any{"path": "c/d/e.txt", "content": "new\n"}); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"a/b.go": "1 two two\n", "c/d/e.txt": "new\n"} {
		if got, err := os.ReadFile(filepath.Join(ws, name)); err != nil || string(got) != want {
			t.Errorf("%s = %q, %v", name, got, err)
		}
	}
	if _, err := call("delete_file", map[string]any{"path": "c/d/e.txt"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(ws, "c/d/e.txt")); !os.IsNotExist(err) {
		t.Errorf("deleted file: %v", err)
	}
}

// The guest writes the workspace, so a path or a link of it must not lead the
// host outside.
func TestFileToolsStayInTheWorkspace(t *testing.T) {
	outside, ws := t.TempDir(), t.TempDir()
	writeFile(t, outside, "secret", "TOPSECRET")
	if err := os.Symlink(filepath.Join(outside, "secret"), filepath.Join(ws, "link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(ws, "dir")); err != nil {
		t.Fatal(err)
	}
	_, call := toolsOf(t, ws, nil)

	for _, path := range []string{"link", "dir/secret", "../" + filepath.Base(outside) + "/secret", filepath.Join(outside, "secret")} {
		if res, err := call("read_file", map[string]any{"path": path}); err == nil {
			t.Errorf("read %s: %v", path, res)
		}
		if _, err := call("write_file", map[string]any{"path": path, "content": "x"}); err == nil {
			t.Errorf("wrote %s", path)
		}
	}
	if _, err := call("write_file", map[string]any{"path": "dir/new", "content": "x"}); err == nil {
		t.Error("created a file outside")
	}
	for _, path := range []string{".git/config", "a/.GIT/x"} {
		if _, err := call("write_file", map[string]any{"path": path, "content": "x"}); err == nil {
			t.Errorf("wrote %s", path)
		}
	}
	if res, err := call("list_files", nil); err != nil || strings.Contains(res["files"].(string), "secret") {
		t.Errorf("list = %v, %v", res, err)
	}
	if got, _ := os.ReadFile(filepath.Join(outside, "secret")); string(got) != "TOPSECRET" {
		t.Errorf("outside file = %q", got)
	}
}
