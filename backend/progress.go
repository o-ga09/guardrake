package main

// progressStep is one item of the checklist the chat screen shows while a task
// runs. State is one of done, active, pending and failed.
type progressStep struct {
	Label string `json:"label"`
	State string `json:"state"`
}

const (
	stageSetup = iota
	stageRun
	stageApproval
	stagePullRequest
	stageDone
)

// progressLabels are the stages a task may go through, in order. A request that
// changes nothing, such as a question, ends after the run.
var progressLabels = []string{
	"作業環境を準備する",
	"依頼を実行する",
	"変更内容の承認を待つ",
	"Pull Request を作成する",
}

// progressSteps is derived from what the task records, so the stages need no
// storage of their own. A completed task that left no patch shows only the
// stages it went through. A failed task shows its failure on the stage that was
// reached: the run when it left a log, and the setup otherwise.
func progressSteps(status string, hasLog, hasPatch bool) []progressStep {
	current := stageSetup
	failed := false
	labels := progressLabels
	switch status {
	case statusQueued:
		current = stageSetup
	case statusRunning:
		current = stageRun
	case statusAwaitingApproval:
		current = stageApproval
	case statusApproved:
		current = stagePullRequest
	case statusCompleted:
		current = stageDone
		if !hasPatch {
			labels = progressLabels[:stageApproval]
			current = len(labels)
		}
	case statusFailed:
		failed = true
		if hasLog {
			current = stageRun
		}
	case statusDiscarded, statusExpired:
		// The approval was not given: what came before it is done.
		current, failed = stageApproval, true
	}
	steps := make([]progressStep, len(labels))
	for i, label := range labels {
		state := "pending"
		switch {
		case i < current:
			state = "done"
		case i == current && failed:
			state = "failed"
		case i == current:
			state = "active"
		}
		steps[i] = progressStep{Label: label, State: state}
	}
	return steps
}
