package main

import (
	"slices"
	"testing"
)

func states(steps []progressStep) []string {
	out := make([]string, len(steps))
	for i, s := range steps {
		out[i] = s.State
	}
	return out
}

func TestProgressSteps(t *testing.T) {
	for name, tc := range map[string]struct {
		status      string
		hasLog      bool
		testsFailed bool
		want        []string
	}{
		"queued":         {statusQueued, false, false, []string{"active", "pending", "pending", "pending", "pending"}},
		"running":        {statusRunning, true, false, []string{"done", "active", "pending", "pending", "pending"}},
		"awaiting":       {statusAwaitingApproval, true, false, []string{"done", "done", "done", "active", "pending"}},
		"approved":       {statusApproved, true, false, []string{"done", "done", "done", "done", "active"}},
		"completed":      {statusCompleted, true, false, []string{"done", "done", "done", "done", "done"}},
		"failed setup":   {statusFailed, false, false, []string{"failed", "pending", "pending", "pending", "pending"}},
		"failed sandbox": {statusFailed, true, false, []string{"done", "failed", "pending", "pending", "pending"}},
		"failed tests":   {statusFailed, true, true, []string{"done", "done", "failed", "pending", "pending"}},
		"expired":        {statusExpired, true, false, []string{"done", "done", "done", "failed", "pending"}},
	} {
		t.Run(name, func(t *testing.T) {
			steps := progressSteps(tc.status, tc.hasLog, tc.testsFailed)
			if len(steps) != len(progressLabels) {
				t.Fatalf("steps = %d, want %d", len(steps), len(progressLabels))
			}
			if got := states(steps); !slices.Equal(got, tc.want) {
				t.Errorf("states = %v, want %v", got, tc.want)
			}
		})
	}
}
