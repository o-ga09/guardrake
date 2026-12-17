package main

import (
	"bytes"
	"cmp"
	"errors"
	"io"
	"net/http"
	"strings"
)

const (
	claudeGatewayHost = "api.anthropic.com"
	claudeGatewayPort = 80
	claudeUpstreamURL = "https://api.anthropic.com"
	// dummyClaudeToken is passed to the guest so Claude Code runs without ever
	// seeing the real credential held on the host.
	dummyClaudeToken = "sk-ant-oat01-guardrake-dummy-token-00000000"
)

// claudeGateway is an in-process HTTP reverse proxy that receives Claude API
// requests from the guest over go-linux's Connect pipeListener, replaces
// credentials with the host's real token, enforces an endpoint/header allowlist,
// and streams responses back while masking any accidental token reflection.
type claudeGateway struct {
	token    string
	upstream string
	client   *http.Client
	listener *pipeListener
	server   *http.Server

	// beforeForward optionally rejects requests before forwarding upstream
	// (e.g. HTTP 429 when a task's token budget is exceeded).
	beforeForward func(r *http.Request) (status int, message string)
	// newObserver optionally creates per-response streaming observers (Stage 3 usage metering).
	newObserver func(contentType string, statusCode int) (onChunk func([]byte), onDone func())
}

func newClaudeGateway(token, upstream string) *claudeGateway {
	gw := &claudeGateway{
		token:    token,
		upstream: strings.TrimRight(cmp.Or(upstream, claudeUpstreamURL), "/"),
		client: &http.Client{
			// Never follow redirects so the real credential can never be sent
			// to any host other than the fixed upstream.
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
		listener: newPipeListener(),
	}
	gw.server = &http.Server{Handler: http.HandlerFunc(gw.serveHTTP)}
	go func() { _ = gw.server.Serve(gw.listener) }()
	return gw
}

// attach registers the in-process gateway endpoint on eg and blocks direct
// port-443 egress to api.anthropic.com so Claude API traffic must flow through
// the gateway.
func (g *claudeGateway) attach(eg *egressGateway) {
	delete(eg.policy.hosts, claudeGatewayHost)
	eg.policy.inProcess[claudeGatewayHost] = claudeGatewayPort
	eg.inProcessDial = g.listener.connect
}

// attachMeter wires token usage metering and per-task 429 enforcement onto g.
func (g *claudeGateway) attachMeter(m *usageMeter) {
	if m == nil {
		return
	}
	g.beforeForward = func(*http.Request) (int, string) {
		if m.Exceeded() {
			return http.StatusTooManyRequests, errTokenLimitExceeded.Error()
		}
		return 0, ""
	}
	g.newObserver = m.anthropicObserver
}

func (g *claudeGateway) Close() error {
	return errors.Join(g.server.Close(), g.listener.Close())
}

func allowedGatewayPath(r *http.Request) bool {
	if r.Method != http.MethodPost {
		return false
	}
	raw := strings.ToLower(r.URL.RawPath)
	if strings.Contains(raw, "..") || strings.Contains(raw, "%2f") || strings.Contains(raw, "%5c") {
		return false
	}
	return r.URL.Path == "/v1/messages" || r.URL.Path == "/v1/messages/count_tokens"
}

func copyAllowedRequestHeaders(dst, src http.Header) {
	for name, values := range src {
		lower := strings.ToLower(name)
		allowed := lower == "content-type" || lower == "accept" || lower == "accept-encoding" || lower == "user-agent" ||
			(strings.HasPrefix(lower, "anthropic-") && !strings.Contains(lower, "key") && !strings.Contains(lower, "token") && !strings.Contains(lower, "auth"))
		if !allowed {
			continue
		}
		for _, v := range values {
			dst.Add(name, v)
		}
	}
}

func (g *claudeGateway) serveHTTP(w http.ResponseWriter, r *http.Request) {
	if !allowedGatewayPath(r) {
		http.Error(w, "forbidden path", http.StatusForbidden)
		return
	}
	if g.beforeForward != nil {
		if status, msg := g.beforeForward(r); status != 0 {
			http.Error(w, msg, status)
			return
		}
	}
	target := g.upstream + r.URL.Path
	if r.URL.RawQuery != "" {
		target += "?" + r.URL.RawQuery
	}
	upReq, err := http.NewRequestWithContext(r.Context(), http.MethodPost, target, r.Body)
	if err != nil {
		http.Error(w, "bad upstream request", http.StatusBadGateway)
		return
	}
	copyAllowedRequestHeaders(upReq.Header, r.Header)
	if g.token != "" {
		if strings.HasPrefix(g.token, "sk-ant-api") {
			upReq.Header.Set("x-api-key", g.token)
		} else {
			upReq.Header.Set("Authorization", "Bearer "+g.token)
		}
	}

	resp, err := g.client.Do(upReq)
	if err != nil {
		http.Error(w, "upstream error", http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()

	for name, values := range resp.Header {
		switch strings.ToLower(name) {
		case "connection", "keep-alive", "proxy-authenticate", "proxy-authorization", "te", "trailers", "transfer-encoding", "upgrade", "content-length":
			continue
		}
		for _, v := range values {
			if g.token != "" {
				v = strings.ReplaceAll(v, g.token, "***")
			}
			w.Header().Add(name, v)
		}
	}
	w.WriteHeader(resp.StatusCode)

	flusher, _ := w.(http.Flusher)
	contentType := resp.Header.Get("Content-Type")
	var onChunk func([]byte)
	var onDone func()
	if g.newObserver != nil {
		onChunk, onDone = g.newObserver(contentType, resp.StatusCode)
	}
	mw := &maskStreamWriter{
		dst:     w,
		flusher: flusher,
		secret:  []byte(g.token),
		onWrite: onChunk,
	}
	buf := make([]byte, 4096)
	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			if _, wErr := mw.Write(buf[:n]); wErr != nil {
				if onDone != nil {
					onDone()
				}
				return
			}
		}
		if readErr != nil {
			break
		}
	}
	_ = mw.Flush()
	if onDone != nil {
		onDone()
	}
}

// maskStreamWriter replaces occurrences of secret even across chunk boundaries
// while flushing each chunk immediately for SSE streaming.
type maskStreamWriter struct {
	dst     io.Writer
	flusher http.Flusher
	secret  []byte
	tail    []byte
	onWrite func([]byte)
}

func (m *maskStreamWriter) emit(p []byte) error {
	if len(p) == 0 {
		return nil
	}
	if m.onWrite != nil {
		m.onWrite(p)
	}
	if _, err := m.dst.Write(p); err != nil {
		return err
	}
	if m.flusher != nil {
		m.flusher.Flush()
	}
	return nil
}

func (m *maskStreamWriter) Write(p []byte) (int, error) {
	if len(m.secret) == 0 {
		return len(p), m.emit(p)
	}
	data := append(m.tail, p...)
	masked := bytes.ReplaceAll(data, m.secret, []byte("***"))
	keep := len(m.secret) - 1
	if len(masked) <= keep {
		m.tail = append([]byte(nil), masked...)
		return len(p), nil
	}
	cut := len(masked) - keep
	m.tail = append([]byte(nil), masked[cut:]...)
	return len(p), m.emit(masked[:cut])
}

func (m *maskStreamWriter) Flush() error {
	if len(m.tail) == 0 {
		return nil
	}
	rest := m.tail
	if len(m.secret) > 0 {
		rest = bytes.ReplaceAll(rest, m.secret, []byte("***"))
	}
	m.tail = nil
	return m.emit(rest)
}
