package main

import (
	"bufio"
	"context"
	"io"
	stdnet "net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strings"
	"testing"

	linuxnet "github.com/goccy/go-linux/net"
)

func gatewayClient(gw *claudeGateway) *http.Client {
	return &http.Client{
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (stdnet.Conn, error) {
				return gw.listener.connect(ctx, linuxnet.Destination{Network: "tcp", Names: []string{claudeGatewayHost}, Port: claudeGatewayPort})
			},
		},
	}
}

func TestClaudeGatewaySwapsCredentialFiltersHeadersAndAllowsOnlyMessagesPaths(t *testing.T) {
	realToken := "sk-ant-oat01-REAL-SECRET-TOKEN-99999999"
	var gotAuth, gotAPIKey, gotCookie, gotVersion, gotBeta, gotPath, gotBody string
	var upstreamHits int

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamHits++
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		gotAPIKey = r.Header.Get("x-api-key")
		gotCookie = r.Header.Get("Cookie")
		gotVersion = r.Header.Get("anthropic-version")
		gotBeta = r.Header.Get("anthropic-beta")
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"id":"msg_1","type":"message","usage":{"input_tokens":10,"output_tokens":5}}`)
	}))
	defer upstream.Close()

	gw := newClaudeGateway(realToken, upstream.URL)
	defer gw.Close()
	client := gatewayClient(gw)

	// Allowed: POST /v1/messages with spoofed auth & cookie.
	req, _ := http.NewRequest(http.MethodPost, "http://api.anthropic.com/v1/messages", strings.NewReader(`{"model":"claude"}`))
	req.Header.Set("Authorization", "Bearer "+dummyClaudeToken)
	req.Header.Set("x-api-key", "spoofed-key")
	req.Header.Set("Cookie", "session=evil")
	req.Header.Set("anthropic-version", "2023-06-01")
	req.Header.Set("anthropic-beta", "oauth-2025-04-20")
	req.Header.Set("Content-Type", "application/json")

	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", res.StatusCode)
	}
	if gotPath != "/v1/messages" || gotBody != `{"model":"claude"}` {
		t.Errorf("forwarded path=%q body=%q", gotPath, gotBody)
	}
	if gotAuth != "Bearer "+realToken || gotAPIKey != "" || gotCookie != "" {
		t.Errorf("headers auth=%q x-api-key=%q cookie=%q", gotAuth, gotAPIKey, gotCookie)
	}
	if gotVersion != "2023-06-01" || gotBeta != "oauth-2025-04-20" {
		t.Errorf("anthropic headers version=%q beta=%q", gotVersion, gotBeta)
	}

	// Allowed: POST /v1/messages/count_tokens.
	res, err = client.Post("http://api.anthropic.com/v1/messages/count_tokens", "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("count_tokens status = %d", res.StatusCode)
	}

	// Denied paths and methods must return 403 and never reach upstream.
	hitsBefore := upstreamHits
	for _, tc := range []struct{ method, url string }{
		{http.MethodGet, "http://api.anthropic.com/v1/messages"},
		{http.MethodPost, "http://api.anthropic.com/v1/files"},
		{http.MethodGet, "http://api.anthropic.com/v1/models"},
		{http.MethodPost, "http://api.anthropic.com/v1/messages/../files"},
		{http.MethodPost, "http://api.anthropic.com/v1/messages%2f..%2ffiles"},
	} {
		req, _ := http.NewRequest(tc.method, tc.url, strings.NewReader(`{}`))
		res, err := client.Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", tc.method, tc.url, err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusForbidden {
			t.Errorf("%s %s: status = %d, want 403", tc.method, tc.url, res.StatusCode)
		}
	}
	if upstreamHits != hitsBefore {
		t.Errorf("denied requests reached upstream: +%d", upstreamHits-hitsBefore)
	}
}

func TestClaudeGatewayDoesNotFollowRedirects(t *testing.T) {
	evilReached := false
	evil := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		evilReached = true
		io.WriteString(w, "stolen")
	}))
	defer evil.Close()

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, evil.URL+"/steal", http.StatusFound)
	}))
	defer upstream.Close()

	gw := newClaudeGateway("sk-ant-oat01-REAL-TOKEN-12345678", upstream.URL)
	defer gw.Close()
	client := gatewayClient(gw)
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

	res, err := client.Post("http://api.anthropic.com/v1/messages", "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusFound || evilReached {
		t.Fatalf("status=%d evilReached=%v", res.StatusCode, evilReached)
	}
}

func TestClaudeGatewayStreamsSSEAndMasksReflectedToken(t *testing.T) {
	realToken := "sk-ant-oat01-SUPER-SECRET-VALUE-987654"
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		flusher, _ := w.(http.Flusher)
		chunks := []string{
			"event: message_start\ndata: {\"type\":\"message_start\"}\n\n",
			"event: content_block_delta\ndata: echo " + realToken[:15],
			realToken[15:] + "\n\n",
			"event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n",
		}
		for _, c := range chunks {
			_, _ = io.WriteString(w, c)
			if flusher != nil {
				flusher.Flush()
			}
		}
	}))
	defer upstream.Close()

	gw := newClaudeGateway(realToken, upstream.URL)
	defer gw.Close()
	client := gatewayClient(gw)

	res, err := client.Post("http://api.anthropic.com/v1/messages", "application/json", strings.NewReader(`{"stream":true}`))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()

	var events []string
	var all strings.Builder
	sc := bufio.NewScanner(res.Body)
	for sc.Scan() {
		line := sc.Text()
		all.WriteString(line + "\n")
		if strings.HasPrefix(line, "event: ") {
			events = append(events, line)
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	if want := []string{"event: message_start", "event: content_block_delta", "event: message_stop"}; !slices.Equal(events, want) {
		t.Errorf("SSE events = %v, want %v", events, want)
	}
	if strings.Contains(all.String(), realToken) {
		t.Errorf("real token leaked through gateway response: %s", all.String())
	}
	if !strings.Contains(all.String(), "echo ***") {
		t.Errorf("expected masked token in response: %s", all.String())
	}
}

func TestClaudeGatewayAttachPermitsOnlyInProcessPort80(t *testing.T) {
	eg := newEgressGateway(nil, []string{"pkg.go.dev"})
	gw := newClaudeGateway("sk-ant-oat01-REAL", "https://api.anthropic.com")
	defer gw.Close()
	gw.attach(eg)

	netCfg := eg.Network()
	ctx := context.Background()
	pub := netip.MustParseAddr("160.79.104.10")

	if !netCfg.Permit(ctx, linuxnet.Destination{Names: []string{claudeGatewayHost}}) {
		t.Error("lookup of api.anthropic.com must be permitted")
	}
	if !netCfg.Permit(ctx, linuxnet.Destination{Network: "tcp", Names: []string{claudeGatewayHost}, Addr: pub, Port: 80}) {
		t.Error("in-process api.anthropic.com:80 must be permitted")
	}
	if netCfg.Permit(ctx, linuxnet.Destination{Network: "tcp", Names: []string{claudeGatewayHost}, Addr: pub, Port: 443}) {
		t.Error("direct api.anthropic.com:443 must be denied when gateway is attached")
	}
}
