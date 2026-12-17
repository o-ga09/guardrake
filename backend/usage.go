package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"net/http"
	"strings"
	"sync"

	"github.com/gollem-dev/gollem"
)

const (
	// Default token limits (0 disables a limit; overridden via environment).
	defaultTaskTokenLimit  int64 = 2_000_000
	defaultDailyTokenLimit int64 = 10_000_000

	// usageCaptureLimit caps how much of a JSON response is buffered for metering.
	usageCaptureLimit = 2 << 20
	usageSSELineLimit = 1 << 20
)

var errTokenLimitExceeded = errors.New("トークン使用量の上限に達した")

// modelPricing holds USD per 1,000,000 tokens for a single model.
type modelPricing struct {
	InputPerMillion      float64 `json:"input"`
	OutputPerMillion     float64 `json:"output"`
	CacheWritePerMillion float64 `json:"cache_write"`
	CacheReadPerMillion  float64 `json:"cache_read"`
}

func parsePricingJSON(raw string) (map[string]modelPricing, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	var out map[string]modelPricing
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil, err
	}
	return out, nil
}

// tokenCounts tracks input/output/cache tokens and estimated USD micros.
type tokenCounts struct {
	InputTokens         int64 `dynamodbav:"input_tokens" json:"inputTokens"`
	OutputTokens        int64 `dynamodbav:"output_tokens" json:"outputTokens"`
	CacheCreationTokens int64 `dynamodbav:"cache_creation_tokens" json:"cacheCreationTokens"`
	CacheReadTokens     int64 `dynamodbav:"cache_read_tokens" json:"cacheReadTokens"`
	TotalTokens         int64 `dynamodbav:"total_tokens" json:"totalTokens"`
	CostMicrosUSD       int64 `dynamodbav:"cost_micros_usd,omitempty" json:"costMicrosUsd,omitempty"`
	CostKnown           bool  `dynamodbav:"cost_known" json:"costKnown"`
}

// taskUsage is stored on taskRecord.Usage.
type taskUsage struct {
	Models        map[string]tokenCounts `dynamodbav:"models,omitempty" json:"models,omitempty"`
	TotalTokens   int64                  `dynamodbav:"total_tokens" json:"totalTokens"`
	CostMicrosUSD int64                  `dynamodbav:"cost_micros_usd,omitempty" json:"costMicrosUsd,omitempty"`
	CostKnown     bool                   `dynamodbav:"cost_known" json:"costKnown"`
}

// dailyUsage is stored in DynamoDB under pk="usage#<YYYY-MM-DD>" with TTL 90 days.
type dailyUsage struct {
	PK            string `dynamodbav:"pk"`
	InputTokens   int64  `dynamodbav:"input_tokens"`
	OutputTokens  int64  `dynamodbav:"output_tokens"`
	CacheCreation int64  `dynamodbav:"cache_creation_tokens"`
	CacheRead     int64  `dynamodbav:"cache_read_tokens"`
	TotalTokens   int64  `dynamodbav:"total_tokens"`
	CostMicrosUSD int64  `dynamodbav:"cost_micros_usd"`
	CostUnknown   int64  `dynamodbav:"cost_unknown_runs"`
	Warned80      bool   `dynamodbav:"warned_80,omitempty"`
	ExpiresAt     int64  `dynamodbav:"expires_at"`
}

// formatDailyCost formats daily usage for the Integrations screen.
func formatDailyCost(d dailyUsage) string {
	if d.TotalTokens == 0 {
		return "$0.00 (0 tokens)"
	}
	if d.CostUnknown > 0 && d.CostMicrosUSD == 0 {
		return fmt.Sprintf("不明 (%d tokens)", d.TotalTokens)
	}
	usd := float64(d.CostMicrosUSD) / 1_000_000
	if d.CostUnknown > 0 {
		return fmt.Sprintf("推定 $%.2f+ (%d tokens・単価未設定モデルあり)", usd, d.TotalTokens)
	}
	return fmt.Sprintf("推定 $%.2f (%d tokens)", usd, d.TotalTokens)
}

// usageMeter aggregates token usage across Claude (Gateway) and Gemini (gollem)
// for a single task and enforces the per-task token cap.
type usageMeter struct {
	mu      sync.Mutex
	limit   int64
	pricing map[string]modelPricing
	models  map[string]tokenCounts
	total   int64
}

func newUsageMeter(limit int64, pricing map[string]modelPricing) *usageMeter {
	return &usageMeter{
		limit:   limit,
		pricing: pricing,
		models:  map[string]tokenCounts{},
	}
}

func (m *usageMeter) add(model string, uncachedIn, out, cacheCreate, cacheRead int64) {
	if uncachedIn < 0 {
		uncachedIn = 0
	}
	if out < 0 {
		out = 0
	}
	if cacheCreate < 0 {
		cacheCreate = 0
	}
	if cacheRead < 0 {
		cacheRead = 0
	}
	total := uncachedIn + out + cacheCreate + cacheRead
	if total == 0 {
		return
	}
	if model == "" {
		model = "unknown"
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	cur := m.models[model]
	cur.InputTokens += uncachedIn
	cur.OutputTokens += out
	cur.CacheCreationTokens += cacheCreate
	cur.CacheReadTokens += cacheRead
	cur.TotalTokens += total
	if p, ok := m.pricing[model]; ok {
		usd := (float64(uncachedIn)*p.InputPerMillion +
			float64(out)*p.OutputPerMillion +
			float64(cacheCreate)*p.CacheWritePerMillion +
			float64(cacheRead)*p.CacheReadPerMillion) / 1_000_000
		cur.CostMicrosUSD += int64(math.Round(usd * 1_000_000))
		cur.CostKnown = true
	} else {
		cur.CostKnown = false
	}
	m.models[model] = cur
	m.total += total
}

// AddClaude records Anthropic Messages API token counts, where input_tokens
// excludes cache_creation_input_tokens and cache_read_input_tokens.
func (m *usageMeter) AddClaude(model string, input, output, cacheCreate, cacheRead int64) {
	m.add(model, input, output, cacheCreate, cacheRead)
}

// AddGemini records gollem.Response token counts, where InputToken includes
// cached input tokens.
func (m *usageMeter) AddGemini(model string, inputTotal, output, cacheCreate, cacheRead int64) {
	uncached := inputTotal - cacheCreate - cacheRead
	if uncached < 0 {
		uncached = 0
	}
	m.add(model, uncached, output, cacheCreate, cacheRead)
}

func (m *usageMeter) Exceeded() bool {
	if m == nil || m.limit <= 0 {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.total >= m.limit
}

func (m *usageMeter) Snapshot() taskUsage {
	if m == nil {
		return taskUsage{}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.models) == 0 {
		return taskUsage{}
	}
	out := taskUsage{
		Models:      maps.Clone(m.models),
		TotalTokens: m.total,
		CostKnown:   true,
	}
	for _, c := range m.models {
		out.CostMicrosUSD += c.CostMicrosUSD
		if !c.CostKnown {
			out.CostKnown = false
		}
	}
	return out
}

// anthropicObserver returns streaming callbacks for one HTTP response from
// Anthropic's Messages API (JSON or SSE). Malformed payloads are silently
// ignored so metering never breaks a task.
func (m *usageMeter) anthropicObserver(contentType string, statusCode int) (onChunk func([]byte), onDone func()) {
	if m == nil || statusCode != http.StatusOK {
		return nil, nil
	}
	ct := strings.ToLower(contentType)
	switch {
	case strings.Contains(ct, "text/event-stream"):
		var (
			lineBuf     []byte
			skipLine    bool
			model       string
			inTok       int64
			outTok      int64
			cacheCreate int64
			cacheRead   int64
		)
		processLine := func(line []byte) {
			line = bytes.TrimSpace(line)
			data, ok := bytes.CutPrefix(line, []byte("data:"))
			if !ok {
				return
			}
			data = bytes.TrimSpace(data)
			var ev struct {
				Type    string `json:"type"`
				Message struct {
					Model string `json:"model"`
					Usage struct {
						InputTokens         int64 `json:"input_tokens"`
						OutputTokens        int64 `json:"output_tokens"`
						CacheCreationTokens int64 `json:"cache_creation_input_tokens"`
						CacheReadTokens     int64 `json:"cache_read_input_tokens"`
					} `json:"usage"`
				} `json:"message"`
				Usage struct {
					InputTokens         int64 `json:"input_tokens"`
					OutputTokens        int64 `json:"output_tokens"`
					CacheCreationTokens int64 `json:"cache_creation_input_tokens"`
					CacheReadTokens     int64 `json:"cache_read_input_tokens"`
				} `json:"usage"`
			}
			if json.Unmarshal(data, &ev) != nil {
				return
			}
			switch ev.Type {
			case "message_start":
				if ev.Message.Model != "" {
					model = ev.Message.Model
				}
				inTok = max(inTok, ev.Message.Usage.InputTokens)
				outTok = max(outTok, ev.Message.Usage.OutputTokens)
				cacheCreate = max(cacheCreate, ev.Message.Usage.CacheCreationTokens)
				cacheRead = max(cacheRead, ev.Message.Usage.CacheReadTokens)
			case "message_delta":
				inTok = max(inTok, ev.Usage.InputTokens)
				outTok = max(outTok, ev.Usage.OutputTokens)
				cacheCreate = max(cacheCreate, ev.Usage.CacheCreationTokens)
				cacheRead = max(cacheRead, ev.Usage.CacheReadTokens)
			}
		}
		onChunk = func(p []byte) {
			for len(p) > 0 {
				head, rest, found := bytes.Cut(p, []byte("\n"))
				if !skipLine && len(lineBuf)+len(head) <= usageSSELineLimit {
					lineBuf = append(lineBuf, head...)
				} else {
					lineBuf, skipLine = lineBuf[:0], true
				}
				if !found {
					return
				}
				if !skipLine {
					processLine(lineBuf)
				}
				lineBuf, skipLine = lineBuf[:0], false
				p = rest
			}
		}
		onDone = func() {
			if !skipLine && len(lineBuf) > 0 {
				processLine(lineBuf)
			}
			m.AddClaude(model, inTok, outTok, cacheCreate, cacheRead)
		}
		return onChunk, onDone

	case strings.Contains(ct, "application/json"):
		var buf bytes.Buffer
		overflow := false
		onChunk = func(p []byte) {
			if overflow {
				return
			}
			if buf.Len()+len(p) > usageCaptureLimit {
				overflow = true
				return
			}
			buf.Write(p)
		}
		onDone = func() {
			if overflow || buf.Len() == 0 {
				return
			}
			var body struct {
				Model string `json:"model"`
				Usage struct {
					InputTokens         int64 `json:"input_tokens"`
					OutputTokens        int64 `json:"output_tokens"`
					CacheCreationTokens int64 `json:"cache_creation_input_tokens"`
					CacheReadTokens     int64 `json:"cache_read_input_tokens"`
				} `json:"usage"`
			}
			if json.Unmarshal(buf.Bytes(), &body) != nil {
				return
			}
			m.AddClaude(body.Model, body.Usage.InputTokens, body.Usage.OutputTokens, body.Usage.CacheCreationTokens, body.Usage.CacheReadTokens)
		}
		return onChunk, onDone
	}
	return nil, nil
}

// wrapMeteredLLM wraps a gollem.LLMClient to record Gemini token usage and stop
// calls once the per-task token limit is exceeded.
func wrapMeteredLLM(base gollem.LLMClient, model string, meter *usageMeter) gollem.LLMClient {
	if base == nil || meter == nil {
		return base
	}
	return &meteredLLM{base: base, model: model, meter: meter}
}

type meteredLLM struct {
	base  gollem.LLMClient
	model string
	meter *usageMeter
}

func (l *meteredLLM) NewSession(ctx context.Context, options ...gollem.SessionOption) (gollem.Session, error) {
	sess, err := l.base.NewSession(ctx, options...)
	if err != nil {
		return nil, err
	}
	return &meteredSession{base: sess, model: l.model, meter: l.meter}, nil
}

func (l *meteredLLM) GenerateEmbedding(ctx context.Context, dimension int, input []string) ([][]float64, error) {
	return l.base.GenerateEmbedding(ctx, dimension, input)
}

func (l *meteredLLM) WebSearch(ctx context.Context, query string, opts ...gollem.WebSearchOption) (*gollem.WebSearchResult, error) {
	return l.base.WebSearch(ctx, query, opts...)
}

type meteredSession struct {
	base  gollem.Session
	model string
	meter *usageMeter
}

func (s *meteredSession) Generate(ctx context.Context, input []gollem.Input, opts ...gollem.GenerateOption) (*gollem.Response, error) {
	if s.meter.Exceeded() {
		return nil, errTokenLimitExceeded
	}
	res, err := s.base.Generate(ctx, input, opts...)
	if res != nil {
		s.meter.AddGemini(s.model, int64(res.InputToken), int64(res.OutputToken), int64(res.CacheCreationInputToken), int64(res.CacheReadInputToken))
	}
	return res, err
}

func (s *meteredSession) Stream(ctx context.Context, input []gollem.Input, opts ...gollem.GenerateOption) (<-chan *gollem.Response, error) {
	if s.meter.Exceeded() {
		return nil, errTokenLimitExceeded
	}
	inCh, err := s.base.Stream(ctx, input, opts...)
	if err != nil {
		return nil, err
	}
	outCh := make(chan *gollem.Response)
	go func() {
		defer close(outCh)
		for res := range inCh {
			if res != nil {
				s.meter.AddGemini(s.model, int64(res.InputToken), int64(res.OutputToken), int64(res.CacheCreationInputToken), int64(res.CacheReadInputToken))
			}
			outCh <- res
		}
	}()
	return outCh, nil
}

func (s *meteredSession) History() (*gollem.History, error)       { return s.base.History() }
func (s *meteredSession) AppendHistory(h *gollem.History) error    { return s.base.AppendHistory(h) }
func (s *meteredSession) CountToken(ctx context.Context, input ...gollem.Input) (int, error) {
	return s.base.CountToken(ctx, input...)
}
