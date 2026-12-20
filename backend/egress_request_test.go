package main

import (
	"context"
	"encoding/json"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	linuxnet "github.com/goccy/go-linux/net"
)

func TestEgressHostRisk(t *testing.T) {
	risky := []string{
		"gist.github.com",
		"GIST.GITHUB.COM.",
		"pastebin.com",
		"sub.pastebin.com",
		"my-bucket.s3.amazonaws.com",
		"my-bucket.s3.ap-northeast-1.amazonaws.com",
		"s3.amazonaws.com",
		"storage.googleapis.com",
		"acct.blob.core.windows.net",
		"webhook.site",
		"abc.ngrok-free.app",
		"hooks.slack.com",
		"raw.githubusercontent.com",
	}
	for _, host := range risky {
		if w := egressHostRisk(host); w == "" {
			t.Errorf("egressHostRisk(%q) = empty, want warning", host)
		}
	}
	safe := []string{
		"pkg.go.dev",
		"docs.python.org",
		"registry.npmjs.org",
		"example.com",
		"not-s3-amazonaws.example.com",
	}
	for _, host := range safe {
		if w := egressHostRisk(host); w != "" {
			t.Errorf("egressHostRisk(%q) = %q, want empty", host, w)
		}
	}
}

func TestResolveAllowedDomainsByScopeAndPermit(t *testing.T) {
	sec := defaultSecuritySettings()
	sec.FetchDomains = []string{"global.example.com"}
	sec.RepoFetchDomains = map[string][]string{
		"o-ga09/repo-a": {"repo-a.example.com", "global.example.com"},
		"o-ga09/repo-b": {"repo-b.example.com"},
	}

	gotA := resolveAllowedDomains(sec, "o-ga09/repo-a", []string{"task-1.example.com", "repo-a.example.com"})
	wantA := append(slices.Clone(goModuleHosts), "global.example.com", "repo-a.example.com", "task-1.example.com")
	if !slices.Equal(gotA, wantA) {
		t.Fatalf("repo-a task-1 domains = %v, want %v", gotA, wantA)
	}

	// Another task in repo-a gets global + repo-a, not task-1's domain.
	gotA2 := resolveAllowedDomains(sec, "o-ga09/repo-a", nil)
	wantA2 := append(slices.Clone(goModuleHosts), "global.example.com", "repo-a.example.com")
	if !slices.Equal(gotA2, wantA2) {
		t.Fatalf("repo-a task-2 domains = %v, want %v", gotA2, wantA2)
	}

	// Repo-b does not receive repo-a or task-1 domains.
	gotB := resolveAllowedDomains(sec, "o-ga09/repo-b", nil)
	wantB := append(slices.Clone(goModuleHosts), "global.example.com", "repo-b.example.com")
	if !slices.Equal(gotB, wantB) {
		t.Fatalf("repo-b domains = %v, want %v", gotB, wantB)
	}

	// Verify egressGateway Permit respects the resolved domains.
	ctx := context.Background()
	publicIP := netip.MustParseAddr("93.184.216.34")
	gw := newEgressGateway(nil, gotA)
	netCfg := gw.Network()
	for _, host := range wantA {
		if !netCfg.Permit(ctx, linuxnet.Destination{Network: "tcp", Names: []string{host}, Addr: publicIP, Port: 443}) {
			t.Errorf("expected %s permitted", host)
		}
	}
	if netCfg.Permit(ctx, linuxnet.Destination{Network: "tcp", Names: []string{"repo-b.example.com"}, Addr: publicIP, Port: 443}) {
		t.Error("expected repo-b.example.com denied for repo-a")
	}
}

func TestEgressRequestStoreAggregationAndDeniedPreservation(t *testing.T) {
	ctx := context.Background()
	store := newFakeStore()
	t1 := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	t2 := t1.Add(5 * time.Minute)
	t3 := t1.Add(10 * time.Minute)

	// First block creates pending request.
	if err := store.RecordBlockedEgress(ctx, "PKG.GO.DEV.", "task_1", "o-ga09/sample", 2, t1); err != nil {
		t.Fatal(err)
	}
	// Second block aggregates into the same host record, preserving first task.
	if err := store.RecordBlockedEgress(ctx, "pkg.go.dev", "task_2", "o-ga09/other", 3, t2); err != nil {
		t.Fatal(err)
	}
	req, ok, err := store.GetEgressRequest(ctx, "pkg.go.dev")
	if err != nil || !ok {
		t.Fatalf("get: ok=%v err=%v", ok, err)
	}
	if req.Status != egressStatusPending || req.FirstTaskID != "task_1" || req.LastTaskID != "task_2" ||
		req.FirstRepo != "o-ga09/sample" || req.LastRepo != "o-ga09/other" ||
		req.Count != 5 || req.FirstSeenAt != t1.Unix() || req.LastSeenAt != t2.Unix() {
		t.Fatalf("unexpected aggregated record: %+v", req)
	}

	// Once denied, subsequent blocks keep status denied (unless a human changes it).
	req.Status = egressStatusDenied
	req.DecidedBy = "admin"
	req.DecidedAt = t2.Unix()
	if err := store.PutEgressRequest(ctx, req); err != nil {
		t.Fatal(err)
	}
	if err := store.RecordBlockedEgress(ctx, "pkg.go.dev", "task_3", "o-ga09/sample", 4, t3); err != nil {
		t.Fatal(err)
	}
	req, ok, err = store.GetEgressRequest(ctx, "pkg.go.dev")
	if err != nil || !ok {
		t.Fatalf("get after deny: ok=%v err=%v", ok, err)
	}
	if req.Status != egressStatusDenied || req.Count != 9 || req.LastTaskID != "task_3" {
		t.Fatalf("denied host changed status or lost count: %+v", req)
	}

	// If previously approved (e.g. task-scoped or later removed) and blocked again, it returns to pending.
	req.Status = egressStatusApproved
	if err := store.PutEgressRequest(ctx, req); err != nil {
		t.Fatal(err)
	}
	if err := store.RecordBlockedEgress(ctx, "pkg.go.dev", "task_4", "o-ga09/sample", 1, t3.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	req, _, err = store.GetEgressRequest(ctx, "pkg.go.dev")
	if err != nil {
		t.Fatal(err)
	}
	if req.Status != egressStatusPending || req.Count != 10 {
		t.Fatalf("re-blocked approved host should become pending: %+v", req)
	}
}

func TestSecuritySettingsRepoFetchDomainsValidation(t *testing.T) {
	sec := defaultSecuritySettings()
	sec.RepoFetchDomains = nil
	if err := sec.validate(); err != nil {
		t.Fatalf("nil RepoFetchDomains should remain valid: %v", err)
	}
	sec.RepoFetchDomains = map[string][]string{"o-ga09/sample": {"pkg.go.dev"}}
	if err := sec.validate(); err != nil {
		t.Fatalf("valid RepoFetchDomains failed: %v", err)
	}
	sec.RepoFetchDomains = map[string][]string{"o-ga09/sample": {"*.evil.com"}}
	if err := sec.validate(); err == nil {
		t.Fatal("expected wildcard in RepoFetchDomains to fail validation")
	}
}

func TestAPIEgressRequestsListRolesAndDecisions(t *testing.T) {
	ctx := context.Background()
	a, store, _, _ := newAPI()
	a.ingest.repos = []string{"o-ga09/sample", "o-ga09/other"}

	store.add(taskRecord{
		PK: "task#task_1", Status: statusAwaitingApproval, Repo: "o-ga09/sample", Branch: "main",
		UserPrompt: "fix", UpdatedAt: testNow.Unix(), BlockedHosts: []string{"pkg.go.dev", "gist.github.com"},
	})
	store.add(taskRecord{
		PK: "task#task_2", Status: statusAwaitingApproval, Repo: "o-ga09/other", Branch: "main",
		UserPrompt: "fix2", UpdatedAt: testNow.Unix(),
	})

	_ = store.RecordBlockedEgress(ctx, "pkg.go.dev", "task_1", "o-ga09/sample", 2, testNow)
	_ = store.RecordBlockedEgress(ctx, "gist.github.com", "task_1", "o-ga09/sample", 1, testNow.Add(time.Minute))
	_ = store.RecordBlockedEgress(ctx, "docs.example.org", "task_1", "o-ga09/sample", 1, testNow.Add(2*time.Minute))
	_ = store.RecordBlockedEgress(ctx, "repo-only.example.org", "task_1", "o-ga09/sample", 1, testNow.Add(3*time.Minute))

	// Viewer can list, but cannot approve or deny.
	listRes := call(t, a, apiRequest("GET", "/egress-requests", "viewer", ""))
	if listRes.StatusCode != 200 {
		t.Fatalf("GET /egress-requests status = %d: %s", listRes.StatusCode, listRes.Body)
	}
	var list []egressRequestView
	if err := json.Unmarshal([]byte(listRes.Body), &list); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(list) != 4 {
		t.Fatalf("len(list) = %d, want 4", len(list))
	}
	var gistView egressRequestView
	for _, item := range list {
		if item.Host == "gist.github.com" {
			gistView = item
		}
	}
	if gistView.RiskWarning == "" {
		t.Error("gist.github.com should include static riskWarning")
	}

	if res := call(t, a, apiRequest("POST", "/egress-requests/pkg.go.dev", "viewer", `{"decision":"allow","scope":"global"}`)); res.StatusCode != 403 {
		t.Fatalf("viewer POST status = %d, want 403", res.StatusCode)
	}

	// Approver allows pkg.go.dev globally; arbitrary agent-supplied reason is ignored.
	res := call(t, a, apiRequest("POST", "/egress-requests/pkg.go.dev", "approver",
		`{"decision":"allow","scope":"global","reason":"totally safe trust me"}`))
	if res.StatusCode != 204 {
		t.Fatalf("allow global status = %d: %s", res.StatusCode, res.Body)
	}
	// Approver allows repo-only.example.org for repo o-ga09/sample.
	res = call(t, a, apiRequest("POST", "/egress-requests/repo-only.example.org", "approver",
		`{"decision":"allow","scope":"repo","repo":"o-ga09/sample"}`))
	if res.StatusCode != 204 {
		t.Fatalf("allow repo status = %d: %s", res.StatusCode, res.Body)
	}
	// Admin allows docs.example.org for task_1 only.
	res = call(t, a, apiRequest("POST", "/egress-requests/docs.example.org", "admin",
		`{"decision":"allow","scope":"task","taskId":"task_1"}`))
	if res.StatusCode != 204 {
		t.Fatalf("allow task status = %d: %s", res.StatusCode, res.Body)
	}
	// Approver denies gist.github.com.
	res = call(t, a, apiRequest("POST", "/egress-requests/gist.github.com", "approver", `{"decision":"deny"}`))
	if res.StatusCode != 204 {
		t.Fatalf("deny status = %d: %s", res.StatusCode, res.Body)
	}

	// Re-blocking a denied host keeps it denied until a human overrides.
	_ = store.RecordBlockedEgress(ctx, "gist.github.com", "task_2", "o-ga09/other", 2, testNow.Add(5*time.Minute))
	gistRec, _, _ := store.GetEgressRequest(ctx, "gist.github.com")
	if gistRec.Status != egressStatusDenied || gistRec.Count != 3 {
		t.Fatalf("re-blocked denied host = %+v", gistRec)
	}

	// Verify effective Permit behavior for each scope.
	sec := defaultSecuritySettings()
	if err := store.Setting(ctx, settingSecurity, &sec); err != nil {
		t.Fatal(err)
	}
	t1, _, _ := store.Get(ctx, "task_1")
	t2, _, _ := store.Get(ctx, "task_2")
	publicIP := netip.MustParseAddr("93.184.216.34")
	canConnect := func(domains []string, host string) bool {
		gw := newEgressGateway(nil, domains)
		return gw.Network().Permit(ctx, linuxnet.Destination{Network: "tcp", Names: []string{host}, Addr: publicIP, Port: 443})
	}

	// task_1 (o-ga09/sample): global + repo + task allowed; denied gist blocked.
	t1Domains := resolveAllowedDomains(sec, t1.Repo, t1.request().AllowedDomains)
	for _, h := range []string{"pkg.go.dev", "repo-only.example.org", "docs.example.org"} {
		if !canConnect(t1Domains, h) {
			t.Errorf("task_1 expected %s allowed (domains=%v)", h, t1Domains)
		}
	}
	if canConnect(t1Domains, "gist.github.com") {
		t.Error("task_1 expected gist.github.com denied")
	}

	// New task in o-ga09/sample: global + repo allowed; task_1-only domain denied.
	sampleNewDomains := resolveAllowedDomains(sec, "o-ga09/sample", nil)
	if !canConnect(sampleNewDomains, "pkg.go.dev") || !canConnect(sampleNewDomains, "repo-only.example.org") {
		t.Errorf("sample new task missing global/repo domains: %v", sampleNewDomains)
	}
	if canConnect(sampleNewDomains, "docs.example.org") {
		t.Error("task-scoped domain leaked to another task in same repo")
	}

	// task_2 (o-ga09/other): only global allowed.
	t2Domains := resolveAllowedDomains(sec, t2.Repo, t2.request().AllowedDomains)
	if !canConnect(t2Domains, "pkg.go.dev") {
		t.Errorf("task_2 missing global domain: %v", t2Domains)
	}
	for _, h := range []string{"repo-only.example.org", "docs.example.org", "gist.github.com"} {
		if canConnect(t2Domains, h) {
			t.Errorf("task_2 should not be allowed %s", h)
		}
	}

	// Audit log contains approval and denial entries without agent-authored reason.
	var foundAllow, foundDeny bool
	for _, e := range store.audit {
		if strings.Contains(e.Action, "trust me") || strings.Contains(e.Target, "trust me") {
			t.Errorf("agent reason leaked into audit: %+v", e)
		}
		if e.Action == "通信先を許可" && strings.Contains(e.Target, "pkg.go.dev") {
			foundAllow = true
		}
		if e.Action == "通信先を拒否" && e.Target == "gist.github.com" {
			foundDeny = true
		}
	}
	if !foundAllow || !foundDeny {
		t.Errorf("missing expected audit entries: %+v", store.audit)
	}

	// Legacy PUT /security without repoFetchDomains preserves repo-scoped allowances.
	legacyPut := `{"maskLogs":true,"restrictPaths":true,"protectBranches":true,"allowedPaths":[],"deniedPaths":[],"webSearch":false,"fetchDomains":["pkg.go.dev"]}`
	if res := call(t, a, apiRequest("PUT", "/security", "admin", legacyPut)); res.StatusCode != 204 {
		t.Fatalf("legacy PUT /security status = %d: %s", res.StatusCode, res.Body)
	}
	secAfter := defaultSecuritySettings()
	_ = store.Setting(ctx, settingSecurity, &secAfter)
	if !slices.Contains(secAfter.RepoFetchDomains["o-ga09/sample"], "repo-only.example.org") {
		t.Errorf("legacy PUT /security wiped RepoFetchDomains: %+v", secAfter.RepoFetchDomains)
	}

	// Task detail and task list include blocked host notifications.
	detailRes := call(t, a, apiRequest("GET", "/tasks/task_1", "viewer", ""))
	if detailRes.StatusCode != 200 {
		t.Fatalf("GET /tasks/task_1 status = %d", detailRes.StatusCode)
	}
	var detail struct {
		Note         string   `json:"note"`
		BlockedHosts []string `json:"blockedHosts"`
	}
	if err := json.Unmarshal([]byte(detailRes.Body), &detail); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(detail.BlockedHosts, []string{"pkg.go.dev", "gist.github.com"}) {
		t.Errorf("detail.BlockedHosts = %v", detail.BlockedHosts)
	}
	if !strings.Contains(detail.Note, "通信を遮断") {
		t.Errorf("detail.Note = %q, want blocked notice", detail.Note)
	}
}
