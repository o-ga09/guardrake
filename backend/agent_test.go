package main

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/gollem-dev/gollem"
	"github.com/gollem-dev/gollem/mock"
)

// scripted is a model that answers with the responses in order, then with a
// final text, and records what it was sent.
func scripted(responses ...*gollem.Response) (gollem.LLMClient, *[]gollem.Input) {
	sent := &[]gollem.Input{}
	session := &mock.SessionMock{
		GenerateFunc: func(_ context.Context, input []gollem.Input, _ ...gollem.GenerateOption) (*gollem.Response, error) {
			*sent = append(*sent, input...)
			if len(responses) == 0 {
				return &gollem.Response{Texts: []string{"done"}}, nil
			}
			res := responses[0]
			responses = responses[1:]
			return res, nil
		},
		AppendHistoryFunc: func(*gollem.History) error { return nil },
	}
	return &mock.LLMClientMock{
		NewSessionFunc: func(context.Context, ...gollem.SessionOption) (gollem.Session, error) { return session, nil },
	}, sent
}

func callTool(name string, args map[string]any) *gollem.Response {
	return &gollem.Response{FunctionCalls: []*gollem.FunctionCall{{ID: name, Name: name, Arguments: args}}}
}

func write(content string) *gollem.Response {
	return callTool("claude_code", map[string]any{"instruction": content})
}

// code is a Claude Code that does nothing.
func code(context.Context, string) (string, error) { return "changed", nil }

// commands is a sandbox that records the commands and exits with the codes.
func commands(codes ...int) (commandFunc, *[]string) {
	ran := &[]string{}
	return func(_ context.Context, line string) (CommandResult, error) {
		code := codes[min(len(*ran), len(codes)-1)]
		*ran = append(*ran, line)
		return CommandResult{ExitCode: code, Stdout: "command output"}, nil
	}, ran
}

func orchestrate(t *testing.T, llm gollem.LLMClient, run commandFunc) Outcome {
	t.Helper()
	out, err := Orchestrate(context.Background(), llm, Task{Prompt: "hello", Workspace: t.TempDir(), Run: run, Code: code})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// A greeting is answered by the orchestrator: nothing is run, nobody is asked
// to change anything, and the host runs no command of its own.
func TestOrchestrateAnswersWithoutTools(t *testing.T) {
	llm, _ := scripted(&gollem.Response{Texts: []string{"こんにちは"}})
	run, ran := commands(0)
	coded := 0
	out, err := Orchestrate(context.Background(), llm, Task{Prompt: "Hellow!", Workspace: t.TempDir(), Run: run,
		Code: func(context.Context, string) (string, error) { coded++; return "", nil }})
	if err != nil || out.Summary != "こんにちは" || len(*ran) != 0 || coded != 0 {
		t.Errorf("out = %+v, err = %v, ran %v, coded %d", out, err, *ran, coded)
	}
}

// The host does not run a command after the model's edit.
func TestOrchestrateDoesNotRunACommandOfItsOwn(t *testing.T) {
	llm, _ := scripted(write("x"))
	run, ran := commands(1)
	if out := orchestrate(t, llm, run); out.Summary != "done" || len(*ran) != 0 {
		t.Errorf("out = %+v, ran %v", out, *ran)
	}
}

func TestOrchestrateRunsTheCommandTheModelAsksFor(t *testing.T) {
	llm, sent := scripted(callTool("run_command", map[string]any{"command": "npm test"}))
	run, ran := commands(1)
	orchestrate(t, llm, run)
	if len(*ran) != 1 || (*ran)[0] != "npm test" {
		t.Errorf("ran %v", *ran)
	}
	var result bool
	for _, in := range *sent {
		if r, ok := in.(gollem.FunctionResponse); ok && strings.Contains(r.Name+" "+toString(r.Data), "command output") {
			result = true
		}
	}
	if !result {
		t.Errorf("the model was not sent the result: %v", *sent)
	}
}

func toString(m map[string]any) string {
	var b strings.Builder
	for _, v := range m {
		if s, ok := v.(string); ok {
			b.WriteString(s)
		}
	}
	return b.String()
}

func TestOrchestrateBoundsTheCommands(t *testing.T) {
	var responses []*gollem.Response
	for range maxCommandRuns + 3 {
		responses = append(responses, callTool("run_command", map[string]any{"command": "true"}))
	}
	llm, _ := scripted(responses...)
	run, ran := commands(0)
	orchestrate(t, llm, run)
	if len(*ran) != maxCommandRuns {
		t.Errorf("%d commands", len(*ran))
	}
}

func TestOrchestrateFailsWhenTheCommandCannotRun(t *testing.T) {
	llm, _ := scripted(callTool("run_command", map[string]any{"command": "true"}))
	_, err := Orchestrate(context.Background(), llm, Task{Prompt: "x", Workspace: t.TempDir(), Code: code,
		Run: func(context.Context, string) (CommandResult, error) { return CommandResult{}, context.DeadlineExceeded }})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("err = %v", err)
	}
}

func TestOrchestrateFailsWhenClaudeCodeCannotRun(t *testing.T) {
	llm, _ := scripted(write("x"))
	run, ran := commands(0)
	_, err := Orchestrate(context.Background(), llm, Task{Prompt: "x", Workspace: t.TempDir(), Run: run,
		Code: func(context.Context, string) (string, error) { return "", errNoToken }})
	if !errors.Is(err, errNoToken) || len(*ran) != 0 {
		t.Errorf("err = %v, ran %v", err, *ran)
	}
}

func TestOrchestrateBoundsTheCallsOfClaudeCode(t *testing.T) {
	var responses []*gollem.Response
	for range maxCodeRuns + 3 {
		responses = append(responses, write("x"))
	}
	llm, _ := scripted(responses...)
	calls := 0
	_, err := Orchestrate(context.Background(), llm, Task{Prompt: "x", Workspace: t.TempDir(),
		Code: func(context.Context, string) (string, error) { calls++; return "", nil }})
	if err != nil || calls != maxCodeRuns {
		t.Errorf("err = %v, %d calls", err, calls)
	}
}

// The prompt tells the model to answer small talk itself and that Claude Code
// is not limited to code.
func TestSystemPromptIsAnOrchestratorsNotACodersLoop(t *testing.T) {
	for _, want := range []string{"orchestrator", "small talk", "brainstorming", "not limited to code"} {
		if !strings.Contains(systemPrompt, want) {
			t.Errorf("the prompt lacks %q", want)
		}
	}
	for _, unwanted := range []string{"run_tests", "Ask it to add or update tests", "until they pass"} {
		if strings.Contains(systemPrompt, unwanted) {
			t.Errorf("the prompt still says %q", unwanted)
		}
	}
}
