package main

import (
	"cmp"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strings"
)

const (
	egressStatusPending  = "pending"
	egressStatusApproved = "approved"
	egressStatusDenied   = "denied"

	egressScopeTask   = "task"
	egressScopeRepo   = "repo"
	egressScopeGlobal = "global"
)

// egressRequest is a DynamoDB item keyed by "egress#<host>".
// Agent-authored text is intentionally never stored or used for decisions.
type egressRequest struct {
	PK          string `dynamodbav:"pk" json:"-"`
	Host        string `dynamodbav:"host"`
	Status      string `dynamodbav:"status"`
	FirstTaskID string `dynamodbav:"first_task_id"`
	FirstRepo   string `dynamodbav:"first_repo,omitempty"`
	LastTaskID  string `dynamodbav:"last_task_id,omitempty"`
	LastRepo    string `dynamodbav:"last_repo,omitempty"`
	Count       int    `dynamodbav:"count"`
	FirstSeenAt int64  `dynamodbav:"first_seen_at"`
	LastSeenAt  int64  `dynamodbav:"last_seen_at"`
	Scope       string `dynamodbav:"scope,omitempty"`
	ScopeTarget string `dynamodbav:"scope_target,omitempty"`
	DecidedBy   string `dynamodbav:"decided_by,omitempty"`
	DecidedAt   int64  `dynamodbav:"decided_at,omitempty"`
}

// egressRequestView is the API response shape for GET /egress-requests.
type egressRequestView struct {
	Host        string  `json:"host"`
	Status      string  `json:"status"`
	FirstTaskID string  `json:"firstTaskId"`
	FirstRepo   string  `json:"firstRepo"`
	LastTaskID  string  `json:"lastTaskId"`
	LastRepo    string  `json:"lastRepo"`
	Count       int     `json:"count"`
	FirstSeenAt string  `json:"firstSeenAt"`
	LastSeenAt  string  `json:"lastSeenAt"`
	Scope       string  `json:"scope"`
	ScopeTarget string  `json:"scopeTarget"`
	DecidedBy   string  `json:"decidedBy"`
	DecidedAt   *string `json:"decidedAt"`
	RiskWarning string  `json:"riskWarning"`
}

func (r egressRequest) view() egressRequestView {
	v := egressRequestView{
		Host:        r.Host,
		Status:      r.Status,
		FirstTaskID: r.FirstTaskID,
		FirstRepo:   r.FirstRepo,
		LastTaskID:  cmp.Or(r.LastTaskID, r.FirstTaskID),
		LastRepo:    cmp.Or(r.LastRepo, r.FirstRepo),
		Count:       r.Count,
		FirstSeenAt: isoTime(r.FirstSeenAt),
		LastSeenAt:  isoTime(r.LastSeenAt),
		Scope:       r.Scope,
		ScopeTarget: r.ScopeTarget,
		DecidedBy:   r.DecidedBy,
		RiskWarning: egressHostRisk(r.Host),
	}
	if r.DecidedAt > 0 {
		s := isoTime(r.DecidedAt)
		v.DecidedAt = &s
	}
	return v
}

var (
	// Public paste/snippet/file-sharing or ephemeral tunnel endpoints where
	// anyone can host a writable dropbox.
	riskyDropExact = []string{
		"gist.github.com",
		"pastebin.com",
		"hastebin.com",
		"dpaste.org",
		"ix.io",
		"0x0.st",
		"transfer.sh",
		"file.io",
		"webhook.site",
		"requestbin.com",
		"pipedream.net",
		"ngrok.io",
		"ngrok-free.app",
	}
	riskyDropSuffix = []string{
		".pastebin.com",
		".webhook.site",
		".pipedream.net",
		".ngrok.io",
		".ngrok-free.app",
		".trycloudflare.com",
	}
	// Shared cloud object storage endpoints that may address external writable buckets.
	riskyStorageExact = []string{
		"s3.amazonaws.com",
		"storage.googleapis.com",
	}
	riskyStorageSuffix = []string{
		".s3.amazonaws.com",
		".s3-website.amazonaws.com",
		".storage.googleapis.com",
		".blob.core.windows.net",
		".r2.dev",
		".r2.cloudflarestorage.com",
	}
	// Multi-tenant hosting/webhook endpoints that can accept external posts.
	riskyExfilExact = []string{
		"raw.githubusercontent.com",
		"api.github.com",
		"hooks.slack.com",
		"discord.com",
		"discordapp.com",
	}
)

// isAmazonS3RegionalHost matches s3.<region>.amazonaws.com and <bucket>.s3.<region>.amazonaws.com.
func isAmazonS3RegionalHost(h string) bool {
	prefix, ok := strings.CutSuffix(h, ".amazonaws.com")
	if !ok {
		return false
	}
	parts := strings.Split(prefix, ".")
	// Either ["s3", "<region>"] or [..., "s3", "<region>"].
	if len(parts) < 2 {
		return false
	}
	return parts[len(parts)-2] == "s3" || strings.HasPrefix(parts[len(parts)-2], "s3-")
}

// egressHostRisk returns a static human-readable warning derived solely from
// the hostname. An empty string means no static warning applies.
func egressHostRisk(host string) string {
	h := normalizeHost(host)
	if h == "" {
		return ""
	}
	if slices.Contains(riskyDropExact, h) || hasAnySuffix(h, riskyDropSuffix) {
		return "誰でも書き込み・公開できる共有サービスまたは一時エンドポイントです。データ持ち出し経路になりうるため慎重に判断してください。"
	}
	if slices.Contains(riskyStorageExact, h) || hasAnySuffix(h, riskyStorageSuffix) || isAmazonS3RegionalHost(h) {
		return "汎用クラウドストレージです。外部の書き込み可能なバケットへデータを送信できるため、必要最小限の範囲での許可を検討してください。"
	}
	if slices.Contains(riskyExfilExact, h) {
		return "外部へのデータ送信・公開に使われうるサービスです。許可範囲を限定することを検討してください。"
	}
	return ""
}

func hasAnySuffix(s string, suffixes []string) bool {
	for _, suf := range suffixes {
		if strings.HasSuffix(s, suf) {
			return true
		}
	}
	return false
}

// resolveAllowedDomains merges global, repository-scoped, and task-scoped
// allowlists in deterministic order, deduplicated and normalized.
func resolveAllowedDomains(sec securitySettings, repo string, taskDomains []string) []string {
	seen := map[string]bool{}
	var out []string
	add := func(list []string) {
		for _, raw := range list {
			h := normalizeHost(raw)
			if h == "" || !domainName.MatchString(h) || seen[h] {
				continue
			}
			seen[h] = true
			out = append(out, h)
		}
	}
	add(goModuleHosts)
	add(sec.FetchDomains)
	if repo != "" && sec.RepoFetchDomains != nil {
		add(sec.RepoFetchDomains[repo])
	}
	add(taskDomains)
	return out
}

func appendUniqueDomain(list []string, host string) []string {
	h := normalizeHost(host)
	if h == "" {
		return list
	}
	out := make([]string, 0, len(list)+1)
	for _, item := range list {
		n := normalizeHost(item)
		if n != "" && !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	if !slices.Contains(out, h) {
		out = append(out, h)
	}
	return out
}

func egressStatusRank(status string) int {
	switch status {
	case egressStatusPending:
		return 0
	case egressStatusApproved:
		return 1
	case egressStatusDenied:
		return 2
	default:
		return 3
	}
}

func (a *api) egressRequests(ctx context.Context) (httpResponse, error) {
	reqs, err := a.store.ListEgressRequests(ctx)
	if err != nil {
		return httpResponse{}, err
	}
	slices.SortFunc(reqs, func(x, y egressRequest) int {
		if c := cmp.Compare(egressStatusRank(x.Status), egressStatusRank(y.Status)); c != 0 {
			return c
		}
		if c := cmp.Compare(y.LastSeenAt, x.LastSeenAt); c != 0 {
			return c
		}
		return cmp.Compare(x.Host, y.Host)
	})
	out := make([]egressRequestView, 0, len(reqs))
	for _, r := range reqs {
		out = append(out, r.view())
	}
	return respondJSON(out)
}

func (a *api) decideEgressRequest(ctx context.Context, c caller, rawHost string, body []byte) error {
	unescaped, err := url.PathUnescape(rawHost)
	if err != nil {
		return failure(http.StatusBadRequest, "ホスト名が正しくありません")
	}
	host := normalizeHost(unescaped)
	if host == "" || len(host) > 253 || !domainName.MatchString(host) {
		return failure(http.StatusBadRequest, "ホスト名が正しくありません")
	}
	var in struct {
		Decision string `json:"decision"`
		Scope    string `json:"scope"`
		TaskID   string `json:"taskId"`
		Repo     string `json:"repo"`
	}
	if err := json.Unmarshal(body, &in); err != nil {
		return failure(http.StatusBadRequest, "入力の形式が正しくありません")
	}
	if in.Decision != "allow" && in.Decision != "deny" {
		return failure(http.StatusBadRequest, "判定の値が正しくありません")
	}
	req, ok, err := a.store.GetEgressRequest(ctx, host)
	if err != nil {
		return err
	}
	if !ok {
		return failure(http.StatusNotFound, "申請が見つかりません")
	}

	now := a.ingest.now().Unix()
	if in.Decision == "deny" {
		req.Status = egressStatusDenied
		req.Scope = ""
		req.ScopeTarget = ""
		req.DecidedBy = c.name
		req.DecidedAt = now
		if err := a.store.PutEgressRequest(ctx, req); err != nil {
			return err
		}
		return a.audit(ctx, c, "通信先を拒否", host)
	}

	var scopeTarget, auditTarget string
	switch in.Scope {
	case egressScopeGlobal:
		sec := defaultSecuritySettings()
		if err := a.store.Setting(ctx, settingSecurity, &sec); err != nil {
			return err
		}
		sec.FetchDomains = appendUniqueDomain(sec.FetchDomains, host)
		if err := sec.validate(); err != nil {
			return failure(http.StatusBadRequest, "許可ドメインの上限を超えています")
		}
		if err := a.store.PutSetting(ctx, settingSecurity, sec); err != nil {
			return err
		}
		auditTarget = host + " (すべて)"

	case egressScopeRepo:
		targetRepo := cmp.Or(strings.TrimSpace(in.Repo), req.LastRepo, req.FirstRepo)
		if !slices.Contains(a.ingest.repos, targetRepo) {
			return failure(http.StatusBadRequest, "対象外のリポジトリです")
		}
		sec := defaultSecuritySettings()
		if err := a.store.Setting(ctx, settingSecurity, &sec); err != nil {
			return err
		}
		if sec.RepoFetchDomains == nil {
			sec.RepoFetchDomains = map[string][]string{}
		}
		sec.RepoFetchDomains[targetRepo] = appendUniqueDomain(sec.RepoFetchDomains[targetRepo], host)
		if err := sec.validate(); err != nil {
			return failure(http.StatusBadRequest, "許可ドメインの上限を超えています")
		}
		if err := a.store.PutSetting(ctx, settingSecurity, sec); err != nil {
			return err
		}
		scopeTarget = targetRepo
		auditTarget = host + " (リポジトリ: " + targetRepo + ")"

	case egressScopeTask:
		targetTask := cmp.Or(strings.TrimSpace(in.TaskID), req.LastTaskID, req.FirstTaskID)
		if targetTask == "" {
			return failure(http.StatusBadRequest, "対象タスクが指定されていません")
		}
		updated, err := a.store.AddTaskAllowedDomain(ctx, targetTask, host)
		if err != nil {
			return err
		}
		if !updated {
			return failure(http.StatusNotFound, "タスクが見つかりません")
		}
		scopeTarget = targetTask
		auditTarget = host + " (タスク #" + strings.TrimPrefix(targetTask, "task_") + ")"

	default:
		return failure(http.StatusBadRequest, "許可範囲が正しくありません")
	}

	req.Status = egressStatusApproved
	req.Scope = in.Scope
	req.ScopeTarget = scopeTarget
	req.DecidedBy = c.name
	req.DecidedAt = now
	if err := a.store.PutEgressRequest(ctx, req); err != nil {
		return err
	}
	return a.audit(ctx, c, "通信先を許可", auditTarget)
}
