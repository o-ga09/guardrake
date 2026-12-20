package main

import (
	"cmp"
	"context"
	"errors"
	stdnet "net"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	linux "github.com/goccy/go-linux"
	linuxnet "github.com/goccy/go-linux/net"
)

var (
	cgnatPrefix = netip.MustParsePrefix("100.64.0.0/10")
	// errEgressDenied is returned by Connect if a disallowed destination reaches it.
	errEgressDenied = errors.New("egress destination denied")
)

// egressEntry summarizes all connection/lookup attempts for one (host, port, verdict).
type egressEntry struct {
	Host    string `json:"host"`
	Port    uint16 `json:"port"`
	Allowed bool   `json:"allowed"`
	Count   int    `json:"count"`
}

// egressPolicy decides which outbound destinations a guest may resolve and connect to.
// Matching is exact lowercase hostname only; wildcards, direct IPs, non-443 ports
// (except registered in-process gateway endpoints), UDP, and non-public IPs are denied.
type egressPolicy struct {
	hosts     map[string]bool
	inProcess map[string]uint16
}

// goModuleHosts are the hosts every task may reach so that the Go command can
// fetch modules and verify them. They are allowed without being listed in the
// settings.
var goModuleHosts = []string{"proxy.golang.org", "sum.golang.org", "storage.googleapis.com"}

func normalizeHost(host string) string {
	return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
}

func newEgressPolicy(groups ...[]string) egressPolicy {
	p := egressPolicy{
		hosts:     map[string]bool{},
		inProcess: map[string]uint16{},
	}
	for _, list := range groups {
		for _, raw := range list {
			h := normalizeHost(raw)
			if h == "" || !domainName.MatchString(h) {
				continue
			}
			p.hosts[h] = true
		}
	}
	return p
}

func isPublicIP(addr netip.Addr) bool {
	if !addr.IsValid() {
		return false
	}
	addr = addr.Unmap()
	if !addr.IsGlobalUnicast() || addr.IsPrivate() || cgnatPrefix.Contains(addr) {
		return false
	}
	return true
}

func (p egressPolicy) permitLookup(name string) (bool, string) {
	h := normalizeHost(name)
	if h == "" {
		return false, ""
	}
	if p.inProcess[h] != 0 || p.hosts[h] {
		return true, h
	}
	return false, h
}

func (p egressPolicy) permitConnect(to linuxnet.Destination) (allowed bool, host string, inProc bool) {
	if len(to.Names) == 0 {
		if to.Addr.IsValid() {
			return false, to.Addr.Unmap().String(), false
		}
		return false, "", false
	}
	first := normalizeHost(to.Names[0])
	if to.Network != "tcp" {
		return false, first, false
	}
	for _, raw := range to.Names {
		h := normalizeHost(raw)
		if port, ok := p.inProcess[h]; ok && to.Port == port {
			return true, h, true
		}
	}
	if to.Port != 443 || !isPublicIP(to.Addr) {
		return false, first, false
	}
	for _, raw := range to.Names {
		h := normalizeHost(raw)
		if p.hosts[h] {
			return true, h, false
		}
	}
	return false, first, false
}

type ledgerKey struct {
	host    string
	port    uint16
	allowed bool
}

// egressLedger aggregates allowed and blocked destinations per task.
type egressLedger struct {
	mu     sync.Mutex
	counts map[ledgerKey]int
}

func newEgressLedger() *egressLedger {
	return &egressLedger{counts: map[ledgerKey]int{}}
}

func (l *egressLedger) record(host string, port uint16, allowed bool) {
	if host == "" {
		return
	}
	l.mu.Lock()
	l.counts[ledgerKey{host: host, port: port, allowed: allowed}]++
	l.mu.Unlock()
}

func (l *egressLedger) entries() []egressEntry {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]egressEntry, 0, len(l.counts))
	for k, n := range l.counts {
		out = append(out, egressEntry{Host: k.host, Port: k.port, Allowed: k.allowed, Count: n})
	}
	slices.SortFunc(out, func(a, b egressEntry) int {
		if c := cmp.Compare(a.Host, b.Host); c != 0 {
			return c
		}
		if c := cmp.Compare(a.Port, b.Port); c != 0 {
			return c
		}
		if a.Allowed == b.Allowed {
			return 0
		}
		if a.Allowed {
			return -1
		}
		return 1
	})
	return out
}

func (l *egressLedger) blockedHosts() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	seen := map[string]bool{}
	var out []string
	for k := range l.counts {
		if !k.allowed && !seen[k.host] {
			seen[k.host] = true
			out = append(out, k.host)
		}
	}
	slices.Sort(out)
	return out
}

func (l *egressLedger) blockedCounts() map[string]int {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := map[string]int{}
	for k, n := range l.counts {
		if !k.allowed {
			out[k.host] += n
		}
	}
	return out
}

// egressGateway controls and records every outbound network lookup and
// connection made by a go-linux guest.
type egressGateway struct {
	policy        egressPolicy
	ledger        *egressLedger
	dial          func(ctx context.Context, to linuxnet.Destination) (stdnet.Conn, error)
	inProcessDial func(ctx context.Context, to linuxnet.Destination) (stdnet.Conn, error)
}

func newEgressGateway(groups ...[]string) *egressGateway {
	dialer := &stdnet.Dialer{Timeout: 30 * time.Second}
	return &egressGateway{
		policy: newEgressPolicy(groups...),
		ledger: newEgressLedger(),
		dial: func(ctx context.Context, to linuxnet.Destination) (stdnet.Conn, error) {
			return dialer.DialContext(ctx, "tcp4", netip.AddrPortFrom(to.Addr.Unmap(), to.Port).String())
		},
	}
}

func (g *egressGateway) Entries() []egressEntry { return g.ledger.entries() }
func (g *egressGateway) BlockedHosts() []string { return g.ledger.blockedHosts() }

// newBlockedTracker returns a closure that yields hosts whose blocked count
// increased since the previous call, sorted lexicographically.
func (g *egressGateway) newBlockedTracker() func() []string {
	prev := g.ledger.blockedCounts()
	return func() []string {
		cur := g.ledger.blockedCounts()
		var delta []string
		for host, n := range cur {
			if n > prev[host] {
				delta = append(delta, host)
			}
		}
		prev = cur
		slices.Sort(delta)
		return delta
	}
}

func (g *egressGateway) Network() linux.NetworkConfig {
	return linux.NetworkConfig{
		Permit: func(_ context.Context, to linuxnet.Destination) bool {
			// DNS lookup: Network is empty and Port is 0.
			if to.Network == "" && to.Port == 0 {
				if len(to.Names) == 0 {
					return false
				}
				ok, host := g.policy.permitLookup(to.Names[0])
				if !ok {
					g.ledger.record(host, 0, false)
				}
				return ok
			}
			ok, host, _ := g.policy.permitConnect(to)
			g.ledger.record(host, to.Port, ok)
			return ok
		},
		Connect: func(ctx context.Context, to linuxnet.Destination) (stdnet.Conn, error) {
			ok, _, inProc := g.policy.permitConnect(to)
			if !ok {
				return nil, errEgressDenied
			}
			if inProc && g.inProcessDial != nil {
				return g.inProcessDial(ctx, to)
			}
			return g.dial(ctx, to)
		},
	}
}

// pipeListener accepts in-process net.Pipe connections handed over by
// go-linux's NetworkConfig.Connect without opening any host listening socket.
type pipeListener struct {
	conns chan stdnet.Conn
	done  chan struct{}
	once  sync.Once
}

func newPipeListener() *pipeListener {
	return &pipeListener{conns: make(chan stdnet.Conn), done: make(chan struct{})}
}

func (l *pipeListener) Accept() (stdnet.Conn, error) {
	select {
	case c := <-l.conns:
		return c, nil
	case <-l.done:
		return nil, stdnet.ErrClosed
	}
}

func (l *pipeListener) Close() error {
	l.once.Do(func() { close(l.done) })
	return nil
}

func (l *pipeListener) Addr() stdnet.Addr { return &stdnet.TCPAddr{} }

func (l *pipeListener) connect(ctx context.Context, _ linuxnet.Destination) (stdnet.Conn, error) {
	client, server := stdnet.Pipe()
	select {
	case l.conns <- server:
		return client, nil
	case <-l.done:
		_ = client.Close()
		_ = server.Close()
		return nil, stdnet.ErrClosed
	case <-ctx.Done():
		_ = client.Close()
		_ = server.Close()
		return nil, ctx.Err()
	}
}
