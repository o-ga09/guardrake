// Command backend works on a workspace in a sandbox and prints the changes made
// to it. With -task, an agent makes them; without, a command is run.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log"
	"log/slog"
	"os"
	"os/signal"
	"time"

	"github.com/goccy/go-linux/oci"
	"github.com/gollem-dev/gollem"
	"github.com/gollem-dev/gollem/llm/gemini"
)

func main() {
	log.SetFlags(0)
	// Lambda sets the address of its runtime API.
	if os.Getenv("AWS_LAMBDA_RUNTIME_API") != "" {
		if err := serve(context.Background()); err != nil {
			log.Fatal(err)
		}
		return
	}
	workspace := flag.String("workspace", "", "exported tree to work on, without .git (required)")
	image := flag.String("image", "golang:1.27-alpine", "guest image")
	timeout := flag.Duration("timeout", 10*time.Minute, "limit of the command, or of the whole task")
	claudeDir := flag.String("claude", "", "directory with bin/claude and lib/ for linux/arm64 musl (required with -task, with CLAUDE_CODE_OAUTH_TOKEN)")
	jit := flag.Bool("jit", false, "compile the guest's hot code to native code")
	task := flag.String("task", "", "request to the agent; the command is then what tests its changes")
	project := flag.String("project", os.Getenv("GOOGLE_CLOUD_PROJECT"), "Google Cloud project of the model (required with -task)")
	location := flag.String("location", "global", "Vertex AI location")
	model := flag.String("model", "gemini-4-neon", "model ID")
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
	var llm gollem.LLMClient
	claude := claudeConfig{Dir: *claudeDir, Token: os.Getenv("CLAUDE_CODE_OAUTH_TOKEN")}
	if *task != "" {
		if claude.Dir == "" || claude.Token == "" {
			log.Fatal("-claude and CLAUDE_CODE_OAUTH_TOKEN are required with -task")
		}
		if *project == "" {
			log.Fatal("-project or GOOGLE_CLOUD_PROJECT is required with -task")
		}
		// Application Default Credentials; they stay on the host.
		client, err := gemini.New(ctx, *project, *location, gemini.WithModel(*model))
		if err != nil {
			log.Fatal(err)
		}
		llm = client
	}
	code, err := run(ctx, options{
		workspace: *workspace, image: *image, jit: *jit, timeout: *timeout,
		command: command, task: *task, llm: llm, claude: claude,
	}, os.Stdout, os.Stderr)
	if err != nil {
		log.Fatal(err)
	}
	os.Exit(code)
}

type options struct {
	workspace string
	image     string
	jit       bool
	timeout   time.Duration
	command   []string
	// task is the request to the agent. Empty runs the command only.
	task  string
	model string
	llm   gollem.LLMClient
	// claude is how Claude Code, which makes the changes of a task, is run.
	claude claudeConfig
	// seed is a patch the workspace starts with. It is part of the patch that
	// comes out.
	seed []byte
	// summary receives the last answer of the model. It may be nil.
	summary *string
	// egress receives the aggregated outbound network log of Claude Code. It may be nil.
	egress *[]egressEntry
	// meter tracks token usage across Gemini and Claude for the task. It may be nil.
	meter *usageMeter
}

// run writes what happens to logs and the patch to patch, and returns the exit
// code: that of the command, or of the last test of the task.
func run(ctx context.Context, o options, patch, logs io.Writer) (int, error) {
	image, err := oci.Pull(ctx, o.image, oci.Options{})
	if err != nil {
		return 0, fmt.Errorf("pull %s: %w", o.image, err)
	}
	defer image.Close()

	config := SandboxConfig{Image: image, Workspace: o.workspace, JIT: o.jit, Network: newEgressGateway(nil, goModuleHosts).Network()}
	sandbox, err := StartSandbox(ctx, config)
	if err != nil {
		return 0, err
	}
	defer sandbox.Close()
	// After the baseline was recorded and before the guest runs anything.
	if len(o.seed) > 0 {
		if err := applyPatch(ctx, o.workspace, o.seed); err != nil {
			return 0, err
		}
	}

	command := func(ctx context.Context) (CommandResult, error) {
		res, err := sandbox.Run(ctx, o.command[0], o.command[1:]...)
		fmt.Fprint(logs, res.Stdout, res.Stderr)
		if err != nil {
			return res, fmt.Errorf("run %q after %s: %w", o.command, res.Duration.Round(time.Second), err)
		}
		fmt.Fprintf(logs, "exit %d in %s\n", res.ExitCode, res.Duration.Round(time.Millisecond))
		return res, nil
	}

	limited, cancel := context.WithTimeout(ctx, o.timeout)
	defer cancel()
	var code int
	if o.task == "" {
		res, err := command(limited)
		if err != nil {
			return 0, err
		}
		code = res.ExitCode
	} else {
		shell := func(ctx context.Context, line string) (CommandResult, error) {
			res, err := sandbox.Run(ctx, "sh", "-c", line)
			fmt.Fprint(logs, res.Stdout, res.Stderr)
			if err != nil {
				return res, fmt.Errorf("run %q after %s: %w", line, res.Duration.Round(time.Second), err)
			}
			fmt.Fprintf(logs, "exit %d in %s\n", res.ExitCode, res.Duration.Round(time.Millisecond))
			return res, nil
		}
		logger := slog.New(slog.NewTextHandler(logs, nil))
		// Booted when the model first asks for a change.
		var claude *claudeGuest
		gw := o.claude.Gateway
		if gw == nil {
			gw = newEgressGateway(nil, o.claude.FetchDomains)
		}
		claudeCfg := o.claude
		claudeCfg.Gateway = gw
		claudeCfg.Meter = o.meter
		stopClaude := func() error {
			if claude == nil {
				return nil
			}
			g := claude
			claude = nil
			return g.Close()
		}
		defer func() {
			_ = stopClaude()
			if o.egress != nil {
				*o.egress = gw.Entries()
			}
		}()
		out, err := Orchestrate(limited, wrapMeteredLLM(o.llm, o.model, o.meter), Task{
			Code: func(ctx context.Context, instruction string) (answer string, err error) {
				if claude == nil {
					if claude, err = startClaude(ctx, config, claudeCfg, logger); err != nil {
						return "", err
					}
				}
				return claude.Code(ctx, instruction)
			},
			Prompt:       o.task,
			Workspace:    o.workspace,
			Run:          shell,
			BlockedHosts: gw.newBlockedTracker(),
			Logger:       logger,
		})
		if err != nil {
			return 0, err
		}
		fmt.Fprintln(logs, out.Summary)
		if o.summary != nil {
			*o.summary = out.Summary
		}
		// Nothing may change the workspace while the patch is taken.
		if err := stopClaude(); err != nil {
			return 0, err
		}
	}

	diff, err := sandbox.Diff(ctx)
	if err != nil {
		return 0, err
	}
	_, err = patch.Write(diff)
	return code, err
}
