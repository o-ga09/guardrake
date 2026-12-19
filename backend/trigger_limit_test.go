package main

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func githubRequestWithDelivery(event, delivery, body string) httpEvent {
	req := githubRequest(event, body)
	req.Headers["x-github-delivery"] = delivery
	return req
}

func TestAutoTriggerDailyLimitAutoDisablesTriggerAndAudits(t *testing.T) {
	i, store, fl := newIngest()
	i.triggerDailyLimit = 2

	// Runs 1 and 2 succeed.
	for n := 1; n <= 2; n++ {
		res := handle(t, i, githubRequestWithDelivery("issues", "del-"+strconv.Itoa(n), labeled))
		if res.StatusCode != 202 {
			t.Fatalf("run %d: status %d: %s", n, res.StatusCode, res.Body)
		}
	}
	if len(fl.started) != 2 {
		t.Fatalf("started = %d, want 2", len(fl.started))
	}

	// Run 3 exceeds the daily limit: refused, trigger auto-disabled, audit recorded.
	res3 := handle(t, i, githubRequestWithDelivery("issues", "del-3", labeled))
	if res3.StatusCode != 200 || len(fl.started) != 2 {
		t.Fatalf("run 3: status %d (%q), started %d", res3.StatusCode, res3.Body, len(fl.started))
	}
	var ts triggerSettings
	if err := store.Setting(context.Background(), settingTriggers, &ts); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(ts.Disabled, "github") {
		t.Errorf("github trigger not auto-disabled: %+v", ts)
	}
	if slices.Contains(ts.Disabled, "slack") {
		t.Errorf("unrelated slack trigger was disabled: %+v", ts)
	}
	foundAudit := false
	for _, e := range store.audit {
		if e.Target == "github" && e.Actor == "system" && e.Result == "blocked" && strings.Contains(e.Action, "無効化") {
			foundAudit = true
		}
	}
	if !foundAudit {
		t.Errorf("missing auto-disable audit entry: %+v", store.audit)
	}

	// Run 4 is immediately ignored because the trigger is now disabled (not claimed).
	res4 := handle(t, i, githubRequestWithDelivery("issues", "del-4", labeled))
	if res4.StatusCode != 200 || len(fl.started) != 2 || store.claimed["github:del-4"] {
		t.Errorf("run 4: status=%d started=%d claimed=%v", res4.StatusCode, len(fl.started), store.claimed["github:del-4"])
	}
}

func TestAutoTriggerSelfEventsAndBotsAreIgnored(t *testing.T) {
	botLabeled := `{"action":"labeled","label":{"name":"guardrake"},
"sender":{"login":"guardrake[bot]","type":"Bot"},
"repository":{"full_name":"o-ga09/sample","default_branch":"main"},
"issue":{"number":84,"title":"Fix offset","body":"page 0"}}`

	botComment, _ := json.Marshal(map[string]any{
		"action":     "created",
		"repository": map[string]any{"full_name": "o-ga09/sample", "default_branch": "main"},
		"issue":      map[string]any{"number": 84},
		"comment": map[string]any{
			"body":               "/guardrake run",
			"author_association": "OWNER",
			"user":               map[string]any{"login": "guardrake[bot]", "type": "Bot"},
		},
	})

	ownPRComment, _ := json.Marshal(map[string]any{
		"action":     "created",
		"repository": map[string]any{"full_name": "o-ga09/sample", "default_branch": "main"},
		"issue":      map[string]any{"number": 10, "pull_request": map[string]any{}},
		"comment": map[string]any{
			"body":               "/guardrake fix",
			"author_association": "OWNER",
			"user":               map[string]any{"login": "o-ga09", "type": "User"},
		},
	})

	agentPush := `{"ref":"refs/heads/agent/task-42","repository":{"full_name":"o-ga09/sample","default_branch":"main"}}`

	slackBotMention := `{"type":"event_callback","event_id":"EvBot1","event":{"type":"app_mention","bot_id":"B123","text":"<@U1> o-ga09/sample fix it","ts":"1"}}`
	slackBotSubtype := `{"type":"event_callback","event_id":"EvBot2","event":{"type":"app_mention","subtype":"bot_message","text":"<@U1> o-ga09/sample fix it","ts":"1"}}`

	cases := map[string]httpEvent{
		"github bot label":        githubRequestWithDelivery("issues", "bot-label", botLabeled),
		"github bot comment":      githubRequestWithDelivery("issue_comment", "bot-comment", string(botComment)),
		"github own PR comment":   githubRequestWithDelivery("issue_comment", "pr-comment", string(ownPRComment)),
		"github agent branch push": githubRequestWithDelivery("push", "agent-push", agentPush),
		"slack bot_id mention":    slackRequest(slackBotMention, testNow),
		"slack bot_message":       slackRequest(slackBotSubtype, testNow),
	}
	for name, req := range cases {
		i, _, fl := newIngest()
		res := handle(t, i, req)
		if res.StatusCode != 200 || len(fl.started) != 0 {
			t.Errorf("%s: status=%d started=%d", name, res.StatusCode, len(fl.started))
		}
	}
}

func TestAutoTriggerBlockedWhenDailyTokenLimitReached(t *testing.T) {
	today := testNow.UTC().Format("2006-01-02")

	t.Run("rejects github and slack webhooks when daily token limit reached", func(t *testing.T) {
		i, store, fl := newIngest()
		i.dailyTokenLimit = 1000
		store.usage[today] = dailyUsage{PK: "usage#" + today, TotalTokens: 1000}

		ghRes := handle(t, i, githubRequestWithDelivery("issues", "tok-gh", labeled))
		if ghRes.StatusCode != 200 || len(fl.started) != 0 || store.claimed["github:tok-gh"] {
			t.Errorf("github: status=%d started=%d claimed=%v", ghRes.StatusCode, len(fl.started), store.claimed["github:tok-gh"])
		}

		slackBody := `{"type":"event_callback","event_id":"EvTok","event":{"type":"app_mention","text":"<@U1> o-ga09/sample fix it","ts":"1"}}`
		slRes := handle(t, i, slackRequest(slackBody, testNow))
		if slRes.StatusCode != 200 || len(fl.started) != 0 || store.claimed["slack:EvTok"] {
			t.Errorf("slack: status=%d started=%d claimed=%v", slRes.StatusCode, len(fl.started), store.claimed["slack:EvTok"])
		}
	})

	t.Run("fails closed on daily usage read error for auto triggers", func(t *testing.T) {
		i, store, fl := newIngest()
		i.dailyTokenLimit = 1000
		store.usageErr = errors.New("ddb down")

		res := handle(t, i, githubRequestWithDelivery("issues", "tok-err", labeled))
		if res.StatusCode != 200 || len(fl.started) != 0 {
			t.Errorf("status=%d started=%d", res.StatusCode, len(fl.started))
		}
	})
}

func TestManualWebTasksAreExemptFromAutoTriggerLimits(t *testing.T) {
	today := testNow.UTC().Format("2006-01-02")
	a, store, fl, _ := newAPI()
	a.ingest.settings = store
	a.ingest.triggerDailyLimit = 1
	a.ingest.dailyTokenLimit = 1000
	store.usage[today] = dailyUsage{PK: "usage#" + today, TotalTokens: 2000}

	// Multiple manual web tasks succeed even above triggerDailyLimit and dailyTokenLimit.
	for n := 1; n <= 3; n++ {
		req := apiRequest("POST", "/tasks", "approver", `{"repo":"o-ga09/sample","prompt":"manual task"}`)
		req.RequestContext.RequestID = "req-" + strconv.Itoa(n)
		res := call(t, a, req)
		if res.StatusCode != 202 {
			t.Fatalf("manual run %d: status %d: %s", n, res.StatusCode, res.Body)
		}
	}
	if len(fl.started) != 3 {
		t.Fatalf("started = %d, want 3", len(fl.started))
	}
	var ts triggerSettings
	_ = store.Setting(context.Background(), settingTriggers, &ts)
	if slices.Contains(ts.Disabled, "web") {
		t.Errorf("web trigger must not be auto-disabled: %+v", ts)
	}
}
