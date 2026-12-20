package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

type aslDefinition struct {
	StartAt string              `json:"StartAt"`
	States  map[string]aslState `json:"States"`
}

type aslState struct {
	Type               string           `json:"Type"`
	Resource           string           `json:"Resource"`
	Next               string           `json:"Next"`
	End                bool             `json:"End"`
	Default            string           `json:"Default"`
	TimeoutSeconds     int              `json:"TimeoutSeconds"`
	TimeoutSecondsPath string           `json:"TimeoutSecondsPath"`
	Retry              []map[string]any `json:"Retry"`
	Catch              []aslCatch       `json:"Catch"`
	Choices            []aslChoice      `json:"Choices"`
}

type aslCatch struct {
	ErrorEquals []string `json:"ErrorEquals"`
	Next        string   `json:"Next"`
}

type aslChoice struct {
	Next string `json:"Next"`
}

func TestStateMachineDefinition(t *testing.T) {
	raw, err := os.ReadFile("../infra/app/flow.asl.json.tftpl")
	if err != nil {
		t.Fatal(err)
	}
	rendered := strings.NewReplacer(
		"${repo_function_arn}", "arn:aws:lambda:ap-northeast-1:111111111111:function:guardrake-prod-repo",
		"${tasks_queue_url}", "https://sqs.ap-northeast-1.amazonaws.com/111111111111/guardrake-prod-tasks",
		"${table_name}", "guardrake-prod-tasks",
	).Replace(string(raw))

	var def aslDefinition
	if err := json.Unmarshal([]byte(rendered), &def); err != nil {
		t.Fatalf("invalid ASL JSON: %v", err)
	}
	if def.StartAt != "Prepare" {
		t.Fatalf("StartAt = %q, want Prepare", def.StartAt)
	}

	// Verify every transition target exists and every state is reachable.
	reachable := map[string]bool{}
	var walk func(name string)
	walk = func(name string) {
		if reachable[name] {
			return
		}
		s, ok := def.States[name]
		if !ok {
			t.Errorf("transition to unknown state %q", name)
			return
		}
		reachable[name] = true
		if s.Next != "" {
			walk(s.Next)
		}
		if s.Default != "" {
			walk(s.Default)
		}
		for _, c := range s.Choices {
			if c.Next != "" {
				walk(c.Next)
			}
		}
		for _, c := range s.Catch {
			if c.Next != "" {
				walk(c.Next)
			}
		}
		if s.Type != "Choice" && !s.End && s.Next == "" {
			t.Errorf("state %q has neither Next nor End", name)
		}
	}
	walk(def.StartAt)

	for name := range def.States {
		if !reachable[name] {
			t.Errorf("state %q is unreachable", name)
		}
	}

	// RunAgent must never retry (to avoid double LLM billing).
	if runAgent := def.States["RunAgent"]; len(runAgent.Retry) != 0 {
		t.Errorf("RunAgent must not have Retry: %+v", runAgent.Retry)
	}
	// DynamoDB waitForTaskToken must use the aws-sdk integration (optimized integration does not support waitForTaskToken).
	for _, waitState := range []string{"AwaitApproval", "WaitForCI"} {
		if got := def.States[waitState].Resource; got != "arn:aws:states:::aws-sdk:dynamodb:updateItem.waitForTaskToken" {
			t.Errorf("%s resource = %q", waitState, got)
		}
	}
	if def.States["AwaitApproval"].TimeoutSecondsPath != "$.prepare.retention_seconds" {
		t.Errorf("AwaitApproval TimeoutSecondsPath = %q", def.States["AwaitApproval"].TimeoutSecondsPath)
	}
	if def.States["WaitForCI"].TimeoutSeconds != 86400 {
		t.Errorf("WaitForCI TimeoutSeconds = %d", def.States["WaitForCI"].TimeoutSeconds)
	}
	if def.States["CheckAutoPublishPermission"].Default != "SetAutofixAwaiting" || def.States["SetAutofixAwaiting"].Next != "ClearReasonForApproval" {
		t.Errorf("autofix awaiting transition mismatch: %+v / %+v", def.States["CheckAutoPublishPermission"], def.States["SetAutofixAwaiting"])
	}
}

// Lambda errors written with errors.New all have the type "errorString", so a
// failure reason built from $.error.Error alone hides what went wrong.
func TestFailureReasonKeepsErrorCause(t *testing.T) {
	raw, err := os.ReadFile("../infra/app/flow.asl.json.tftpl")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), `"$.error.Error"`) {
		t.Error("a failure reason must not be only $.error.Error; include $.error.Cause")
	}
	if got := strings.Count(string(raw), "$.error.Error, $.error.Cause"); got != 2 {
		t.Errorf("reasons that include the cause = %d, want 2 (MarkFailedFromError, SetPublishErrorReason)", got)
	}
}
