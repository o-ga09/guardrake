package main

import (
	"bytes"
	"context"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// baseline records a workspace as it was before the guest could touch it, in a
// git directory of the host that the guest never sees.
type baseline struct {
	gitDir    string
	workspace string
	tree      string
}

// attributes takes precedence over every .gitattributes of the workspace, which
// the guest writes: no file is converted, filtered or hidden as binary.
const attributes = "* -text !eol -filter -ident !diff !working-tree-encoding\n"

// newBaseline records the workspace, which has to be an exported tree (such as
// the output of git archive) and not a clone.
func newBaseline(ctx context.Context, workspace string) (_ *baseline, err error) {
	workspace, err = filepath.Abs(workspace)
	if err != nil {
		return nil, err
	}
	if err := refuseDotGit(workspace); err != nil {
		return nil, err
	}
	gitDir, err := os.MkdirTemp("", "guardrake-git-")
	if err != nil {
		return nil, err
	}
	b := &baseline{gitDir: gitDir, workspace: workspace}
	defer func() {
		if err != nil {
			b.close()
		}
	}()
	if _, err := b.git(ctx, "init", "--quiet"); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Join(gitDir, "info"), 0o700); err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(gitDir, "info", "attributes"), []byte(attributes), 0o600); err != nil {
		return nil, err
	}
	// -f: a file the repository tracks although it matches .gitignore is part
	// of the baseline too.
	if _, err := b.git(ctx, "add", "--all", "--force"); err != nil {
		return nil, err
	}
	tree, err := b.git(ctx, "write-tree")
	if err != nil {
		return nil, err
	}
	b.tree = strings.TrimSpace(string(tree))
	return b, nil
}

// patch returns the changes of the workspace since the baseline, in the form
// git apply takes. The guest must have stopped.
func (b *baseline) patch(ctx context.Context) ([]byte, error) {
	if err := refuseDotGit(b.workspace); err != nil {
		return nil, err
	}
	// An index rebuilt from the tree has no file times, so every file is read
	// again whatever times the guest has set.
	if _, err := b.git(ctx, "read-tree", b.tree); err != nil {
		return nil, err
	}
	if _, err := b.git(ctx, "add", "--all"); err != nil {
		return nil, err
	}
	return b.git(ctx, "diff", "--cached", "--binary", "--full-index", "--no-renames",
		"--no-ext-diff", "--no-textconv", b.tree)
}

func (b *baseline) close() error { return os.RemoveAll(b.gitDir) }

// git runs the host's git with none of the user's or the system's settings.
func (b *baseline) git(ctx context.Context, args ...string) ([]byte, error) {
	full := append([]string{
		"--git-dir=" + b.gitDir,
		"--work-tree=" + b.workspace,
		"-c", "core.autocrlf=false",
		"-c", "core.excludesFile=" + os.DevNull,
		"-c", "core.hooksPath=" + os.DevNull,
		"-c", "core.fsmonitor=false",
	}, args...)
	cmd := exec.CommandContext(ctx, "git", full...)
	cmd.Dir = b.workspace
	cmd.Env = []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + b.gitDir,
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL=" + os.DevNull,
		"GIT_ATTR_NOSYSTEM=1",
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("git %s: %w: %s", args[0], err, stderr.String())
	}
	return stdout.Bytes(), nil
}

// refuseDotGit fails on a .git anywhere in the workspace. At the root it could
// hold credentials the guest must not read; below it, git would record a
// submodule in place of the files.
func refuseDotGit(workspace string) error {
	return filepath.WalkDir(workspace, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if strings.EqualFold(d.Name(), ".git") {
			return fmt.Errorf("workspace contains %s", path)
		}
		return nil
	})
}
