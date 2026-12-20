package main

// progressStep is one item of the checklist the chat screen shows for a task
// that has a patch to approve. State is one of done, active, pending and failed.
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

// progressLabels are the stages from the request to the pull request.
var progressLabels = []string{
	"作業環境を準備する",
	"依頼を実行する",
	"変更内容の承認を待つ",
	"Pull Request を作成する",
}

// progressSteps is derived from what the task records, so the stages need no
// storage of their own. A task without a patch, such as a chat or a task still
// running, has no steps: its reply is the message. A task with a patch shows
// how far its approval and pull request have come.
func progressSteps(status string, hasPatch bool) []progressStep {
	if !hasPatch {
		return []progressStep{}
	}
	current := stageDone
	failed := false
	switch status {
	case statusAwaitingApproval:
		current = stageApproval
	case statusApproved:
		current = stagePullRequest
	case statusCompleted:
		current = stageDone
	case statusDiscarded, statusExpired:
		// The approval was not given: what came before it is done.
		current, failed = stageApproval, true
	default:
		return []progressStep{}
	}
	steps := make([]progressStep, len(progressLabels))
	for i, label := range progressLabels {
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
