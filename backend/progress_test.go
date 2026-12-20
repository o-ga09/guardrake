package main

import (
	"slices"
	"testing"
)

func TestProgressSteps(t *testing.T) {
	for name, tc := range map[string]struct {
		status   string
		hasPatch bool
		want     []string
	}{
		"running":   {statusRunning, false, []string{}},
		"answer":    {statusCompleted, false, []string{}},
		"failed":    {statusFailed, false, []string{}},
		"awaiting":  {statusAwaitingApproval, true, []string{"done", "done", "active", "pending"}},
		"approved":  {statusApproved, true, []string{"done", "done", "done", "active"}},
		"completed": {statusCompleted, true, []string{"done", "done", "done", "done"}},
		"expired":   {statusExpired, true, []string{"done", "done", "failed", "pending"}},
	} {
		t.Run(name, func(t *testing.T) {
			steps := progressSteps(tc.status, tc.hasPatch)
			got := make([]string, len(steps))
			for i, s := range steps {
				got[i] = s.State
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("states = %v, want %v", got, tc.want)
			}
		})
	}
}
