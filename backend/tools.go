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
	// maxCommandRuns bounds the commands the model runs in the sandbox.
	maxCommandRuns = 10
	// maxCodeRuns bounds what one task spends of Claude.
	maxCodeRuns = 6

	maxFileSize = 256 << 10
	maxFiles    = 2000
	// commandOutputLimit is how much of each stream of a command the model is sent.
	commandOutputLimit = 16 << 10
	// guestSettle is how long after a change the tests wait: the test
	// guest reuses the names and attributes of a mount for up to a second.
	guestSettle = 1100 * time.Millisecond
)

// commandFunc runs a shell command in the sandbox, on the workspace.
type commandFunc func(ctx context.Context, command string) (CommandResult, error)

// codeFunc has Claude Code carry out an instruction on the workspace.
type codeFunc func(ctx context.Context, instruction string) (string, error)

// workspaceTools are what the orchestrating model may do. It reads files on the
// host; changes are made and tests are run in sandboxes.
type workspaceTools struct {
	// root keeps every read in the workspace: the guest writes it, and can
	// leave links that point anywhere.
	root         *os.Root
	run          commandFunc
	code         codeFunc
	blockedHosts func() []string
	// coded counts the calls of code.
	coded int

	runs    int
	changed time.Time // the last change
	// fatal is why the tests or Claude Code could not be run at all, which ends the task.
	fatal error
}

func newWorkspaceTools(workspace string, run commandFunc, code codeFunc) (*workspaceTools, error) {
	root, err := os.OpenRoot(workspace)
	if err != nil {
		return nil, err
	}
	return &workspaceTools{root: root, run: run, code: code}, nil
}

func (w *workspaceTools) close() error { return w.root.Close() }

func (w *workspaceTools) runCommand(ctx context.Context, command string) (CommandResult, error) {
	if w.run == nil {
		return CommandResult{}, errors.New("no command can be run in this task")
	}
	if w.runs >= maxCommandRuns {
		return CommandResult{}, errors.New("too many commands were run; stop and report")
	}
	select {
	case <-ctx.Done():
		w.fatal = fmt.Errorf("run the command: %w", ctx.Err())
		return CommandResult{}, w.fatal
	case <-time.After(time.Until(w.changed.Add(guestSettle))):
	}
	w.runs++
	res, err := w.run(ctx, command)
	if err != nil {
		w.fatal = fmt.Errorf("run the command: %w", err)
		return CommandResult{}, w.fatal
	}
	return res, nil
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
		define("claude_code", "Hand a task to Claude Code, a general-purpose agent in the sandbox. It reads and edits files and runs commands, for investigating, coding, writing documents and other artifacts, and more. A later call continues its conversation.",
			map[string]*gollem.Parameter{"instruction": param("What to do, with all it needs to know")},
			func(ctx context.Context, args map[string]any) (map[string]any, error) {
				answer, err := w.runCode(ctx, str(args, "instruction"))
				return map[string]any{"answer": answer}, err
			}),
		define("run_command", "Run a shell command in the sandbox on the workspace, for example the tests of the repository. The sandbox reaches no network except the Go module registries.",
			map[string]*gollem.Parameter{"command": param("The shell command, run with sh -c in the workspace")},
			func(ctx context.Context, args map[string]any) (map[string]any, error) {
				res, err := w.runCommand(ctx, str(args, "command"))
				if err != nil {
					return nil, err
				}
				return map[string]any{
					"exit_code": res.ExitCode,
					"stdout":    tail(res.Stdout, commandOutputLimit),
					"stderr":    tail(res.Stderr, commandOutputLimit),
				}, nil
			}),
	}
}

// clean takes a path as the model gives it, which may be the guest's.
func clean(name string) string {
	return path.Clean(strings.TrimPrefix(name, guestWorkspace+"/"))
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

func (w *workspaceTools) runCode(ctx context.Context, instruction string) (string, error) {
	if w.coded >= maxCodeRuns {
		return "", errors.New("Claude Code has been called too many times; report what was done")
	}
	w.coded++
	answer, err := w.code(ctx, instruction)
	// Whether it succeeded or not, the files may have changed.
	w.changed = time.Now()
	if w.blockedHosts != nil {
		if hosts := w.blockedHosts(); len(hosts) > 0 {
			note := "接続を遮断した宛先: " + strings.Join(hosts, ", ") + "。許可は利用者が管理画面で決める"
			if answer != "" {
				answer += "\n\n" + note
			} else {
				answer = note
			}
			if err != nil {
				err = fmt.Errorf("%w (%s)", err, note)
			}
		}
	}
	if err != nil {
		w.fatal = err
	}
	return answer, err
}

// tail is the end of s, where a failure is reported.
func tail(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	return "[truncated]\n" + strings.ToValidUTF8(s[len(s)-limit:], "")
}
