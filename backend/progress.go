package main

// progressStep is one item of the checklist the chat screen shows while a task
// runs. State is one of done, active, pending and failed.
type progressStep struct {
	Label string `json:"label"`
	State string `json:"state"`
}

// progressLabels are the stages every task goes through, in order.
var progressLabels = []string{
	"作業環境を準備する",
	"隔離サンドボックスで修正する",
	"テストを実行する",
	"変更内容の承認を待つ",
	"Pull Request を作成する",
}

const (
	stageSetup = iota
	stageEdit
	stageTest
	stageApproval
	stagePullRequest
	stageDone
)

// progressSteps is derived from what the task records, so the stages need no
// storage of their own. A failed task shows its failure on the stage that was
// reached: the tests when some failed, the sandbox when it left a log, and the
// setup otherwise.
func progressSteps(status string, hasLog, testsFailed bool) []progressStep {
	current := stageSetup
	failed := false
	switch status {
	case statusQueued:
		current = stageSetup
	case statusRunning:
		current = stageEdit
	case statusAwaitingApproval:
		current = stageApproval
	case statusApproved:
		current = stagePullRequest
	case statusCompleted:
		current = stageDone
	case statusFailed:
		failed = true
		switch {
		case testsFailed:
			current = stageTest
		case hasLog:
			current = stageEdit
		}
	case statusDiscarded, statusExpired:
		// The approval was not given: what came before it is done.
		current = stageApproval
		failed = true
	}
	steps := make([]progressStep, len(progressLabels))
	for i, label := range progressLabels {
		state := "pending"
		switch {
		case i < current:
			state = "done"
		case i == current && failed:
			state = "failed"
		case i == current && current < stageDone:
			state = "active"
		}
		steps[i] = progressStep{Label: label, State: state}
	}
	return steps
}

func hasFailedTest(tests []map[string]string) bool {
	for _, test := range tests {
		if test["result"] == "failed" {
			return true
		}
	}
	return false
}
