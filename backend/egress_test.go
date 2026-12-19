package main

import (
	"context"
	"net/netip"
	"slices"
	"testing"

	linuxnet "github.com/goccy/go-linux/net"
)

func TestEgressGatewayPermitAndLedger(t *testing.T) {
	gw := newEgressGateway(claudeHosts, []string{"pkg.go.dev", "*.wildcard.example", "1.1.1.1"})
	netCfg := gw.Network()
	if netCfg.Permit == nil || netCfg.Connect == nil {
		t.Fatal("Network() must set Permit and Connect")
	}

	ctx := context.Background()
	publicIP := netip.MustParseAddr("93.184.216.34")
	metadataIP := netip.MustParseAddr("169.254.169.254")
	privateIP := netip.MustParseAddr("10.0.0.5")
	loopbackIP := netip.MustParseAddr("127.0.0.1")

	// Allowed exact host lookup and port 443 TCP connection.
	if !netCfg.Permit(ctx, linuxnet.Destination{Names: []string{"api.anthropic.com"}}) {
		t.Error("expected api.anthropic.com lookup allowed")
	}
	if !netCfg.Permit(ctx, linuxnet.Destination{Network: "tcp", Names: []string{"PKG.GO.DEV."}, Addr: publicIP, Port: 443}) {
		t.Error("expected pkg.go.dev:443 allowed (case/trailing-dot normalized)")
	}
	if !netCfg.Permit(ctx, linuxnet.Destination{Network: "tcp", Names: []string{"pkg.go.dev"}, Addr: publicIP, Port: 443}) {
		t.Error("expected second pkg.go.dev:443 allowed")
	}

	// Denied cases: unlisted host, wildcard, direct IP, metadata/private/loopback IP, wrong port, UDP.
	deniedCases := map[string]linuxnet.Destination{
		"unlisted lookup":  {Names: []string{"evil.example.com"}},
		"wildcard ignored": {Names: []string{"sub.wildcard.example"}},
		"direct IP":        {Network: "tcp", Addr: publicIP, Port: 443},
		"metadata IP":      {Network: "tcp", Names: []string{"pkg.go.dev"}, Addr: metadataIP, Port: 443},
		"private IP":       {Network: "tcp", Names: []string{"pkg.go.dev"}, Addr: privateIP, Port: 443},
		"loopback IP":      {Network: "tcp", Names: []string{"pkg.go.dev"}, Addr: loopbackIP, Port: 443},
		"port 80":          {Network: "tcp", Names: []string{"pkg.go.dev"}, Addr: publicIP, Port: 80},
		"udp 443":          {Network: "udp", Names: []string{"pkg.go.dev"}, Addr: publicIP, Port: 443},
	}
	for name, dest := range deniedCases {
		if netCfg.Permit(ctx, dest) {
			t.Errorf("%s: expected denied", name)
		}
	}

	// Verify aggregated ledger counts.
	entries := gw.Entries()
	wantAllowed := egressEntry{Host: "pkg.go.dev", Port: 443, Allowed: true, Count: 2}
	if !slices.Contains(entries, wantAllowed) {
		t.Errorf("missing %+v in %+v", wantAllowed, entries)
	}
	blocked := gw.BlockedHosts()
	for _, want := range []string{"evil.example.com", "93.184.216.34", "pkg.go.dev"} {
		if !slices.Contains(blocked, want) {
			t.Errorf("blocked hosts %v missing %q", blocked, want)
		}
	}
}

func TestEgressGatewayEmptyLedgerIsSafe(t *testing.T) {
	gw := newEgressGateway(nil, nil)
	if len(gw.Entries()) != 0 || len(gw.BlockedHosts()) != 0 {
		t.Errorf("expected empty ledger: %+v / %+v", gw.Entries(), gw.BlockedHosts())
	}
}

func TestEgressGatewayBlockedDeltaTracker(t *testing.T) {
	gw := newEgressGateway(nil, nil)
	netCfg := gw.Network()
	ctx := context.Background()
	nextBlocked := gw.newBlockedTracker()

	if got := nextBlocked(); len(got) != 0 {
		t.Fatalf("initial delta = %v, want empty", got)
	}
	netCfg.Permit(ctx, linuxnet.Destination{Names: []string{"b.example.com"}})
	netCfg.Permit(ctx, linuxnet.Destination{Names: []string{"a.example.com"}})
	if got := nextBlocked(); !slices.Equal(got, []string{"a.example.com", "b.example.com"}) {
		t.Fatalf("first delta = %v", got)
	}
	// No new blocks -> empty delta.
	if got := nextBlocked(); len(got) != 0 {
		t.Fatalf("second delta = %v, want empty", got)
	}
	// Repeat block of a.example.com appears again in the next delta.
	netCfg.Permit(ctx, linuxnet.Destination{Names: []string{"a.example.com"}})
	if got := nextBlocked(); !slices.Equal(got, []string{"a.example.com"}) {
		t.Fatalf("third delta = %v", got)
	}
}
