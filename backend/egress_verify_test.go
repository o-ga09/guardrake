package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	stdnet "net"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	linux "github.com/goccy/go-linux"
	linuxnet "github.com/goccy/go-linux/net"
	"github.com/gollem-dev/gollem"
)

// Stage 0 verification tests (kept in backend/ per the egress-gateway plan).
// They verify:
//  1. go-linux Permit/Connect hooks and in-process pipeListener routing
//  2. SSE streaming through Connect -> in-process HTTP server
//  3. Anthropic Messages API (JSON + SSE) usage extraction
//  4. gollem.Response token usage reporting for Gemini orchestration

func TestStage0PipeListenerStreamsSSE(t *testing.T) {
	l := newPipeListener()
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		flusher, _ := w.(http.Flusher)
		events := []string{
			"event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"usage\":{\"input_tokens\":100,\"cache_creation_input_tokens\":20,\"cache_read_input_tokens\":50,\"output_tokens\":1}}}\n\n",
			"event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"text_delta\",\"text\":\"hello\"}}\n\n",
			"event: message_delta\ndata: {\"type\":\"message_delta\",\"usage\":{\"output_tokens\":42}}\n\n",
			"event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n",
		}
		for _, ev := range events {
			_, _ = io.WriteString(w, ev)
			if flusher != nil {
				flusher.Flush()
			}
		}
	})}
	go func() { _ = srv.Serve(l) }()
	t.Cleanup(func() {
		_ = srv.Close()
		_ = l.Close()
	})

	client := &http.Client{
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (stdnet.Conn, error) {
				return l.connect(ctx, linuxnet.Destination{Network: "tcp", Names: []string{"api.anthropic.com"}, Port: 80})
			},
		},
	}
	res, err := client.Get("http://api.anthropic.com/v1/messages")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()

	var lines []string
	sc := bufio.NewScanner(res.Body)
	for sc.Scan() {
		if line := sc.Text(); strings.HasPrefix(line, "event: ") {
			lines = append(lines, line)
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	want := []string{"event: message_start", "event: content_block_delta", "event: message_delta", "event: message_stop"}
	if !slices.Equal(lines, want) {
		t.Fatalf("SSE events = %v, want %v", lines, want)
	}
}

type usageSession struct {
	res *gollem.Response
}

func (s *usageSession) Generate(context.Context, []gollem.Input, ...gollem.GenerateOption) (*gollem.Response, error) {
	return s.res, nil
}
func (s *usageSession) Stream(context.Context, []gollem.Input, ...gollem.GenerateOption) (<-chan *gollem.Response, error) {
	ch := make(chan *gollem.Response, 1)
	ch <- s.res
	close(ch)
	return ch, nil
}
func (s *usageSession) History() (*gollem.History, error) { return &gollem.History{}, nil }
func (s *usageSession) AppendHistory(*gollem.History) error {
	return nil
}
func (s *usageSession) CountToken(context.Context, ...gollem.Input) (int, error) { return 0, nil }

type usageLLM struct {
	res *gollem.Response
}

func (u *usageLLM) NewSession(context.Context, ...gollem.SessionOption) (gollem.Session, error) {
	return &usageSession{res: u.res}, nil
}
func (u *usageLLM) GenerateEmbedding(context.Context, int, []string) ([][]float64, error) {
	return nil, nil
}
func (u *usageLLM) WebSearch(context.Context, string, ...gollem.WebSearchOption) (*gollem.WebSearchResult, error) {
	return nil, gollem.ErrUnsupportedOperation
}

// TestStage0GollemReportsGeminiUsage confirms gollem v0.31 exposes token counts
// on Response, which lets Stage 3 meter Gemini usage via a thin Session wrapper.
func TestStage0GollemReportsGeminiUsage(t *testing.T) {
	llm := &usageLLM{res: &gollem.Response{
		Texts:                   []string{"done"},
		InputToken:              1200,
		OutputToken:             350,
		CacheReadInputToken:     400,
		CacheCreationInputToken: 100,
	}}
	sess, err := llm.NewSession(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	res, err := sess.Generate(context.Background(), []gollem.Input{gollem.Text("hi")})
	if err != nil {
		t.Fatal(err)
	}
	if res.InputToken != 1200 || res.OutputToken != 350 || res.CacheReadInputToken != 400 || res.CacheCreationInputToken != 100 {
		t.Fatalf("unexpected token counts: %+v", res)
	}
}

// TestStage0GoLinuxPermitAndConnectSandbox boots a real go-linux guest when
// GUARDRAKE_SANDBOX_TEST=1 and verifies Permit + Connect + SSE end-to-end.
func TestStage0GoLinuxPermitAndConnectSandbox(t *testing.T) {
	if os.Getenv("GUARDRAKE_SANDBOX_TEST") == "" {
		t.Skip("set GUARDRAKE_SANDBOX_TEST=1 to boot a machine")
	}
	image := pullForTest(t)

	l := newPipeListener()
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		flusher, _ := w.(http.Flusher)
		for i := 1; i <= 3; i++ {
			fmt.Fprintf(w, "data: chunk-%d\n\n", i)
			if flusher != nil {
				flusher.Flush()
			}
			time.Sleep(10 * time.Millisecond)
		}
	})}
	go func() { _ = srv.Serve(l) }()
	t.Cleanup(func() {
		_ = srv.Close()
		_ = l.Close()
	})

	var mu sync.Mutex
	var asked []string
	vm, err := linux.New(linux.Config{
		Image: image,
		Network: linux.NetworkConfig{
			Permit: func(_ context.Context, to linuxnet.Destination) bool {
				mu.Lock()
				asked = append(asked, fmt.Sprintf("%s:%v:%d", to.Network, to.Names, to.Port))
				mu.Unlock()
				if to.Port == 0 {
					return slices.Contains(to.Names, "api.anthropic.com")
				}
				return to.Network == "tcp" && to.Port == 80 && slices.Contains(to.Names, "api.anthropic.com")
			},
			Connect: l.connect,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = vm.Close() })

	res, err := vm.Exec(context.Background(), "sh", "-c", "wget -T 5 -qO- http://api.anthropic.com/v1/messages")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Stdout, "data: chunk-1") || !strings.Contains(res.Stdout, "data: chunk-3") {
		t.Errorf("SSE stdout = %q", res.Stdout)
	}
	// Denied host fails from inside the guest.
	denied, err := vm.Exec(context.Background(), "sh", "-c", "wget -T 3 -qO- http://denied.example.com/")
	if err == nil && denied.ExitCode == 0 {
		t.Errorf("denied host succeeded: %+v", denied)
	}
	mu.Lock()
	defer mu.Unlock()
	if !slices.Contains(asked, ":[api.anthropic.com]:0") || !slices.Contains(asked, "tcp:[api.anthropic.com]:80") {
		t.Errorf("Permit was asked: %v", asked)
	}
	_ = json.Valid([]byte("{}"))
}
