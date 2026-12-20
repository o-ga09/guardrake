package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"math"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	// patchLimit is the largest patch the web UI shows. A larger one cannot be
	// reviewed there, so it cannot be approved there.
	patchLimit = 1 << 20
	logLines   = 1000
	perPage    = 8

	roleAdmin    = "admin"
	roleApprover = "approver"
	roleViewer   = "viewer"
)

type apiConfig struct {
	region        string
	model         string
	modelLocation string
	guestImage    string
	githubAppID   string
}

// api answers the web UI. API Gateway has verified the token of the user. It
// holds no credential of a repository.
type api struct {
	// ingest creates tasks in the same way as the webhooks do.
	ingest *ingest
	store  appStore
	blobs  blobs
	config apiConfig
	tokens secretStore
	// startLogin runs the function that logs in to Claude.
	startLogin func(ctx context.Context, e loginEvent) error
}

type caller struct {
	name string
	role string
}

// apiError is a failure the user is told about.
type apiError struct {
	code    int
	message string
}

func (e apiError) Error() string { return e.message }

func failure(code int, message string) error { return apiError{code, message} }

// callerOf reads the claims of the access token.
func callerOf(req httpEvent) (caller, bool) {
	a := req.RequestContext.Authorizer
	if a == nil || a.JWT == nil || a.JWT.Claims["username"] == "" {
		return caller{}, false
	}
	c := caller{name: a.JWT.Claims["username"]}
	// API Gateway writes a list as "[a b]".
	groups := strings.Fields(strings.Trim(a.JWT.Claims["cognito:groups"], "[]"))
	for _, role := range []string{roleAdmin, roleApprover, roleViewer} {
		if slices.Contains(groups, role) {
			c.role = role
			break
		}
	}
	return c, true
}

func (a *api) handle(ctx context.Context, req httpEvent) (httpResponse, error) {
	c, ok := callerOf(req)
	if !ok {
		return reply(http.StatusUnauthorized, "サインインしてください"), nil
	}
	// A user of an identity provider is made by signing in, so the group is what
	// lets one in.
	if c.role == "" {
		return reply(http.StatusForbidden, "権限がありません。管理者にグループへの追加を依頼してください"), nil
	}
	body := []byte(req.Body)
	if req.IsBase64Encoded {
		var err error
		if body, err = base64.StdEncoding.DecodeString(req.Body); err != nil {
			return reply(http.StatusBadRequest, "bad body"), nil
		}
	}
	res, err := a.route(ctx, c, req, body)
	var told apiError
	switch {
	case errors.As(err, &told):
		return reply(told.code, told.message), nil
	case err != nil:
		slog.Error("request", "path", req.RawPath, "error", err)
		return reply(http.StatusInternalServerError, "処理に失敗しました"), nil
	}
	return res, nil
}

func respondJSON(v any) (httpResponse, error) {
	data, err := json.Marshal(v)
	return httpResponse{
		StatusCode: http.StatusOK, Body: string(data),
		Headers: map[string]string{"content-type": "application/json", "cache-control": "no-store"},
	}, err
}

var done = httpResponse{StatusCode: http.StatusNoContent}

func (a *api) route(ctx context.Context, c caller, req httpEvent, body []byte) (httpResponse, error) {
	method := req.RequestContext.HTTP.Method
	parts := strings.Split(strings.Trim(req.RawPath, "/"), "/")
	approves := c.role == roleAdmin || c.role == roleApprover
	forbidden := failure(http.StatusForbidden, "この操作の権限がありません")

	switch {
	case method == http.MethodGet && len(parts) == 2 && parts[0] == "tasks":
		return a.detail(ctx, parts[1])
	case method == http.MethodPost && req.RawPath == "/tasks":
		if !approves {
			return httpResponse{}, forbidden
		}
		return a.create(ctx, c, req.RequestContext.RequestID, body)
	case method == http.MethodPost && len(parts) == 3 && parts[0] == "tasks":
		if !approves {
			return httpResponse{}, forbidden
		}
		return done, a.act(ctx, c, req.RequestContext.RequestID, parts[1], parts[2], body)
	case method == http.MethodPost && len(parts) == 2 && parts[0] == "egress-requests":
		if !approves {
			return httpResponse{}, forbidden
		}
		return done, a.decideEgressRequest(ctx, c, parts[1], body)
	case method == http.MethodPost && len(parts) == 2 && parts[0] == "claude":
		// The login is of the one account the whole service works with.
		if c.role != roleAdmin {
			return httpResponse{}, forbidden
		}
		return a.claudeAction(ctx, c, parts[1], body)
	case method == http.MethodPut && len(parts) == 2 && parts[0] == "triggers":
		if c.role != roleAdmin {
			return httpResponse{}, forbidden
		}
		return done, a.setTrigger(ctx, c, parts[1], body)
	case method == http.MethodPut:
		if c.role != roleAdmin {
			return httpResponse{}, forbidden
		}
		return done, a.save(ctx, c, req.RawPath, body)
	case method != http.MethodGet:
	case req.RawPath == "/tasks":
		return a.list(ctx, req.QueryStringParameters)
	case req.RawPath == "/session":
		return a.session(ctx, c)
	case req.RawPath == "/dashboard":
		return a.dashboard(ctx)
	case req.RawPath == "/sandbox":
		return a.sandbox(ctx)
	case req.RawPath == "/security":
		return a.security(ctx)
	case req.RawPath == "/settings":
		return a.settings(ctx, c)
	case req.RawPath == "/claude":
		return a.claudeAccount(ctx)
	case req.RawPath == "/integrations":
		return a.integrations(ctx)
	case req.RawPath == "/triggers":
		return a.triggers(ctx)
	case req.RawPath == "/artifacts":
		return a.artifacts(ctx)
	case req.RawPath == "/autofix":
		return a.autofix(ctx)
	case req.RawPath == "/egress-requests":
		return a.egressRequests(ctx)
	}
	return httpResponse{}, failure(http.StatusNotFound, "見つかりません")
}

// tasks returns every task, the newest first.
func (a *api) tasks(ctx context.Context) ([]taskRecord, error) {
	tasks, err := a.store.List(ctx)
	number := func(t taskRecord) int { n, _ := strconv.Atoi(t.number()); return n }
	slices.SortFunc(tasks, func(x, y taskRecord) int { return cmp.Compare(number(y), number(x)) })
	return tasks, err
}

func isoTime(unix int64) string { return time.Unix(unix, 0).UTC().Format(time.RFC3339) }

type taskSummary struct {
	ID              string `json:"id"`
	Title           string `json:"title"`
	Note            string `json:"note"`
	Repo            string `json:"repo"`
	Branch          string `json:"branch"`
	Status          string `json:"status"`
	Agent           string `json:"agent"`
	DurationSeconds *int   `json:"durationSeconds"`
	UpdatedAt       string `json:"updatedAt"`
}

func (a *api) summary(t taskRecord) taskSummary {
	s := taskSummary{
		ID: t.id(), Title: t.title(), Repo: t.Repo, Branch: t.Branch, Status: t.Status,
		Agent: a.config.model, UpdatedAt: isoTime(t.UpdatedAt),
	}
	switch t.Status {
	case statusAwaitingApproval:
		s.Note = "承認を待っています"
	case statusApproved:
		s.Note = "PR を作成しています"
	case statusCompleted:
		s.Note = "PR #" + strconv.Itoa(t.PRNumber)
	case statusFailed:
		s.Note = "失敗しました"
	case statusDiscarded:
		s.Note = "破棄しました"
	case statusExpired:
		s.Note = "承認の期限が切れました"
	}
	if len(t.BlockedHosts) > 0 {
		if s.Note != "" {
			s.Note += " ・ 通信を遮断"
		} else {
			s.Note = "通信を遮断"
		}
	}
	if t.DurationSeconds > 0 {
		s.DurationSeconds = &t.DurationSeconds
	}
	return s
}

type outcomes struct {
	runs, failures       int
	successRate, average *float64
}

func count(tasks []taskRecord) outcomes {
	var o outcomes
	var seconds, timed int
	for _, t := range tasks {
		if t.Status == statusCompleted || t.Status == statusFailed {
			o.runs++
			if t.Status == statusFailed {
				o.failures++
			}
		}
		if t.DurationSeconds > 0 {
			seconds, timed = seconds+t.DurationSeconds, timed+1
		}
	}
	if o.runs > 0 {
		rate := float64(o.runs-o.failures) / float64(o.runs)
		o.successRate = &rate
	}
	if timed > 0 {
		average := math.Round(float64(seconds) / float64(timed))
		o.average = &average
	}
	return o
}

func (a *api) list(ctx context.Context, query map[string]string) (httpResponse, error) {
	tasks, err := a.tasks(ctx)
	if err != nil {
		return httpResponse{}, err
	}
	status, repo := query["status"], query["repo"]
	q := strings.ToLower(strings.TrimSpace(query["q"]))
	var matched []taskRecord
	awaiting := 0
	for _, t := range tasks {
		if t.Status == statusAwaitingApproval {
			awaiting++
		}
		// The tab of running tasks holds the ones waiting to run too.
		if status != "" && t.Status != status && !(status == statusRunning && (t.Status == statusQueued || t.Status == statusApproved)) {
			continue
		}
		if repo != "" && t.Repo != repo {
			continue
		}
		text := strings.ToLower(strings.Join([]string{t.id(), "#" + t.number(), t.title(), t.Repo}, " "))
		if strings.Contains(text, q) {
			matched = append(matched, t)
		}
	}
	page, _ := strconv.Atoi(query["page"])
	page = min(max(page, 1), max((len(matched)+perPage-1)/perPage, 1))
	items := []taskSummary{}
	for _, t := range matched[min((page-1)*perPage, len(matched)):min(page*perPage, len(matched))] {
		items = append(items, a.summary(t))
	}
	o := count(tasks)
	return respondJSON(map[string]any{
		"items": items, "total": len(matched), "page": page, "perPage": perPage,
		"stats": map[string]any{"awaiting": awaiting, "successRate": o.successRate, "averageSeconds": o.average},
	})
}

func active(status string) bool {
	return status == statusQueued || status == statusRunning || status == statusAwaitingApproval || status == statusApproved
}

func (a *api) dashboard(ctx context.Context) (httpResponse, error) {
	tasks, err := a.tasks(ctx)
	if err != nil {
		return httpResponse{}, err
	}
	var current *string
	awaiting := []map[string]string{}
	for _, t := range tasks {
		if current == nil && active(t.Status) {
			id := t.id()
			current = &id
		}
		if t.Status == statusAwaitingApproval {
			awaiting = append(awaiting, map[string]string{"id": t.id(), "repo": t.Repo})
		}
	}
	o := count(tasks)
	today := a.ingest.now().UTC().Format("2006-01-02")
	du, err := a.store.DailyUsage(ctx, today)
	if err != nil {
		return httpResponse{}, err
	}
	var llmCostUsd *float64
	if du.CostMicrosUSD > 0 || (du.TotalTokens > 0 && du.CostUnknown == 0) {
		v := math.Round(float64(du.CostMicrosUSD)/10_000) / 100
		llmCostUsd = &v
	}
	return respondJSON(map[string]any{
		"activeTaskId": current, "awaiting": awaiting, "successRate": o.successRate,
		"runs": o.runs, "failures": o.failures, "averageSeconds": o.average,
		"llmCostUsd": llmCostUsd,
	})
}

func (a *api) session(ctx context.Context, c caller) (httpResponse, error) {
	tasks, err := a.tasks(ctx)
	if err != nil {
		return httpResponse{}, err
	}
	running := 0
	for _, t := range tasks {
		if t.Status == statusRunning {
			running++
		}
	}
	repositories := []map[string]string{}
	for _, name := range a.ingest.repos {
		repositories = append(repositories, map[string]string{"name": name})
	}
	initials := []rune(strings.ToUpper(c.name))
	return respondJSON(map[string]any{
		"user":   map[string]string{"name": c.name, "initials": string(initials[:min(2, len(initials))])},
		"region": a.config.region, "sandboxImage": "goccy/go-linux", "model": a.config.model,
		"slackChannel": "", "runningSandboxes": running, "repositories": repositories,
	})
}

// blob returns a file of a task, and nothing for one that has expired.
func (a *api) blob(ctx context.Context, key string) ([]byte, error) {
	data, err := read(ctx, a.blobs, key)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return data, err
}

type fileDiff struct {
	File  string   `json:"file"`
	Lines []string `json:"lines"`
}

type fileChange struct {
	Path    string `json:"path"`
	Added   int    `json:"added"`
	Removed int    `json:"removed"`
}

// parsePatch splits the output of git diff into the files it changes.
func parsePatch(patch []byte) ([]fileDiff, []fileChange) {
	diffs, files := []fileDiff{}, []fileChange{}
	inHunk := false
	for _, line := range strings.Split(strings.TrimSuffix(string(patch), "\n"), "\n") {
		if header, ok := strings.CutPrefix(line, "diff --git "); ok {
			// Without renames both names are the same: "a/x b/x".
			name := header
			if i := strings.LastIndex(header, " b/"); i >= 0 {
				name = header[i+3:]
			}
			diffs = append(diffs, fileDiff{File: name, Lines: []string{}})
			files = append(files, fileChange{Path: name})
			inHunk = false
			continue
		}
		if len(diffs) == 0 {
			continue
		}
		d, f := &diffs[len(diffs)-1], &files[len(files)-1]
		inHunk = inHunk || strings.HasPrefix(line, "@@")
		switch {
		case !inHunk:
			// The names are in the title; a change of mode is not.
			if strings.HasPrefix(line, "index ") || strings.HasPrefix(line, "--- ") || strings.HasPrefix(line, "+++ ") {
				continue
			}
		case strings.HasPrefix(line, "+"):
			f.Added++
		case strings.HasPrefix(line, "-"):
			f.Removed++
		}
		d.Lines = append(d.Lines, line)
	}
	return diffs, files
}

var secretPattern = regexp.MustCompile(`gh[pousr]_[A-Za-z0-9]{16,}|github_pat_[A-Za-z0-9_]{20,}|AKIA[0-9A-Z]{16}|sk-ant-[A-Za-z0-9_-]{20,}|xox[abprs]-[A-Za-z0-9-]{10,}|AIza[0-9A-Za-z_-]{30,}|ya29\.[0-9A-Za-z_-]+|(?i:bearer) [A-Za-z0-9._~+/-]{16,}=*|-----BEGIN [A-Z ]*PRIVATE KEY-----`)

type logLine struct {
	Time string `json:"time"`
	Tag  string `json:"tag"`
	Text string `json:"text"`
}

var slogLine = regexp.MustCompile(`^time=\S+T(\d\d:\d\d:\d\d)\S* level=\S+ msg=(.*)$`)

// parseLog tells the calls of the model's tools from the output of commands.
func parseLog(log []byte, mask bool) []logLine {
	lines := []logLine{}
	all := strings.Split(strings.TrimRight(string(log), "\n"), "\n")
	for _, text := range all[max(len(all)-logLines, 0):] {
		if text == "" {
			continue
		}
		if mask {
			text = secretPattern.ReplaceAllString(text, "***")
		}
		if m := slogLine.FindStringSubmatch(text); m != nil {
			lines = append(lines, logLine{Time: m[1], Tag: "LLM", Text: m[2]})
			continue
		}
		lines = append(lines, logLine{Tag: "SANDBOX", Text: text})
	}
	return lines
}

var testResult = regexp.MustCompile(`(?m)^\s*--- (PASS|FAIL): (\S+)|^(ok|FAIL)[ \t]+(\S+)`)

// parseTests reads the results of go test: tests by name where it names them,
// and packages.
func parseTests(log []byte) []map[string]string {
	names, results := []string{}, map[string]string{}
	for _, m := range testResult.FindAllStringSubmatch(string(log), -1) {
		verdict, name := m[1]+m[3], m[2]+m[4]
		if _, seen := results[name]; !seen {
			names = append(names, name)
		}
		// The last run is the one that counts.
		results[name] = "passed"
		if verdict == "FAIL" {
			results[name] = "failed"
		}
	}
	out := []map[string]string{}
	for _, name := range names {
		out = append(out, map[string]string{"name": name, "result": results[name]})
	}
	return out
}

func (a *api) find(ctx context.Context, id string) (taskRecord, error) {
	task, ok, err := a.store.Get(ctx, id)
	if err == nil && !ok {
		err = failure(http.StatusNotFound, "タスクが見つかりません")
	}
	return task, err
}

func (a *api) detail(ctx context.Context, id string) (httpResponse, error) {
	t, err := a.find(ctx, id)
	if err != nil {
		return httpResponse{}, err
	}
	prefix := "artifacts/" + t.id() + "/"
	log, err := a.blob(ctx, prefix+"test.log")
	if err != nil {
		return httpResponse{}, err
	}
	var patch []byte
	// A discarded patch is shown no longer.
	if t.Status != statusDiscarded && t.PatchSHA256 != "" {
		if patch, err = a.blob(ctx, prefix+"patch.diff"); err != nil {
			return httpResponse{}, err
		}
	}
	security := defaultSecuritySettings()
	if err := a.store.Setting(ctx, settingSecurity, &security); err != nil {
		return httpResponse{}, err
	}

	var notice, failed, approval, pr, origin, workBranch, shown any
	diffs, files := []fileDiff{}, []fileChange{}
	switch {
	case len(patch) > patchLimit:
		notice = "差分が大きすぎて表示できないため、承認できません。"
	case len(patch) > 0:
		diffs, files = parsePatch(patch)
		shown = digest(patch)
	case t.Status == statusAwaitingApproval:
		notice = "保持期間を過ぎたため、差分は削除されました。"
	case t.Status == statusExpired:
		notice = "保持期間を過ぎたため、承認の期限が切れました。再試行してください。"
	}
	if t.Status == statusAwaitingApproval && t.Reason != "" {
		notice = "PR を作成できませんでした。" + t.Reason
	}
	tests := parseTests(log)
	if t.Status == statusFailed {
		names := []string{}
		for _, test := range tests {
			if test["result"] == "failed" {
				names = append(names, test["name"])
			}
		}
		cause := t.Reason
		if security.MaskLogs {
			cause = secretPattern.ReplaceAllString(cause, "***")
		}
		failed = map[string]any{"tests": names, "cause": cause}
	}
	if t.ApprovedBy != "" {
		approval = map[string]string{"by": t.ApprovedBy, "at": isoTime(t.ApprovedAt)}
	}
	if t.PRNumber > 0 {
		pr = map[string]any{"number": t.PRNumber, "url": t.PRURL, "title": t.title()}
		workBranch = "agent/task-" + t.number()
	}
	switch {
	case t.Origin != "":
		origin = t.Origin
	case t.IssueNumber > 0:
		origin = "GitHub Issue #" + strconv.Itoa(t.IssueNumber)
	}
	messages := []map[string]string{}
	for _, m := range t.Messages {
		messages = append(messages, map[string]string{"text": m.Text, "at": isoTime(m.At)})
	}
	changes := []string{}
	if t.Summary != "" {
		changes = strings.Split(strings.TrimSpace(t.Summary), "\n")
	}
	blockedHosts := slices.Clone(t.BlockedHosts)
	if len(blockedHosts) == 0 {
		if rawEgress, err := a.blob(ctx, prefix+"egress.json"); err == nil && len(rawEgress) > 0 {
			var entries []egressEntry
			if json.Unmarshal(rawEgress, &entries) == nil {
				blockedHosts = blockedHostsOf(entries)
			}
		}
	}
	if blockedHosts == nil {
		blockedHosts = []string{}
	}
	var cpu, memory any

	out := map[string]any{
		"prompt": t.UserPrompt, "origin": origin, "requestedAt": isoTime(t.CreatedAt),
		"workBranch": workBranch, "slackNotify": t.SlackNotify, "steps": progressSteps(t.Status, len(bytes.TrimSpace(log)) > 0, hasFailedTest(tests)),
		"logs": parseLog(log, security.MaskLogs), "changes": changes, "diffs": diffs, "files": files,
		"tests": tests, "failure": failed, "approval": approval, "pullRequest": pr, "messages": messages,
		"notice": notice, "patchSha256": shown, "blockedHosts": blockedHosts,
		"sandbox": map[string]any{"id": "vm-" + t.number(), "cpuPercent": cpu, "memoryMiB": memory, "memoryLimitMiB": guestMemory >> 20},
	}
	summary, err := json.Marshal(a.summary(t))
	if err != nil {
		return httpResponse{}, err
	}
	if err := json.Unmarshal(summary, &out); err != nil {
		return httpResponse{}, err
	}
	return respondJSON(out)
}

func (a *api) create(ctx context.Context, c caller, requestID string, body []byte) (httpResponse, error) {
	var in struct {
		Repo           string `json:"repo"`
		Branch         string `json:"branch"`
		Prompt         string `json:"prompt"`
		Title          string `json:"title"`
		Origin         string `json:"origin"`
		RunTests       bool   `json:"run_tests"`
		SlackNotify    bool   `json:"slack_notify"`
		TimeoutMinutes int    `json:"timeout_minutes"`
		Permission     string `json:"permission"`
	}
	bad := func(message string) (httpResponse, error) {
		return httpResponse{}, failure(http.StatusBadRequest, message)
	}
	if err := json.Unmarshal(body, &in); err != nil || strings.TrimSpace(in.Prompt) == "" {
		return bad("指示を入力してください")
	}
	if len(in.Prompt) > 40_000 || len(in.Title) > 400 || len(in.Origin) > 1200 {
		return bad("入力が長すぎます")
	}
	if in.Permission != "" && !validPermission(in.Permission) {
		return bad("権限レベルが正しくありません")
	}
	in.Branch = cmp.Or(in.Branch, "main")
	if !slices.Contains(a.ingest.repos, in.Repo) || !validBranch(in.Branch) {
		return bad("対象外のリポジトリかブランチです")
	}
	if in.TimeoutMinutes == 0 {
		settings := defaultSandboxSettings(a.config.guestImage)
		if err := a.store.Setting(ctx, settingSandbox, &settings); err != nil {
			return httpResponse{}, err
		}
		in.TimeoutMinutes = settings.TimeoutMinutes
	}
	on, err := triggerEnabled(ctx, a.store, "web")
	if err != nil {
		return httpResponse{}, err
	}
	if !on {
		return httpResponse{}, failure(http.StatusConflict, "Web チャットのトリガーが無効です")
	}
	res, err := a.ingest.accept(ctx, "web:"+requestID, Request{
		SourceChannel:  "web",
		SourceMetadata: SourceMetadata{Repo: in.Repo, Branch: in.Branch},
		UserPrompt:     in.Prompt, TimeoutMinutes: in.TimeoutMinutes,
		Title: in.Title, Origin: in.Origin, AddTests: in.RunTests, SlackNotify: in.SlackNotify,
		Requester: c.name, Permission: cmp.Or(in.Permission, permissionAsk),
	})
	if err != nil || res.StatusCode != http.StatusAccepted {
		return res, err
	}
	return res, a.audit(ctx, c, "タスクを開始", "#"+strings.TrimPrefix(res.Body, "task_"))
}

func (a *api) audit(ctx context.Context, c caller, action, target string) error {
	return a.store.Audit(ctx, auditEntry{Action: action, Target: target, Actor: c.name, Result: "done"})
}

var errState = failure(http.StatusConflict, "今の状態ではこの操作はできません")

// update changes a task that is in one of the states, or fails the request.
func (a *api) update(ctx context.Context, id string, from []string, set map[string]any) error {
	ok, err := a.store.Update(ctx, id, from, set)
	if err == nil && !ok {
		err = errState
	}
	return err
}

func (a *api) act(ctx context.Context, c caller, requestID, id, action string, body []byte) error {
	t, err := a.find(ctx, id)
	if err != nil {
		return err
	}
	target := "#" + t.number()
	again := []string{statusAwaitingApproval, statusFailed, statusExpired}
	switch action {
	case "approve":
		return a.approve(ctx, c, t, body)
	case "discard":
		return a.discard(ctx, c, t, target)
	case "retry":
		if !slices.Contains(again, t.Status) {
			return errState
		}
		return a.revise(ctx, c, requestID, t, map[string]any{}, "再試行を依頼")
	case "messages":
		var in struct {
			Text       string `json:"text"`
			Permission string `json:"permission"`
		}
		if err := json.Unmarshal(body, &in); err != nil || strings.TrimSpace(in.Text) == "" || len(in.Text) > 40_000 {
			return failure(http.StatusBadRequest, "メッセージを入力してください")
		}
		if in.Permission != "" && !validPermission(in.Permission) {
			return failure(http.StatusBadRequest, "権限レベルが正しくありません")
		}
		if !slices.Contains(again, t.Status) {
			return errState
		}
		t.Messages = append(t.Messages, taskMessage{Text: strings.TrimSpace(in.Text), At: a.ingest.now().Unix()})
		set := map[string]any{"messages": t.Messages}
		if in.Permission != "" {
			set["permission"] = in.Permission
		}
		return a.revise(ctx, c, requestID, t, set, "修正を依頼")
	}
	return failure(http.StatusNotFound, "見つかりません")
}

func (a *api) discard(ctx context.Context, c caller, t taskRecord, target string) error {
	set := map[string]any{
		"status": statusDiscarded, "reason": "", "wait_token": nil, "wait_kind": nil,
	}
	if t.AutofixStatus == autofixStatusAwaitingApproval || t.AutofixStatus == autofixStatusFixing {
		set["autofix_status"] = autofixStatusDiscarded
	}
	switch t.Status {
	case statusAwaitingApproval:
		if t.WaitKind != waitKindApproval || t.WaitToken == "" {
			return errState
		}
		if err := a.update(ctx, t.id(), []string{statusAwaitingApproval}, set); err != nil {
			return err
		}
		if err := a.ingest.flow.Resume(ctx, t.WaitToken, map[string]string{"action": "discard"}); err != nil {
			rollback := map[string]any{
				"status": statusAwaitingApproval, "reason": t.Reason, "wait_token": t.WaitToken, "wait_kind": t.WaitKind,
			}
			if _, ok := set["autofix_status"]; ok {
				rollback["autofix_status"] = t.AutofixStatus
			}
			_, undo := a.store.Update(ctx, t.id(), []string{statusDiscarded}, rollback)
			if errors.Is(err, errStaleToken) {
				if undo != nil {
					return undo
				}
				return errState
			}
			return errors.Join(err, undo)
		}
		return a.audit(ctx, c, "タスクを破棄", target)
	case statusFailed, statusExpired:
		if err := a.update(ctx, t.id(), []string{t.Status}, set); err != nil {
			return err
		}
		return a.audit(ctx, c, "タスクを破棄", target)
	default:
		return errState
	}
}

// revise resumes an awaiting execution on the revise path, or starts a new
// execution when the task has already ended in failed or expired.
func (a *api) revise(ctx context.Context, c caller, requestID string, t taskRecord, set map[string]any, action string) error {
	origMessages := t.Messages
	if _, hasMessages := set["messages"]; hasMessages && len(origMessages) > 0 {
		origMessages = origMessages[:len(origMessages)-1]
	}
	set["status"] = statusQueued
	set["reason"] = ""
	set["wait_token"] = nil
	set["wait_kind"] = nil
	revise := t.PatchSHA256 != ""
	rollback := map[string]any{
		"status": t.Status, "reason": t.Reason, "messages": origMessages, "permission": t.permission(),
	}
	if t.Status == statusAwaitingApproval {
		if t.WaitKind != waitKindApproval || t.WaitToken == "" {
			return errState
		}
		if err := a.update(ctx, t.id(), []string{statusAwaitingApproval}, set); err != nil {
			return err
		}
		if err := a.ingest.flow.Resume(ctx, t.WaitToken, map[string]any{"action": "revise", "revise": revise}); err != nil {
			rollback["wait_token"] = t.WaitToken
			rollback["wait_kind"] = t.WaitKind
			_, undo := a.store.Update(ctx, t.id(), []string{statusQueued}, rollback)
			if errors.Is(err, errStaleToken) {
				if undo != nil {
					return undo
				}
				return errState
			}
			return errors.Join(err, undo)
		}
		return a.audit(ctx, c, action, "#"+t.number())
	}
	if err := a.update(ctx, t.id(), []string{t.Status}, set); err != nil {
		return err
	}
	if err := a.ingest.flow.Start(ctx, executionName("web:"+t.id()+":"+requestID), flowInput{
		TaskID: t.id(),
		Revise: revise,
	}); err != nil {
		_, undo := a.store.Update(ctx, t.id(), []string{statusQueued}, rollback)
		return errors.Join(err, undo)
	}
	return a.audit(ctx, c, action, "#"+t.number())
}

// approve takes the approval of the patch the user was shown, named by its
// digest.
func (a *api) approve(ctx context.Context, c caller, t taskRecord, body []byte) error {
	var in struct {
		PatchSHA256 string `json:"patch_sha256"`
	}
	if err := json.Unmarshal(body, &in); err != nil || in.PatchSHA256 == "" || in.PatchSHA256 != t.PatchSHA256 {
		return failure(http.StatusConflict, "差分が更新されています。画面を読み直してから承認してください")
	}
	if t.Status != statusAwaitingApproval || t.WaitKind != waitKindApproval || t.WaitToken == "" {
		return errState
	}
	now := a.ingest.now()
	since := now.Sub(time.Unix(t.UpdatedAt, 0))
	settings := defaultSandboxSettings(a.config.guestImage)
	if err := a.store.Setting(ctx, settingSandbox, &settings); err != nil {
		return err
	}
	if since > time.Duration(settings.RetentionHours)*time.Hour {
		return failure(http.StatusConflict, "保持時間を過ぎたため、承認できません。再試行してください")
	}
	patch, err := a.blob(ctx, "artifacts/"+t.id()+"/patch.diff")
	if err != nil {
		return err
	}
	if len(patch) == 0 || len(patch) > patchLimit {
		return failure(http.StatusConflict, "差分を表示できないため、承認できません")
	}
	err = a.update(ctx, t.id(), []string{statusAwaitingApproval}, map[string]any{
		"status": statusApproved, "reason": "", "approved_by": c.name, "approved_at": now.Unix(),
		"wait_token": nil, "wait_kind": nil,
	})
	if err != nil {
		return err
	}
	if err := a.ingest.flow.Resume(ctx, t.WaitToken, map[string]string{"action": "approve"}); err != nil {
		_, undo := a.store.Update(ctx, t.id(), []string{statusApproved}, map[string]any{
			"status": statusAwaitingApproval, "reason": t.Reason, "approved_by": "", "approved_at": 0,
			"wait_token": t.WaitToken, "wait_kind": t.WaitKind,
		})
		if errors.Is(err, errStaleToken) {
			if undo != nil {
				return undo
			}
			return errState
		}
		return errors.Join(err, undo)
	}
	return a.audit(ctx, c, "承認", "#"+t.number())
}

func (a *api) sandbox(ctx context.Context) (httpResponse, error) {
	settings := defaultSandboxSettings(a.config.guestImage)
	if err := a.store.Setting(ctx, settingSandbox, &settings); err != nil {
		return httpResponse{}, err
	}
	settings.Image = a.config.guestImage
	tasks, err := a.tasks(ctx)
	if err != nil {
		return httpResponse{}, err
	}
	running := []map[string]any{}
	for _, t := range tasks {
		if t.Status == statusRunning {
			running = append(running, map[string]any{
				"id": "vm-" + t.number(), "taskId": t.id(), "status": t.Status, "memoryMiB": guestMemory >> 20,
				"durationSeconds": int(a.ingest.now().Sub(time.Unix(t.UpdatedAt, 0)).Seconds()),
			})
		}
	}
	return respondJSON(map[string]any{
		"settings": settings, "platform": "AWS Lambda(ARM64)", "region": a.config.region,
		"memoryLimitMiB": guestMemory >> 20, "running": running,
	})
}

func (a *api) security(ctx context.Context) (httpResponse, error) {
	settings := defaultSecuritySettings()
	if err := a.store.Setting(ctx, settingSecurity, &settings); err != nil {
		return httpResponse{}, err
	}
	if settings.RepoFetchDomains == nil {
		settings.RepoFetchDomains = map[string][]string{}
	}
	entries, err := a.store.AuditLog(ctx)
	if err != nil {
		return httpResponse{}, err
	}
	slices.SortStableFunc(entries, func(x, y auditEntry) int { return strings.Compare(y.At, x.At) })
	audit := []map[string]string{}
	for i, e := range entries[:min(len(entries), 100)] {
		audit = append(audit, map[string]string{
			"id": strconv.Itoa(i), "at": e.At, "action": e.Action, "target": e.Target, "actor": e.Actor, "result": e.Result,
		})
	}
	return respondJSON(map[string]any{"settings": settings, "audit": audit})
}

func (a *api) settings(ctx context.Context, c caller) (httpResponse, error) {
	p := defaultPreferences()
	if err := a.store.Setting(ctx, settingPreferences, &p); err != nil {
		return httpResponse{}, err
	}
	return respondJSON(map[string]any{
		"preferences": p, "region": a.config.region,
		// The other members are managed in the user pool.
		"members": []map[string]string{{"name": c.name, "role": c.role, "lastActiveAt": a.ingest.now().UTC().Format(time.RFC3339)}},
	})
}

// save checks a setting before it is kept.
func (a *api) save(ctx context.Context, c caller, path string, body []byte) error {
	var name string
	var value interface{ validate() error }
	switch path {
	case "/sandbox":
		name, value = settingSandbox, &sandboxSettings{}
	case "/security":
		sec := &securitySettings{}
		name, value = settingSecurity, sec
		var raw map[string]json.RawMessage
		if err := json.Unmarshal(body, &raw); err == nil {
			if _, hasRepoDomains := raw["repoFetchDomains"]; !hasRepoDomains {
				existing := defaultSecuritySettings()
				if err := a.store.Setting(ctx, settingSecurity, &existing); err != nil {
					return err
				}
				sec.RepoFetchDomains = existing.RepoFetchDomains
			}
		}
	case "/settings":
		name, value = settingPreferences, &preferences{}
	default:
		return failure(http.StatusNotFound, "見つかりません")
	}
	if err := json.Unmarshal(body, value); err != nil || value.validate() != nil {
		return failure(http.StatusBadRequest, "設定の値が正しくありません")
	}
	if err := a.store.PutSetting(ctx, name, value); err != nil {
		return err
	}
	return a.audit(ctx, c, "設定を変更", name)
}

// integrations shows how the deployment is connected. Nothing of it is edited
// here.
func (a *api) integrations(ctx context.Context) (httpResponse, error) {
	type item = map[string]string
	entry := func(id, name, state string, items ...string) map[string]any {
		list := []item{}
		for i := 0; i+1 < len(items); i += 2 {
			list = append(list, item{"label": items[i], "value": items[i+1]})
		}
		return map[string]any{"id": id, "name": name, "state": state, "items": list}
	}
	github := "disconnected"
	if a.config.githubAppID != "" {
		github = "connected"
	}
	today := a.ingest.now().UTC().Format("2006-01-02")
	du, err := a.store.DailyUsage(ctx, today)
	if err != nil {
		return httpResponse{}, err
	}
	return respondJSON([]any{
		entry("github", "GitHub App", github,
			"対象リポジトリ", strings.Join(a.ingest.repos, "、"), "ブランチの接頭辞", "agent/"),
		entry("webhook", "GitHub Webhook", "enabled", "起点", githubLabel+" ラベル", "署名の検証", "有効"),
		entry("vertex", "Vertex AI", "connected",
			"モデル", a.config.model, "ロケーション", a.config.modelLocation, "本日のコスト", formatDailyCost(du)),
		entry("aws", "AWS ホスト", "running", "基盤", "AWS Lambda(ARM64)", "リージョン", a.config.region),
	})
}
