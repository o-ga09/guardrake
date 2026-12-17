package main

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/gollem-dev/gollem"
)

func TestUsageMeterJSONAndSSEAndCacheAndPricing(t *testing.T) {
	pricing, err := parsePricingJSON(`{
		"claude-sonnet-4-6": {"input": 3.0, "output": 15.0, "cache_write": 3.75, "cache_read": 0.30},
		"gemini-4-neon": {"input": 1.0, "output": 4.0, "cache_write": 0, "cache_read": 0.25}
	}`)
	if err != nil {
		t.Fatal(err)
	}
	meter := newUsageMeter(0, pricing)

	// 1. Standard JSON Messages API response.
	onChunk, onDone := meter.anthropicObserver("application/json", http.StatusOK)
	onChunk([]byte(`{"model":"claude-sonnet-4-6","usage":{"input_tokens":1000,"output_tokens":200,"cache_creation_input_tokens":500,"cache_read_input_tokens":2000}}`))
	onDone()

	// 2. Streaming SSE Messages API response split across chunks.
	onChunk, onDone = meter.anthropicObserver("text/event-stream; charset=utf-8", http.StatusOK)
	sse := "event: message_start\n" +
		"data: {\"type\":\"message_start\",\"message\":{\"model\":\"claude-sonnet-4-6\",\"usage\":{\"input_tokens\":500,\"cache_creation_input_tokens\":100,\"cache_read_input_tokens\":400,\"output_tokens\":2}}}\n\n" +
		"event: content_block_delta\ndata: {\"type\":\"content_block_delta\"}\n\n" +
		"event: message_delta\ndata: {\"type\":\"message_delta\",\"usage\":{\"output_tokens\":80}}\n\n" +
		"event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n"
	for i := 0; i < len(sse); i += 37 {
		onChunk([]byte(sse[i:min(i+37, len(sse))]))
	}
	onDone()

	// 3. Gemini response via meteredLLM wrapper (InputToken includes CacheReadInputToken).
	llm := wrapMeteredLLM(&usageLLM{res: &gollem.Response{
		Texts:               []string{"ok"},
		InputToken:          1000,
		OutputToken:         500,
		CacheReadInputToken: 400,
	}}, "gemini-4-neon", meter)
	sess, err := llm.NewSession(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sess.Generate(context.Background(), []gollem.Input{gollem.Text("hi")}); err != nil {
		t.Fatal(err)
	}

	snap := meter.Snapshot()
	claude := snap.Models["claude-sonnet-4-6"]
	if claude.InputTokens != 1500 || claude.OutputTokens != 280 || claude.CacheCreationTokens != 600 || claude.CacheReadTokens != 2400 || claude.TotalTokens != 4780 {
		t.Errorf("claude usage = %+v", claude)
	}
	gemini := snap.Models["gemini-4-neon"]
	if gemini.InputTokens != 600 || gemini.CacheReadTokens != 400 || gemini.OutputTokens != 500 || gemini.TotalTokens != 1500 {
		t.Errorf("gemini usage = %+v", gemini)
	}
	if snap.TotalTokens != 6280 || !snap.CostKnown || snap.CostMicrosUSD <= 0 {
		t.Errorf("snapshot = %+v", snap)
	}
}

func TestUsageMeterUnknownModelLeavesCostUnknown(t *testing.T) {
	meter := newUsageMeter(0, nil)
	meter.AddClaude("claude-unknown-model", 1000, 500, 0, 0)
	snap := meter.Snapshot()
	if snap.TotalTokens != 1500 || snap.CostKnown || snap.CostMicrosUSD != 0 {
		t.Errorf("snapshot = %+v", snap)
	}
}

func TestClaudeGatewayReturns429WhenTaskTokenLimitExceeded(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"model":"claude-sonnet-4-6","usage":{"input_tokens":600,"output_tokens":500}}`)
	}))
	defer upstream.Close()

	meter := newUsageMeter(1000, nil)
	gw := newClaudeGateway("sk-ant-oat01-REAL", upstream.URL)
	gw.attachMeter(meter)
	defer gw.Close()
	client := gatewayClient(gw)

	// 1st call succeeds and pushes total to 1100 >= 1000.
	res, err := client.Post("http://api.anthropic.com/v1/messages", "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("1st status = %d", res.StatusCode)
	}
	if !meter.Exceeded() {
		t.Fatal("expected meter to be exceeded after 1st call")
	}

	// 2nd call must be rejected with 429 before reaching upstream.
	res, err = client.Post("http://api.anthropic.com/v1/messages", "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("2nd status = %d, want 429", res.StatusCode)
	}
}

func TestMeteredLLMStopsWhenTaskTokenLimitExceeded(t *testing.T) {
	meter := newUsageMeter(100, nil)
	meter.AddClaude("m", 100, 0, 0, 0)
	llm := wrapMeteredLLM(&usageLLM{res: &gollem.Response{Texts: []string{"ok"}}}, "gemini-4-neon", meter)
	sess, err := llm.NewSession(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sess.Generate(context.Background(), []gollem.Input{gollem.Text("hi")}); !errors.Is(err, errTokenLimitExceeded) {
		t.Fatalf("err = %v, want %v", err, errTokenLimitExceeded)
	}
}

func TestUsageMeterMalformedResponseDoesNotPanicOrBlock(t *testing.T) {
	meter := newUsageMeter(0, nil)
	onChunk, onDone := meter.anthropicObserver("application/json", http.StatusOK)
	onChunk([]byte(`{not valid json`))
	onDone()
	if meter.Snapshot().TotalTokens != 0 {
		t.Errorf("unexpected usage %+v", meter.Snapshot())
	}
}

func TestFakeStoreDailyUsageConcurrentAdditionAndSingle80PercentWarning(t *testing.T) {
	store := newFakeStore()
	var wg sync.WaitGroup
	for range 5 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := store.AddDailyUsage(context.Background(), "2026-12-17", taskUsage{
				TotalTokens: 200, CostMicrosUSD: 1500, CostKnown: true,
			})
			if err != nil {
				t.Errorf("AddDailyUsage: %v", err)
			}
		}()
	}
	wg.Wait()
	du, err := store.DailyUsage(context.Background(), "2026-12-17")
	if err != nil {
		t.Fatal(err)
	}
	if du.TotalTokens != 1000 || du.CostMicrosUSD != 7500 {
		t.Fatalf("daily usage = %+v", du)
	}
	first, err := store.MarkDailyWarned(context.Background(), "2026-12-17")
	if err != nil || !first {
		t.Fatalf("1st MarkDailyWarned = %v, %v", first, err)
	}
	second, err := store.MarkDailyWarned(context.Background(), "2026-12-17")
	if err != nil || second {
		t.Fatalf("2nd MarkDailyWarned = %v, %v", second, err)
	}
}
