package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

// git runs the host's git in dir with none of the user's or the system's
// settings, and no repository above dir.
type git struct {
	dir string
	// env is added to the environment, such as the credential of a remote.
	env []string
}

func (g git) run(ctx context.Context, stdin []byte, args ...string) ([]byte, error) {
	full := append([]string{
		"-c", "core.autocrlf=false",
		"-c", "core.hooksPath=" + os.DevNull,
		"-c", "core.fsmonitor=false",
		"-c", "core.quotePath=false",
	}, args...)
	cmd := exec.CommandContext(ctx, "git", full...)
	cmd.Dir = g.dir
	cmd.Env = append([]string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + os.TempDir(),
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL=" + os.DevNull,
		"GIT_ATTR_NOSYSTEM=1",
		"GIT_TERMINAL_PROMPT=0",
		"GIT_CEILING_DIRECTORIES=" + filepath.Dir(g.dir),
	}, g.env...)
	cmd.Stdin = bytes.NewReader(stdin)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("git %s: %w: %s", args[0], err, stderr.String())
	}
	return stdout.Bytes(), nil
}

// basicAuth sends token to the remote. It is passed in the environment, not in
// the arguments or the URL, which other processes and error messages show.
func basicAuth(token string) []string {
	if token == "" {
		return nil
	}
	return []string{
		"GIT_CONFIG_COUNT=1",
		"GIT_CONFIG_KEY_0=http.extraHeader",
		"GIT_CONFIG_VALUE_0=Authorization: Basic " + base64.StdEncoding.EncodeToString([]byte("x-access-token:"+token)),
	}
}

var branchName = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._/-]{0,199}$`)

// validBranch refuses a name that git would read as an option or a refspec.
func validBranch(name string) bool {
	return branchName.MatchString(name) && !strings.Contains(name, "..") && !strings.HasSuffix(name, "/")
}

// applyPatch applies patch to the files of dir, which is not a repository.
func applyPatch(ctx context.Context, dir string, patch []byte) error {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	if _, err := (git{dir: dir}).run(ctx, patch, "apply", "--whitespace=nowarn"); err != nil {
		return fmt.Errorf("apply the patch: %w", err)
	}
	return nil
}
