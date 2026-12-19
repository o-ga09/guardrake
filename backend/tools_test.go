package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gollem-dev/gollem"
)

func toolsOf(t *testing.T, dir string) func(string, map[string]any) (map[string]any, error) {
	t.Helper()
	w, err := newWorkspaceTools(dir, nil, nil)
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
	return func(name string, args map[string]any) (map[string]any, error) {
		return byName[name].Run(context.Background(), args)
	}
}

func TestReadTools(t *testing.T) {
	ws := t.TempDir()
	writeFile(t, ws, "a/b.go", "one two two\n")
	call := toolsOf(t, ws)

	if res, err := call("list_files", nil); err != nil || res["files"].(string) != "a/b.go" {
		t.Errorf("list = %v, %v", res, err)
	}
	if res, err := call("read_file", map[string]any{"path": "/workspace/a/b.go"}); err != nil || res["content"] != "one two two\n" {
		t.Errorf("read = %v, %v", res, err)
	}
}

// The guests write the workspace, so a path or a link of it must not lead the
// host outside.
func TestReadToolsStayInTheWorkspace(t *testing.T) {
	outside, ws := t.TempDir(), t.TempDir()
	writeFile(t, outside, "secret", "TOPSECRET")
	if err := os.Symlink(filepath.Join(outside, "secret"), filepath.Join(ws, "link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(ws, "dir")); err != nil {
		t.Fatal(err)
	}
	call := toolsOf(t, ws)

	for _, path := range []string{"link", "dir/secret", "../" + filepath.Base(outside) + "/secret", filepath.Join(outside, "secret")} {
		if res, err := call("read_file", map[string]any{"path": path}); err == nil {
			t.Errorf("read %s: %v", path, res)
		}
	}
	if res, err := call("list_files", nil); err != nil || strings.Contains(res["files"].(string), "secret") {
		t.Errorf("list = %v, %v", res, err)
	}
}

func TestClaudeCodeToolAppendsBlockedEgressNotice(t *testing.T) {
	ws := t.TempDir()
	calls := 0
	w, err := newWorkspaceTools(ws, nil, func(_ context.Context, _ string) (string, error) {
		calls++
		return "done", nil
	})
	if err != nil {
		t.Fatal(err)
	}
	defer w.close()

	blocked := [][]string{
		{"docs.example.org", "pkg.go.dev"},
		nil,
	}
	idx := 0
	w.blockedHosts = func() []string {
		if idx >= len(blocked) {
			return nil
		}
		out := blocked[idx]
		idx++
		return out
	}

	var claudeTool gollem.Tool
	for _, tl := range w.tools() {
		if tl.Spec().Name == "claude_code" {
			claudeTool = tl
			break
		}
	}
	if claudeTool == nil {
		t.Fatal("claude_code tool not found")
	}

	res1, err := claudeTool.Run(context.Background(), map[string]any{"instruction": "fetch docs"})
	if err != nil {
		t.Fatal(err)
	}
	ans1 := res1["answer"].(string)
	if !strings.Contains(ans1, "接続を遮断した宛先: docs.example.org, pkg.go.dev。許可は利用者が管理画面で決める") {
		t.Errorf("first answer missing blocked notice: %q", ans1)
	}

	res2, err := claudeTool.Run(context.Background(), map[string]any{"instruction": "edit file"})
	if err != nil {
		t.Fatal(err)
	}
	ans2 := res2["answer"].(string)
	if ans2 != "done" {
		t.Errorf("second answer should not append notice when nothing blocked: %q", ans2)
	}
}
