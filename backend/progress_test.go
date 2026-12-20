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
		status           string
		hasLog, hasPatch bool
		want             []string
	}{
		"queued":         {statusQueued, false, false, []string{"active", "pending", "pending", "pending"}},
		"running":        {statusRunning, true, false, []string{"done", "active", "pending", "pending"}},
		"awaiting":       {statusAwaitingApproval, true, true, []string{"done", "done", "active", "pending"}},
		"approved":       {statusApproved, true, true, []string{"done", "done", "done", "active"}},
		"completed":      {statusCompleted, true, true, []string{"done", "done", "done", "done"}},
		"answered":       {statusCompleted, true, false, []string{"done", "done"}},
		"failed setup":   {statusFailed, false, false, []string{"failed", "pending", "pending", "pending"}},
		"failed the run": {statusFailed, true, false, []string{"done", "failed", "pending", "pending"}},
		"expired":        {statusExpired, true, true, []string{"done", "done", "failed", "pending"}},
	} {
		t.Run(name, func(t *testing.T) {
			if got := states(progressSteps(tc.status, tc.hasLog, tc.hasPatch)); !slices.Equal(got, tc.want) {
				t.Errorf("states = %v, want %v", got, tc.want)
			}
		})
	}
}
