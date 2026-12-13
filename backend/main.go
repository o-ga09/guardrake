// Command backend runs a command on a workspace in a sandbox and prints what it
// wrote and the changes it made.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"time"

	"github.com/goccy/go-linux/oci"
)

func main() {
	log.SetFlags(0)
	workspace := flag.String("workspace", "", "exported tree to work on, without .git (required)")
	image := flag.String("image", "golang:1.27-alpine", "guest image")
	timeout := flag.Duration("timeout", 10*time.Minute, "limit of the command")
	jit := flag.Bool("jit", false, "compile the guest's hot code to native code")
	flag.Parse()
	if *workspace == "" {
		log.Fatal("-workspace is required")
	}
	command := flag.Args()
	if len(command) == 0 {
		command = []string{"go", "test", "./..."}
	}

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	code, err := run(ctx, *workspace, *image, *jit, *timeout, command, os.Stdout, os.Stderr)
	if err != nil {
		log.Fatal(err)
	}
	os.Exit(code)
}

// run writes the command's output to logs and the patch to patch, and returns
// the command's exit code.
func run(ctx context.Context, workspace, imageRef string, jit bool, timeout time.Duration, command []string, patch, logs io.Writer) (int, error) {
	modCache, err := os.MkdirTemp("", "guardrake-mod-")
	if err != nil {
		return 0, err
	}
	defer os.RemoveAll(modCache)
	if err := DownloadModules(ctx, workspace, modCache); err != nil {
		return 0, err
	}
	image, err := oci.Pull(ctx, imageRef, oci.Options{})
	if err != nil {
		return 0, fmt.Errorf("pull %s: %w", imageRef, err)
	}
	defer image.Close()

	sandbox, err := StartSandbox(ctx, SandboxConfig{Image: image, Workspace: workspace, ModCache: modCache, JIT: jit})
	if err != nil {
		return 0, err
	}
	defer sandbox.Close()

	commandCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	res, err := sandbox.Run(commandCtx, command[0], command[1:]...)
	fmt.Fprint(logs, res.Stdout, res.Stderr)
	if err != nil {
		return 0, fmt.Errorf("run %q after %s: %w", command, res.Duration.Round(time.Second), err)
	}
	fmt.Fprintf(logs, "exit %d in %s\n", res.ExitCode, res.Duration.Round(time.Millisecond))

	diff, err := sandbox.Diff(ctx)
	if err != nil {
		return 0, err
	}
	_, err = patch.Write(diff)
	return res.ExitCode, err
}
