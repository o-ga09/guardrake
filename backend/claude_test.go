package main

import (
	"bytes"
	"context"
	"log/slog"
	"net/netip"
	"slices"
	"strings"
	"testing"

	linuxnet "github.com/goccy/go-linux/net"
)

const testToken = "sk-ant-oat01-abcdefghijklmnopqrstuvwxyz"

func TestClaudeArgs(t *testing.T) {
	off := claudeConfig{}.args(false)
	if i := slices.Index(off, "--disallowedTools"); i < 0 || off[i+1] != "WebSearch,WebFetch" {
		t.Errorf("args without the web = %q", off)
	}
	on := claudeConfig{WebSearch: true, FetchDomains: []string{"pkg.go.dev"}, Model: "m"}.args(true)
	if slices.Contains(on, "--disallowedTools") || !slices.Contains(on, "--continue") || !slices.Contains(on, "--model") {
		t.Errorf("args with the web = %q", on)
	}
}

func TestClaudeNetwork(t *testing.T) {
	ctx := context.Background()
	pub := netip.MustParseAddr("93.184.216.34")
	base := claudeNetwork(nil)
	if !base.Permit(ctx, linuxnet.Destination{Network: "tcp", Names: []string{"api.anthropic.com"}, Addr: pub, Port: 80}) {
		t.Error("api.anthropic.com:80 (in-process gateway) must be permitted")
	}
	if base.Permit(ctx, linuxnet.Destination{Network: "tcp", Names: []string{"api.anthropic.com"}, Addr: pub, Port: 443}) {
		t.Error("direct api.anthropic.com:443 must be denied")
	}
	if base.Permit(ctx, linuxnet.Destination{Network: "tcp", Names: []string{"pkg.go.dev"}, Addr: pub, Port: 443}) {
		t.Error("pkg.go.dev must not be permitted without FetchDomains")
	}
	withDomain := claudeNetwork([]string{"pkg.go.dev"})
	if !withDomain.Permit(ctx, linuxnet.Destination{Network: "tcp", Names: []string{"pkg.go.dev"}, Addr: pub, Port: 443}) {
		t.Error("pkg.go.dev:443 must be permitted with FetchDomains")
	}
}

func TestClaudeGuestEnvIsolatesRealCredential(t *testing.T) {
	env := claudeGuestEnv()
	joined := strings.Join(env, "\n")
	if !slices.Contains(env, "CLAUDE_CODE_OAUTH_TOKEN="+dummyClaudeToken) {
		t.Errorf("missing dummy token: %v", env)
	}
	if !slices.Contains(env, "ANTHROPIC_BASE_URL=http://api.anthropic.com") {
		t.Errorf("missing gateway base URL: %v", env)
	}
	if strings.Contains(joined, testToken) {
		t.Errorf("real token leaked into guest env: %v", env)
	}
}

func TestClaudeEvents(t *testing.T) {
	var logs bytes.Buffer
	e := &claudeEvents{logger: slog.New(slog.NewTextHandler(&logs, nil)), token: testToken}
	stream := `{"type":"system"}
{"type":"user","message":{"content":"a string"}}
{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Write","input":{"file_path":"a.go","content":"FILEBODY"}},{"type":"tool_use","name":"Bash","input":{"command":"echo ` + testToken + `"}}]}}
` + strings.Repeat("x", eventLimit+10) + `
{"type":"result","is_error":false,"result":"done ` + testToken + `"}
`
	// In pieces, as a program writes.
	for i := 0; i < len(stream); i += 1000 {
		e.Write([]byte(stream[i:min(i+1000, len(stream))]))
	}
	e.flush()
	if !e.finished || e.failed || e.result != "done ***" {
		t.Errorf("finished %v, failed %v, result %q", e.finished, e.failed, e.result)
	}
	got := logs.String()
	if !strings.Contains(got, "file_path=a.go") || !strings.Contains(got, "echo ***") {
		t.Errorf("log = %s", got)
	}
	if strings.Contains(got, "FILEBODY") || strings.Contains(got, testToken) {
		t.Errorf("log holds what it may not: %s", got)
	}
}

func TestWithoutToken(t *testing.T) {
	r, err := withoutToken(taskResult{patch: []byte("+x"), log: []byte("a " + testToken), summary: testToken, passed: true}, testToken)
	if err != nil || !r.passed || string(r.log) != "a ***" || r.summary != "***" || string(r.patch) != "+x" {
		t.Errorf("result = %+v, %v", r, err)
	}
	r, err = withoutToken(taskResult{patch: []byte("+" + testToken), passed: true}, testToken)
	if err == nil || r.passed || r.patch != nil {
		t.Errorf("a patch with the token: %+v, %v", r, err)
	}
}

// TestClaudeGuest boots a machine with the CLI and a token that is not one: the
// CLI has to start, reach the API and be refused. It needs
// GUARDRAKE_CLAUDE_DIR, a directory with bin/claude and lib/.
func TestClaudeGuest(t *testing.T) {
	dir := claudeDirForTest(t)
	image := pullForTest(t)
	g, err := startClaude(context.Background(), SandboxConfig{Image: image, Workspace: t.TempDir()},
		claudeConfig{Dir: dir, Token: testToken}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()
	_, err = g.Code(context.Background(), "say hello")
	t.Logf("claude: %v", err)
	if err == nil || !strings.Contains(err.Error(), "401") && !strings.Contains(strings.ToLower(err.Error()), "auth") {
		t.Errorf("err = %v, want a refused token", err)
	}
}
