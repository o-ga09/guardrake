package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"strings"
	"syscall"
	"time"

	"github.com/gollem-dev/gollem"
)

const (
	// maxTestRuns is the first run of the tests and 3 retries.
	maxTestRuns = 4

	maxFileSize = 256 << 10
	maxFiles    = 2000
	// testOutputLimit is how much of each stream of a test the model is sent.
	testOutputLimit = 16 << 10
	// guestSettle is how long after a write of the host the tests wait: the
	// guest reuses the names and attributes of a mount for up to a second.
	guestSettle = 1100 * time.Millisecond
)

// testFunc runs the tests of the task on the workspace.
type testFunc func(ctx context.Context) (CommandResult, error)

// workspaceTools are what the model may do. The files are read and written on
// the host; only the tests run in the sandbox.
type workspaceTools struct {
	// root keeps every access in the workspace: the guest writes it, and can
	// leave links that point anywhere.
	root *os.Root
	test testFunc

	tested   bool // the workspace has not changed since the last run
	last     CommandResult
	runs     int
	failures int
	changed  time.Time // the last write of the host
	// fatal is why the tests could not be run at all, which ends the task.
	fatal error
}

func newWorkspaceTools(workspace string, test testFunc) (*workspaceTools, error) {
	root, err := os.OpenRoot(workspace)
	if err != nil {
		return nil, err
	}
	return &workspaceTools{root: root, test: test}, nil
}

func (w *workspaceTools) close() error { return w.root.Close() }

func (w *workspaceTools) passed() bool    { return w.tested && w.last.ExitCode == 0 }
func (w *workspaceTools) exhausted() bool { return w.failures >= maxTestRuns }

func (w *workspaceTools) runTests(ctx context.Context) error {
	select {
	case <-ctx.Done():
		w.fatal = fmt.Errorf("run the tests: %w", ctx.Err())
		return w.fatal
	case <-time.After(time.Until(w.changed.Add(guestSettle))):
	}
	res, err := w.test(ctx)
	if err != nil {
		w.fatal = fmt.Errorf("run the tests: %w", err)
		return w.fatal
	}
	w.tested, w.last = true, res
	w.runs++
	if res.ExitCode != 0 {
		w.failures++
	}
	return nil
}

type tool struct {
	spec gollem.ToolSpec
	run  func(ctx context.Context, args map[string]any) (map[string]any, error)
}

func (t tool) Spec() gollem.ToolSpec { return t.spec }

func (t tool) Run(ctx context.Context, args map[string]any) (map[string]any, error) {
	return t.run(ctx, args)
}

func (w *workspaceTools) tools() []gollem.Tool {
	param := func(description string) *gollem.Parameter {
		return &gollem.Parameter{Type: gollem.TypeString, Description: description, Required: true}
	}
	filePath := param("Path of the file, relative to the workspace")

	define := func(name, description string, params map[string]*gollem.Parameter, run func(context.Context, map[string]any) (map[string]any, error)) gollem.Tool {
		return tool{
			spec: gollem.ToolSpec{Name: name, Description: description, Parameters: params},
			run: func(ctx context.Context, args map[string]any) (map[string]any, error) {
				if w.fatal != nil {
					return nil, w.fatal
				}
				if w.exhausted() {
					return nil, errors.New("the tests have failed too many times; stop calling tools and report what is wrong")
				}
				return run(ctx, args)
			},
		}
	}
	str := func(args map[string]any, name string) string {
		s, _ := args[name].(string)
		return s
	}

	return []gollem.Tool{
		define("list_files", "List every file of the workspace.", nil,
			func(context.Context, map[string]any) (map[string]any, error) { return w.listFiles() }),
		define("read_file", "Read a text file.", map[string]*gollem.Parameter{"path": filePath},
			func(_ context.Context, args map[string]any) (map[string]any, error) {
				content, err := w.read(str(args, "path"))
				return map[string]any{"content": content}, err
			}),
		define("write_file", "Create a file, or replace all of its content.", map[string]*gollem.Parameter{
			"path":    filePath,
			"content": param("The whole new content"),
		}, func(_ context.Context, args map[string]any) (map[string]any, error) {
			return map[string]any{"ok": true}, w.write(str(args, "path"), str(args, "content"))
		}),
		define("edit_file", "Replace one occurrence of a text in a file.", map[string]*gollem.Parameter{
			"path": filePath,
			"old":  param("Text to replace; it must occur exactly once"),
			"new":  param("Text to put in its place"),
		}, func(_ context.Context, args map[string]any) (map[string]any, error) {
			return map[string]any{"ok": true}, w.edit(str(args, "path"), str(args, "old"), str(args, "new"))
		}),
		define("delete_file", "Delete a file.", map[string]*gollem.Parameter{"path": filePath},
			func(_ context.Context, args map[string]any) (map[string]any, error) {
				return map[string]any{"ok": true}, w.remove(str(args, "path"))
			}),
		define("run_tests", "Run the tests of the workspace in the sandbox, which has no network.", nil,
			func(ctx context.Context, _ map[string]any) (map[string]any, error) {
				if err := w.runTests(ctx); err != nil {
					return nil, err
				}
				return map[string]any{
					"exit_code": w.last.ExitCode,
					"stdout":    tail(w.last.Stdout, testOutputLimit),
					"stderr":    tail(w.last.Stderr, testOutputLimit),
				}, nil
			}),
	}
}

// clean takes a path as the model gives it, which may be the guest's.
func clean(name string) string {
	return path.Clean(strings.TrimPrefix(name, guestWorkspace+"/"))
}

// writable returns the cleaned path of a file that may be changed: a regular
// file or none, outside of .git.
func (w *workspaceTools) writable(name string) (string, error) {
	name = clean(name)
	for _, part := range strings.Split(name, "/") {
		if strings.EqualFold(part, ".git") {
			return "", fmt.Errorf("%s: .git may not be written", name)
		}
	}
	info, err := w.root.Lstat(name)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return name, nil
	case err != nil:
		return "", err
	case !info.Mode().IsRegular():
		return "", fmt.Errorf("%s is not a regular file", name)
	}
	return name, nil
}

func (w *workspaceTools) listFiles() (map[string]any, error) {
	var files []string
	truncated := false
	err := fs.WalkDir(w.root.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if len(files) == maxFiles {
			truncated = true
			return fs.SkipAll
		}
		files = append(files, p)
		return nil
	})
	return map[string]any{"files": strings.Join(files, "\n"), "truncated": truncated}, err
}

func (w *workspaceTools) read(name string) (string, error) {
	// O_NONBLOCK: opening a named pipe of the guest must not hang the host.
	f, err := w.root.OpenFile(clean(name), os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return "", err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("%s is not a regular file", name)
	}
	content, err := io.ReadAll(io.LimitReader(f, maxFileSize+1))
	if err != nil {
		return "", err
	}
	if len(content) > maxFileSize {
		return "", fmt.Errorf("%s is larger than %d bytes", name, maxFileSize)
	}
	return string(content), nil
}

func (w *workspaceTools) write(name, content string) error {
	name, err := w.writable(name)
	if err != nil {
		return err
	}
	if err := w.root.MkdirAll(path.Dir(name), 0o755); err != nil {
		return err
	}
	defer w.touched()
	return w.root.WriteFile(name, []byte(content), 0o644)
}

func (w *workspaceTools) edit(name, old, new string) error {
	content, err := w.read(name)
	if err != nil {
		return err
	}
	if n := strings.Count(content, old); n != 1 {
		return fmt.Errorf("the old text occurs %d times in %s, not once", n, name)
	}
	return w.write(name, strings.Replace(content, old, new, 1))
}

func (w *workspaceTools) remove(name string) error {
	name, err := w.writable(name)
	if err != nil {
		return err
	}
	defer w.touched()
	return w.root.Remove(name)
}

// touched records that the workspace has just changed.
func (w *workspaceTools) touched() { w.tested, w.changed = false, time.Now() }

// tail is the end of s, where a failure is reported.
func tail(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	return "[truncated]\n" + strings.ToValidUTF8(s[len(s)-limit:], "")
}
