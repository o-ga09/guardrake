package main

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
)

const (
	settingTriggers = "triggers"
	// defaultTriggerDailyLimit caps automatic runs per trigger channel per UTC day.
	defaultTriggerDailyLimit = 20
)

// trigger is a way a task starts, as the web UI lists it. Only the ways the
// service has are here; the others of the design are not made yet.
type trigger struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Icon      string   `json:"icon"`
	Condition string   `json:"condition"`
	Kinds     []string `json:"kinds"`
	// LastRunAt is when the newest task of the trigger was made.
	LastRunAt *string `json:"lastRunAt"`
	Enabled   bool    `json:"enabled"`
}

// triggerCatalog is in the order the web UI shows. Its IDs are the
// SourceChannel of a task.
var triggerCatalog = []trigger{
	{ID: "web", Name: "Web チャット", Icon: "chat", Condition: "画面の「新しいチャット」からの依頼"},
	{ID: "slack", Name: "Slack メンション", Icon: "bell", Condition: "@アプリ owner/repo[@branch] 依頼"},
	{ID: "github", Name: "GitHub Webhook", Icon: "branch",
		Condition: "Issue への " + githubLabel + " ラベルの付与、または " + githubCommand + " のコメント"},
}

// triggerSettings keeps what is turned off, so that a new trigger starts on.
type triggerSettings struct {
	Disabled []string `json:"disabled"`
}

// settingReader is what the intake needs of the table to know a setting.
type settingReader interface {
	Setting(ctx context.Context, name string, out any) error
}

type settingWriter interface {
	settingReader
	PutSetting(ctx context.Context, name string, value any) error
}

func isAutoTrigger(channel string) bool {
	return channel != "web"
}

// disableTrigger adds channel to setting#triggers's disabled list when s
// supports writing settings.
func disableTrigger(ctx context.Context, s settingReader, channel string) error {
	w, ok := s.(settingWriter)
	if !ok || w == nil {
		return nil
	}
	var settings triggerSettings
	if err := w.Setting(ctx, settingTriggers, &settings); err != nil {
		return err
	}
	if slices.Contains(settings.Disabled, channel) {
		return nil
	}
	settings.Disabled = append(settings.Disabled, channel)
	slices.Sort(settings.Disabled)
	return w.PutSetting(ctx, settingTriggers, settings)
}

func triggerKnown(id string) bool {
	return slices.ContainsFunc(triggerCatalog, func(t trigger) bool { return t.ID == id })
}

// triggerEnabled reports whether tasks may start from the channel.
func triggerEnabled(ctx context.Context, s settingReader, channel string) (bool, error) {
	if s == nil {
		return true, nil
	}
	var settings triggerSettings
	if err := s.Setting(ctx, settingTriggers, &settings); err != nil {
		return false, err
	}
	return !slices.Contains(settings.Disabled, channel), nil
}

func (a *api) triggers(ctx context.Context) (httpResponse, error) {
	tasks, err := a.tasks(ctx)
	if err != nil {
		return httpResponse{}, err
	}
	var settings triggerSettings
	if err := a.store.Setting(ctx, settingTriggers, &settings); err != nil {
		return httpResponse{}, err
	}
	last := map[string]int64{}
	for _, t := range tasks {
		last[t.SourceChannel] = max(last[t.SourceChannel], t.CreatedAt)
	}
	out := []trigger{}
	for _, t := range triggerCatalog {
		t.Kinds = []string{"coding"}
		t.Enabled = !slices.Contains(settings.Disabled, t.ID)
		if at := last[t.ID]; at > 0 {
			iso := isoTime(at)
			t.LastRunAt = &iso
		}
		out = append(out, t)
	}
	return respondJSON(out)
}

// setTrigger turns a trigger on or off.
func (a *api) setTrigger(ctx context.Context, c caller, id string, body []byte) error {
	var in struct {
		Enabled *bool `json:"enabled"`
	}
	if err := json.Unmarshal(body, &in); err != nil || in.Enabled == nil {
		return failure(http.StatusBadRequest, "設定の値が正しくありません")
	}
	if !triggerKnown(id) {
		return failure(http.StatusNotFound, "見つかりません")
	}
	var settings triggerSettings
	if err := a.store.Setting(ctx, settingTriggers, &settings); err != nil {
		return err
	}
	settings.Disabled = slices.DeleteFunc(settings.Disabled, func(d string) bool { return d == id })
	if !*in.Enabled {
		settings.Disabled = append(settings.Disabled, id)
	}
	slices.Sort(settings.Disabled)
	if err := a.store.PutSetting(ctx, settingTriggers, settings); err != nil {
		return err
	}
	action := "トリガーを有効化"
	if !*in.Enabled {
		action = "トリガーを無効化"
	}
	return a.audit(ctx, c, action, id)
}

type artifact struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"`
	Title     string `json:"title"`
	Version   int    `json:"version"`
	Source    string `json:"source"`
	UpdatedAt string `json:"updatedAt"`
}

// artifacts lists what the tasks left: the log of the tests of each task that
// ran, and its summary. A file is replaced when a task runs again, so its
// version is always 1.
func (a *api) artifacts(ctx context.Context) (httpResponse, error) {
	tasks, err := a.tasks(ctx)
	if err != nil {
		return httpResponse{}, err
	}
	out := []artifact{}
	for _, t := range tasks {
		// The worker names the patch when it saves its files.
		if t.PatchSHA256 == "" {
			continue
		}
		source := "タスク #" + t.number() + " ・ " + channelLabel(t.SourceChannel)
		at := isoTime(t.UpdatedAt)
		out = append(out, artifact{ID: "art_" + t.id() + "_log", Kind: "log", Title: "テストログ: " + t.title(), Version: 1, Source: source, UpdatedAt: at})
		if strings.TrimSpace(t.Summary) != "" {
			out = append(out, artifact{ID: "art_" + t.id() + "_report", Kind: "report", Title: t.title(), Version: 1, Source: source, UpdatedAt: at})
		}
	}
	return respondJSON(out)
}

func channelLabel(channel string) string {
	if i := slices.IndexFunc(triggerCatalog, func(t trigger) bool { return t.ID == channel }); i >= 0 {
		return triggerCatalog[i].Name
	}
	return channel
}

type autofixItem struct {
	ID          string `json:"id"`
	Number      int    `json:"number"`
	Title       string `json:"title"`
	Branch      string `json:"branch"`
	Reason      string `json:"reason"`
	Status      string `json:"status"`
	Attempt     int    `json:"attempt"`
	MaxAttempts int    `json:"maxAttempts"`
	UpdatedAt   string `json:"updatedAt"`
}

// autofix lists pull requests that have entered the PR Auto-fix flow.
func (a *api) autofix(ctx context.Context) (httpResponse, error) {
	tasks, err := a.tasks(ctx)
	if err != nil {
		return httpResponse{}, err
	}
	out := []autofixItem{}
	for _, t := range tasks {
		if t.PRNumber <= 0 || !validAutofixStatus(t.AutofixStatus) {
			continue
		}
		out = append(out, autofixItem{
			ID:          t.id(),
			Number:      t.PRNumber,
			Title:       t.title(),
			Branch:      "agent/task-" + t.number(),
			Reason:      t.AutofixReason,
			Status:      t.AutofixStatus,
			Attempt:     t.AutofixAttempt,
			MaxAttempts: autofixMaxAttempts,
			UpdatedAt:   isoTime(t.UpdatedAt),
		})
	}
	return respondJSON(out)
}
