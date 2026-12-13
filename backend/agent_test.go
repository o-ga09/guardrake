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

func exits(codes ...int) (testFunc, *int) {
	runs := new(int)
	return func(context.Context) (CommandResult, error) {
		code := codes[min(*runs, len(codes)-1)]
		*runs++
		return CommandResult{ExitCode: code, Stdout: "test output"}, nil
	}, runs
}

func orchestrate(t *testing.T, llm gollem.LLMClient, test testFunc) Outcome {
	t.Helper()
	out, err := Orchestrate(context.Background(), llm, Task{Prompt: "fix it", Workspace: t.TempDir(), Test: test, Code: code})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestOrchestrateTestsWhatTheModelDidNot(t *testing.T) {
	llm, _ := scripted(write("x"))
	test, runs := exits(0)
	out := orchestrate(t, llm, test)
	if !out.Passed || *runs != 1 || out.Summary != "done" {
		t.Errorf("outcome = %+v, %d runs", out, *runs)
	}
}

func TestOrchestrateDoesNotRepeatATest(t *testing.T) {
	llm, _ := scripted(write("x"), callTool("run_tests", nil))
	test, runs := exits(0)
	if out := orchestrate(t, llm, test); !out.Passed || *runs != 1 {
		t.Errorf("outcome = %+v, %d runs", out, *runs)
	}
}

func TestOrchestrateDoesNotTrustAPassBeforeAnEdit(t *testing.T) {
	llm, _ := scripted(write("x"), callTool("run_tests", nil), write("y"))
	test, runs := exits(0, 1)
	if out := orchestrate(t, llm, test); out.Passed || *runs != 2 {
		t.Errorf("outcome = %+v, %d runs", out, *runs)
	}
}

func TestOrchestrateReturnsAFailureToTheModel(t *testing.T) {
	llm, sent := scripted(write("x"), &gollem.Response{Texts: []string{"first"}}, write("y"))
	test, runs := exits(1, 0)
	out := orchestrate(t, llm, test)
	if !out.Passed || *runs != 2 {
		t.Errorf("outcome = %+v, %d runs", out, *runs)
	}
	var feedback bool
	for _, in := range *sent {
		if text, ok := in.(gollem.Text); ok && strings.Contains(string(text), "test output") {
			feedback = true
		}
	}
	if !feedback {
		t.Errorf("the model was not sent the failure: %v", *sent)
	}
}

// The first run and 3 retries, whether the host or the model runs the tests.
func TestOrchestrateStopsAfterThreeRetries(t *testing.T) {
	t.Run("host", func(t *testing.T) {
		llm, _ := scripted()
		test, runs := exits(1)
		if out := orchestrate(t, llm, test); out.Passed || *runs != 1 {
			t.Errorf("a model that edits nothing: outcome = %+v, %d runs", out, *runs)
		}
	})
	t.Run("model", func(t *testing.T) {
		var responses []*gollem.Response
		for range 6 {
			responses = append(responses, write("x"), callTool("run_tests", nil))
		}
		llm, _ := scripted(responses...)
		test, runs := exits(1)
		if out := orchestrate(t, llm, test); out.Passed || *runs != 4 {
			t.Errorf("outcome = %+v, %d runs", out, *runs)
		}
	})
}

func TestOrchestrateFailsWhenTheTestCannotRun(t *testing.T) {
	llm, _ := scripted(callTool("run_tests", nil))
	_, err := Orchestrate(context.Background(), llm, Task{Prompt: "fix it", Workspace: t.TempDir(), Code: code,
		Test: func(context.Context) (CommandResult, error) { return CommandResult{}, context.DeadlineExceeded }})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("err = %v", err)
	}
}

// A retry in which the model ran the tests itself is not one in which it did
// nothing.
func TestOrchestrateRetriesAfterTheModelSawAFailure(t *testing.T) {
	final := &gollem.Response{Texts: []string{"done"}}
	llm, _ := scripted(write("x"), final, write("y"), callTool("run_tests", nil), final, write("z"))
	test, runs := exits(1, 1, 0)
	if out := orchestrate(t, llm, test); !out.Passed || *runs != 3 || out.Failures != 2 {
		t.Errorf("outcome = %+v, %d runs", out, *runs)
	}
}

func TestOrchestrateFailsWhenClaudeCodeCannotRun(t *testing.T) {
	llm, _ := scripted(write("x"))
	test, runs := exits(0)
	_, err := Orchestrate(context.Background(), llm, Task{Prompt: "fix it", Workspace: t.TempDir(), Test: test,
		Code: func(context.Context, string) (string, error) { return "", errNoToken }})
	if !errors.Is(err, errNoToken) || *runs != 0 {
		t.Errorf("err = %v, %d runs", err, *runs)
	}
}

func TestOrchestrateBoundsTheCallsOfClaudeCode(t *testing.T) {
	var responses []*gollem.Response
	for range maxCodeRuns + 3 {
		responses = append(responses, write("x"))
	}
	llm, _ := scripted(responses...)
	test, _ := exits(0)
	calls := 0
	_, err := Orchestrate(context.Background(), llm, Task{Prompt: "fix it", Workspace: t.TempDir(), Test: test,
		Code: func(context.Context, string) (string, error) { calls++; return "", nil }})
	if err != nil || calls != maxCodeRuns {
		t.Errorf("err = %v, %d calls", err, calls)
	}
}
