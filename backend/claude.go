package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"

	linux "github.com/goccy/go-linux"
)

const (
	// guestClaude holds the CLI in the guest: bin/claude, and in lib the
	// libraries of C++ that a guest image of musl lacks.
	guestClaude = "/opt/claude"
	// eventLimit bounds one line of the CLI's output. A longer one, such as
	// the content of a large file, is not reported.
	eventLimit = 1 << 20
)

// claudeHosts are what the CLI cannot work without: the API, and the renewal of
// the token.
var claudeHosts = []string{"api.anthropic.com", "platform.claude.com"}

// claudeConfig is what Claude Code is run with.
type claudeConfig struct {
	// Dir is the host directory mounted as guestClaude.
	Dir string
	// Token is the long-lived token of `claude setup-token`. It stays on the
	// host inside claudeGateway and is never passed into the guest.
	Token string
	// Upstream overrides the Anthropic API base URL (used in tests).
	Upstream string
	// Model is empty for the CLI's default.
	Model     string
	WebSearch bool
	// FetchDomains are the hosts WebFetch, and any program of the guest, may
	// connect to besides the in-process Claude gateway. None turns WebFetch off.
	FetchDomains []string
	// Gateway controls and records the guest's outbound network traffic. If nil,
	// startClaude builds one from FetchDomains and attaches the Claude gateway.
	Gateway *egressGateway
	// Meter records Claude API token usage and enforces the per-task token cap.
	Meter *usageMeter
}

// claudeGuest is a machine in which Claude Code changes a workspace. What it
// runs there is not trusted, and its word on the tests is not taken.
type claudeGuest struct {
	sandbox *Sandbox
	config  claudeConfig
	gateway *egressGateway
	proxy   *claudeGateway
	logger  *slog.Logger
	runs    int
}

func claudeGuestEnv() []string {
	return []string{
		"CLAUDE_CODE_OAUTH_TOKEN=" + dummyClaudeToken,
		"ANTHROPIC_BASE_URL=http://" + claudeGatewayHost,
		"LD_LIBRARY_PATH=" + guestClaude + "/lib",
		"DISABLE_AUTOUPDATER=1",
		"CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1",
	}
}

func startClaude(ctx context.Context, sandbox SandboxConfig, config claudeConfig, logger *slog.Logger) (*claudeGuest, error) {
	eg := config.Gateway
	if eg == nil {
		eg = newEgressGateway(nil, config.FetchDomains)
	}
	proxy := newClaudeGateway(config.Token, config.Upstream)
	proxy.attach(eg)
	proxy.attachMeter(config.Meter)

	sandbox.NoBaseline = true
	sandbox.ReadOnly = append(sandbox.ReadOnly, hostMount{filepath.Clean(config.Dir), guestClaude})
	sandbox.Network = eg.Network()
	sandbox.Env = claudeGuestEnv()
	s, err := StartSandbox(ctx, sandbox)
	if err != nil {
		_ = proxy.Close()
		return nil, fmt.Errorf("start the guest of Claude Code: %w", err)
	}
	return &claudeGuest{sandbox: s, config: config, gateway: eg, proxy: proxy, logger: logger}, nil
}

func claudeNetwork(domains []string) linux.NetworkConfig {
	eg := newEgressGateway(nil, domains)
	eg.policy.inProcess[claudeGatewayHost] = claudeGatewayPort
	return eg.Network()
}

// args has every tool used without asking: the machine is what confines them.
func (c claudeConfig) args(again bool) []string {
	args := []string{
		"-p", "--output-format", "stream-json", "--verbose",
		// The settings and MCP servers of the repository are not loaded.
		"--setting-sources", "user", "--strict-mcp-config",
		"--dangerously-skip-permissions",
		// What is left in the workspace becomes the patch.
		"--append-system-prompt", "Every file you leave in the workspace becomes part of a pull request: remove build outputs and temporary files.",
	}
	var denied []string
	if !c.WebSearch {
		denied = append(denied, "WebSearch")
	}
	if len(c.FetchDomains) == 0 {
		denied = append(denied, "WebFetch")
	}
	if len(denied) > 0 {
		args = append(args, "--disallowedTools", strings.Join(denied, ","))
	}
	if c.Model != "" {
		args = append(args, "--model", c.Model)
	}
	if again {
		args = append(args, "--continue")
	}
	return args
}

// Code carries out an instruction and returns what Claude Code answered. Later
// calls continue the conversation.
func (g *claudeGuest) Code(ctx context.Context, instruction string) (string, error) {
	events := &claudeEvents{logger: g.logger, token: g.config.Token}
	res, err := g.sandbox.exec(ctx, strings.NewReader(instruction), events,
		guestClaude+"/bin/claude", g.config.args(g.runs > 0)...)
	g.runs++
	events.flush()
	switch {
	case err != nil:
		return "", fmt.Errorf("claude: %w", err)
	case events.failed || res.ExitCode != 0 || !events.finished:
		return "", errors.New("claude: " + events.mask(fmt.Sprintf("exit %d: %s %s",
			res.ExitCode, events.result, tail(strings.TrimSpace(res.Stderr), 2000))))
	}
	return events.result, nil
}

func (g *claudeGuest) Close() error {
	var proxyErr error
	if g.proxy != nil {
		proxyErr = g.proxy.Close()
	}
	return errors.Join(g.sandbox.Close(), proxyErr)
}

// withoutToken keeps the token the guest was given out of what a task leaves
// behind. A patch that holds it is dropped: it would reach the repository. An
// encoded copy is not found, which is why the guest reaches few hosts.
func withoutToken(r taskResult, token string) (taskResult, error) {
	if token == "" {
		return r, nil
	}
	r.log = bytes.ReplaceAll(r.log, []byte(token), []byte("***"))
	r.summary = strings.ReplaceAll(r.summary, token, "***")
	if bytes.Contains(r.patch, []byte(token)) {
		r.patch, r.passed = nil, false
		return r, errors.New("the patch holds the token of Claude and was dropped")
	}
	return r, nil
}

// claudeEvents reads the stream-json output, and reports the tools used without
// the contents of files.
type claudeEvents struct {
	logger *slog.Logger
	token  string
	line   []byte
	skip   bool // the rest of a line that is too long

	finished, failed bool
	result           string
}

// mask keeps the token out of what is saved.
func (e *claudeEvents) mask(s string) string {
	if e.token == "" {
		return s
	}
	return strings.ReplaceAll(s, e.token, "***")
}

func (e *claudeEvents) Write(p []byte) (int, error) {
	n := len(p)
	for {
		head, rest, found := bytes.Cut(p, []byte("\n"))
		if !e.skip && len(e.line)+len(head) <= eventLimit {
			e.line = append(e.line, head...)
		} else {
			e.line, e.skip = e.line[:0], true
		}
		if !found {
			return n, nil
		}
		e.flush()
		p = rest
	}
}

func (e *claudeEvents) flush() {
	line := e.line
	e.line, e.skip = e.line[:0], false
	var event struct {
		Type    string `json:"type"`
		IsError bool   `json:"is_error"`
		Result  string `json:"result"`
		Message struct {
			// A string in some events of the user.
			Content json.RawMessage `json:"content"`
		} `json:"message"`
	}
	if json.Unmarshal(line, &event) != nil {
		return
	}
	switch event.Type {
	case "result":
		e.finished, e.failed, e.result = true, event.IsError, e.mask(event.Result)
	case "assistant":
		var content []struct {
			Type  string         `json:"type"`
			Name  string         `json:"name"`
			Input map[string]any `json:"input"`
		}
		if json.Unmarshal(event.Message.Content, &content) != nil || e.logger == nil {
			return
		}
		for _, block := range content {
			if block.Type != "tool_use" {
				continue
			}
			attrs := []any{"name", block.Name}
			for _, key := range []string{"file_path", "command", "url", "query", "pattern"} {
				if v, ok := block.Input[key].(string); ok {
					attrs = append(attrs, key, e.mask(tail(v, 500)))
				}
			}
			e.logger.Info("claude", attrs...)
		}
	}
}
