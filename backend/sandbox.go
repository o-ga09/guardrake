package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"time"

	linux "github.com/goccy/go-linux"
)

const (
	// guestMemory is the RAM of the guest. It must fit in the memory of the
	// worker function (3008 MB) with the host process. go-linux boots with 4095
	// MiB at most: its memory has a 32-bit address space, and 4 GiB is refused.
	guestMemory = 2048 << 20
	// guestUser is who the untrusted commands run as. The mounted workspace
	// shows as owned by it.
	guestUser = "1000:1000"

	guestWorkspace = "/workspace"
	guestModCache  = "/gomodcache"

	// outputLimit bounds what is kept of each of a command's streams.
	outputLimit = 1 << 20
)

// guestEnv keeps everything a build writes in /tmp, and the Go command off the
// network.
var guestEnv = []string{
	"HOME=/tmp",
	"GOPATH=/tmp/gopath",
	"GOCACHE=/tmp/gocache",
	"GOMODCACHE=" + guestModCache,
	"GOPROXY=off",
	"GOTOOLCHAIN=local",
	"CGO_ENABLED=0",
}

// guestSetup runs as root before any untrusted command: the root file system
// becomes read-only, and /tmp is the one place left to write besides the
// workspace.
const guestSetup = "mount -t tmpfs -o mode=1777 tmpfs /tmp && mount -o remount,ro /"

// hostMount is a directory of the host the guest only reads.
type hostMount struct {
	host, guest string
}

// SandboxConfig is what a sandbox is given of the host.
type SandboxConfig struct {
	// Image is the guest's root file system. It needs sh and mount.
	Image linux.Image
	// Workspace is the host directory the guest reads and writes.
	Workspace string
	// ModCache is the host's Go module cache, mounted read-only. It may be
	// empty for a workspace without dependencies.
	ModCache string
	// JIT compiles the guest's hot code to native code of the host.
	JIT bool
	// ReadOnly are further directories of the host the guest may read.
	ReadOnly []hostMount
	// Network is where the guest may connect to. The zero value is nowhere.
	Network linux.NetworkConfig
	// Env is added to guestEnv.
	Env []string
	// NoBaseline skips recording the workspace, for a second machine on a
	// workspace whose changes another one reports. Diff may not be called.
	NoBaseline bool
	// Memory is the guest's RAM. Zero is guestMemory.
	Memory uint64
}

// Sandbox is a machine with a workspace.
type Sandbox struct {
	vm       *linux.Machine
	baseline *baseline
	dirs     []*linux.HostDir
	env      []string
}

// CommandResult is how a command of the guest ended.
type CommandResult struct {
	Stdout   string
	Stderr   string
	ExitCode int
	Duration time.Duration
}

// StartSandbox records the workspace and boots a machine on it. The caller
// closes the Sandbox.
func StartSandbox(ctx context.Context, cfg SandboxConfig) (_ *Sandbox, err error) {
	s := &Sandbox{env: append(slices.Clone(guestEnv), cfg.Env...)}
	defer func() {
		if err != nil {
			s.Close()
		}
	}()
	if !cfg.NoBaseline {
		if s.baseline, err = newBaseline(ctx, cfg.Workspace); err != nil {
			return nil, fmt.Errorf("record the workspace: %w", err)
		}
	}

	var mounts []linux.Mount
	mount := func(hostDir, guestPath string, readOnly bool) error {
		dir, err := linux.OpenHostDir(hostDir)
		if err != nil {
			return err
		}
		s.dirs = append(s.dirs, dir)
		mounts = append(mounts, linux.Mount{Path: guestPath, FS: dir, ReadOnly: readOnly})
		return nil
	}
	if err := mount(cfg.Workspace, guestWorkspace, false); err != nil {
		return nil, err
	}
	if cfg.ModCache != "" {
		if err := mount(cfg.ModCache, guestModCache, true); err != nil {
			return nil, err
		}
	}

	for _, m := range cfg.ReadOnly {
		if err := mount(m.host, m.guest, true); err != nil {
			return nil, err
		}
	}

	// Nothing of the host's environment is passed on.
	s.vm, err = linux.New(linux.Config{
		Image:   cfg.Image,
		Network: cfg.Network,
		Mounts:  mounts,
		Limits:  linux.Limits{MemoryBytes: cmp.Or(cfg.Memory, guestMemory)},
		CPU:     linux.CPUConfig{JIT: cfg.JIT},
	})
	if err != nil {
		return nil, fmt.Errorf("boot: %w", err)
	}
	setup := s.vm.Command("sh", "-c", guestSetup)
	setup.User = "root"
	if out, err := setup.CombinedOutput(ctx); err != nil {
		return nil, fmt.Errorf("set up the guest: %w: %s", err, out)
	}
	return s, nil
}

// Run runs a command in the workspace. A command that exits with a code other
// than 0 is a result, not an error. When ctx ends first, the error is ctx's and
// the result holds the output up to then.
func (s *Sandbox) Run(ctx context.Context, name string, args ...string) (CommandResult, error) {
	stdout := &tailBuffer{limit: outputLimit}
	res, err := s.exec(ctx, nil, stdout, name, args...)
	res.Stdout = stdout.String()
	return res, err
}

// exec runs a command whose standard output goes to stdout instead of the
// result.
func (s *Sandbox) exec(ctx context.Context, stdin io.Reader, stdout io.Writer, name string, args ...string) (CommandResult, error) {
	if s.vm == nil {
		return CommandResult{}, linux.ErrStopped
	}
	stderr := &tailBuffer{limit: outputLimit}
	cmd := s.vm.Command(name, args...)
	cmd.User, cmd.Dir, cmd.Env = guestUser, guestWorkspace, s.env
	cmd.Stdin = stdin
	cmd.Stdout, cmd.Stderr = stdout, stderr

	start := time.Now()
	err := cmd.Run(ctx)
	res := CommandResult{Stderr: stderr.String(), Duration: time.Since(start)}
	var exit *linux.ExitError
	if errors.As(err, &exit) {
		res.ExitCode, err = exit.ExitCode(), nil
	}
	return res, err
}

// Diff stops the machine, so that nothing of the guest changes the workspace
// any more, and returns the changes since StartSandbox. No command can be run
// afterwards.
func (s *Sandbox) Diff(ctx context.Context) ([]byte, error) {
	if err := s.stop(); err != nil {
		return nil, fmt.Errorf("stop the machine: %w", err)
	}
	return s.baseline.patch(ctx)
}

func (s *Sandbox) stop() error {
	if s.vm == nil {
		return nil
	}
	err := s.vm.Close()
	s.vm = nil
	return err
}

// Close discards the machine. The workspace stays as the guest left it.
func (s *Sandbox) Close() error {
	errs := []error{s.stop()}
	for _, dir := range s.dirs {
		errs = append(errs, dir.Close())
	}
	s.dirs = nil
	if s.baseline != nil {
		errs = append(errs, s.baseline.close())
	}
	return errors.Join(errs...)
}

// DownloadModules fills modCache with the dependencies of the module in
// workspace. It runs on the host, so it takes modules from the module proxy
// only: fetching from a repository would run version control tools on what the
// workspace names.
func DownloadModules(ctx context.Context, workspace, modCache string) error {
	cmd := exec.CommandContext(ctx, "go", "mod", "download")
	cmd.Dir = workspace
	cmd.Env = append(os.Environ(),
		"GOMODCACHE="+modCache,
		"GOPROXY=https://proxy.golang.org",
		"GOPRIVATE=",
		"GONOPROXY=",
		"GONOSUMDB=",
		"GOFLAGS=-modcacherw",
		"GOTOOLCHAIN=local",
		"GOWORK=off",
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("go mod download: %w: %s", err, out)
	}
	return nil
}

// tailBuffer keeps the last limit bytes written to it: the end of a log is
// where a failure is reported.
type tailBuffer struct {
	limit   int
	buf     []byte
	dropped bool
}

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.buf = append(t.buf, p...)
	// Cut only at twice the limit, so that the bytes are not moved on every
	// write.
	if len(t.buf) > 2*t.limit {
		t.buf = t.buf[:copy(t.buf, t.buf[len(t.buf)-t.limit:])]
		t.dropped = true
	}
	return len(p), nil
}

func (t *tailBuffer) String() string {
	if len(t.buf) > t.limit {
		return "[truncated]\n" + string(t.buf[len(t.buf)-t.limit:])
	}
	if t.dropped {
		return "[truncated]\n" + string(t.buf)
	}
	return string(t.buf)
}
