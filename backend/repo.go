package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// repoInput is what Step Functions sends to the repository function.
type repoInput struct {
	Action  string `json:"action"`
	TaskID  string `json:"task_id"`
	Revise  bool   `json:"revise,omitempty"`
	Autofix bool   `json:"autofix,omitempty"`
}

// repoOutput is returned to Step Functions by prepare and publish.
type repoOutput struct {
	Request          *Request `json:"request,omitempty"`
	RetentionSeconds int      `json:"retention_seconds,omitempty"`
	Outcome          string   `json:"outcome"`
	Reason           string   `json:"reason"`
	PRNumber         int      `json:"pr_number,omitempty"`
	PRURL            string   `json:"pr_url,omitempty"`
	HeadSHA          string   `json:"head_sha,omitempty"`
}

// repoWorker is the only function that holds the credential of the
// repositories. It puts workspaces where the worker reads them, and makes pull
// requests of approved patches. It runs nothing of a repository.
type repoWorker struct {
	store appStore
	blobs blobs
	repos []string
	host  codeHost
}

func (w *repoWorker) handle(ctx context.Context, in repoInput) (repoOutput, error) {
	if in.Action == actionPublish {
		return w.publish(ctx, in)
	}
	return w.prepare(ctx, in)
}

// prepare puts the tree of the task's commit in the bucket and returns the
// request for the worker along with the approval retention timeout. Failure is
// returned to Step Functions so its Retry / Catch marks the task failed.
func (w *repoWorker) prepare(ctx context.Context, in repoInput) (repoOutput, error) {
	task, ok, err := w.store.Get(ctx, in.TaskID)
	if err != nil {
		return repoOutput{}, err
	}
	if !ok {
		return repoOutput{}, fmt.Errorf("task %s not found", in.TaskID)
	}
	if err := w.workspace(ctx, task, in.Autofix); err != nil {
		return repoOutput{}, err
	}
	settings := defaultSandboxSettings("")
	if err := w.store.Setting(ctx, settingSandbox, &settings); err != nil {
		return repoOutput{}, err
	}
	retentionSeconds := settings.RetentionHours * 3600
	if retentionSeconds <= 0 {
		retentionSeconds = 24 * 3600
	}
	req := task.request()
	req.Revise = in.Revise
	req.Autofix = in.Autofix
	return repoOutput{Request: &req, RetentionSeconds: retentionSeconds}, nil
}

// fetch makes dir a repository that holds one commit of the remote, and returns
// the commit.
func (w *repoWorker) fetch(ctx context.Context, g git, repo, ref string) (string, error) {
	return w.fetchDepth(ctx, g, repo, ref, 1)
}

func (w *repoWorker) fetchDepth(ctx context.Context, g git, repo, ref string, depth int) (string, error) {
	if !slices.Contains(w.repos, repo) {
		return "", errors.New("the repository is not allowed: " + repo)
	}
	if _, err := g.run(ctx, nil, "init", "--quiet"); err != nil {
		return "", err
	}
	if _, err := g.run(ctx, nil, "fetch", "--quiet", fmt.Sprintf("--depth=%d", depth), "--no-tags", w.host.Remote(repo), ref); err != nil {
		return "", err
	}
	sha, err := g.run(ctx, nil, "rev-parse", "FETCH_HEAD")
	return strings.TrimSpace(string(sha)), err
}

func (w *repoWorker) workspace(ctx context.Context, task taskRecord, autofix bool) error {
	if !validBranch(task.Branch) {
		return errors.New("not a branch: " + task.Branch)
	}
	token, err := w.host.Token(ctx, task.Repo, tokenReadContents)
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "guardrake-repo-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	g := git{dir: filepath.Join(dir, "git"), env: basicAuth(token)}
	if err := os.Mkdir(g.dir, 0o700); err != nil {
		return err
	}
	// Auto-fix starts from the PR branch head. A regular retry works on the
	// commit the task started from, so that its patch still applies.
	ref := task.BaseSHA
	if autofix {
		ref = "refs/heads/agent/task-" + task.number()
	} else if ref == "" {
		ref = "refs/heads/" + task.Branch
	}
	sha, err := w.fetch(ctx, g, task.Repo, ref)
	if err != nil {
		return err
	}
	archive := filepath.Join(dir, "workspace.tar.gz")
	if _, err := g.run(ctx, nil, "archive", "--format=tar.gz", "--output="+archive, sha); err != nil {
		return err
	}
	data, err := os.ReadFile(archive)
	if err != nil {
		return err
	}
	if err := w.blobs.Put(ctx, "workspaces/"+task.id()+".tar.gz", data); err != nil {
		return err
	}
	if autofix {
		_, err = w.store.Update(ctx, task.id(), []string{statusQueued, statusCompleted}, map[string]any{
			"status": statusQueued, "head_sha": sha,
		})
		return err
	}
	_, err = w.store.Update(ctx, task.id(), []string{statusQueued}, map[string]any{"base_sha": sha})
	return err
}

// rejected is a patch that may not become a pull request, however often it is
// tried.
type rejected struct{ error }

// publish opens the pull request of an approved task (or pushes a new commit
// onto an existing PR in the auto-fix path). Rejected patches are returned as
// outcome="rejected" so Step Functions marks the task failed; transient errors
// are returned as Go errors for Step Functions Retry / Catch.
func (w *repoWorker) publish(ctx context.Context, in repoInput) (repoOutput, error) {
	task, ok, err := w.store.Get(ctx, in.TaskID)
	if err != nil {
		return repoOutput{}, err
	}
	if !ok {
		return repoOutput{}, fmt.Errorf("task %s not found", in.TaskID)
	}
	autoPublish := in.Autofix && (task.permission() == permissionAutoEdit || task.permission() == permissionBypass)
	from := []string{statusApproved}
	if autoPublish {
		from = []string{statusApproved, statusRunning}
	}
	if !slices.Contains(from, task.Status) {
		return repoOutput{Outcome: "published", PRNumber: task.PRNumber, PRURL: task.PRURL, HeadSHA: task.HeadSHA}, nil
	}
	actor := task.ApprovedBy
	if autoPublish && actor == "" {
		actor = task.permission()
	}
	pr, headSHA, err := w.pullRequest(ctx, task, in.Autofix)
	switch {
	case errors.As(err, &rejected{}):
		if auditErr := w.store.Audit(ctx, auditEntry{Action: "PR を作成", Target: "#" + task.number(), Actor: actor, Result: "blocked"}); auditErr != nil {
			return repoOutput{}, auditErr
		}
		return repoOutput{Outcome: "rejected", Reason: err.Error()}, nil
	case err != nil:
		_ = w.store.Audit(ctx, auditEntry{Action: "PR を作成", Target: "#" + task.number(), Actor: actor, Result: "failed"})
		return repoOutput{}, err
	}
	set := map[string]any{
		"status": statusCompleted, "reason": "",
		"pr_number": pr.Number, "pr_url": pr.URL,
	}
	if headSHA != "" {
		set["head_sha"] = headSHA
	}
	if in.Autofix {
		set["autofix_status"] = autofixStatusApplied
	}
	if _, err := w.store.Update(ctx, in.TaskID, from, set); err != nil {
		return repoOutput{}, err
	}
	if err := w.store.Audit(ctx, auditEntry{Action: "PR を作成", Target: "#" + task.number(), Actor: actor, Result: "done"}); err != nil {
		return repoOutput{}, err
	}
	return repoOutput{Outcome: "published", PRNumber: pr.Number, PRURL: pr.URL, HeadSHA: headSHA}, nil
}

func (w *repoWorker) pullRequest(ctx context.Context, task taskRecord, autofix bool) (*pullRequest, string, error) {
	token, err := w.host.Token(ctx, task.Repo, tokenWritePR)
	if err != nil {
		return nil, "", err
	}
	head := "agent/task-" + task.number()
	existing, err := w.host.FindPullRequest(ctx, token, task.Repo, head)
	if err != nil {
		return nil, "", err
	}
	if existing != nil && !autofix {
		return existing, task.HeadSHA, nil
	}
	patch, err := read(ctx, w.blobs, "artifacts/"+task.id()+"/patch.diff")
	if err != nil {
		return nil, "", fmt.Errorf("get the patch: %w", err)
	}
	if len(patch) > patchLimit {
		return nil, "", rejected{errors.New("the patch is too large to publish")}
	}
	if digest(patch) != task.PatchSHA256 {
		return nil, "", rejected{errors.New("the patch is not the one that was approved")}
	}
	security := defaultSecuritySettings()
	if err := w.store.Setting(ctx, settingSecurity, &security); err != nil {
		return nil, "", err
	}
	dir, err := os.MkdirTemp("", "guardrake-repo-")
	if err != nil {
		return nil, "", err
	}
	defer os.RemoveAll(dir)
	// A fixed author and time give the same commit when this runs again.
	// Auto-fix uses its start time rather than approval time so retries and
	// auto-published commits stay deterministic.
	commitTime := task.ApprovedAt
	if autofix {
		commitTime = task.AutofixStartedAt
		if commitTime == 0 {
			commitTime = task.UpdatedAt
		}
	}
	date := time.Unix(commitTime, 0).UTC().Format(time.RFC3339)
	g := git{dir: dir, env: append(basicAuth(token),
		"GIT_AUTHOR_NAME=guardrake", "GIT_AUTHOR_EMAIL=guardrake@users.noreply.github.com", "GIT_AUTHOR_DATE="+date,
		"GIT_COMMITTER_NAME=guardrake", "GIT_COMMITTER_EMAIL=guardrake@users.noreply.github.com", "GIT_COMMITTER_DATE="+date,
	)}
	var remoteHead string
	if existing != nil {
		if remoteHead, err = w.fetchDepth(ctx, g, task.Repo, "refs/heads/"+head, 2); err != nil {
			return nil, "", err
		}
		// If a previous attempt already pushed this exact commit onto
		// task.HeadSHA, return it idempotently instead of failing git apply.
		if task.HeadSHA != "" && remoteHead != task.HeadSHA {
			if parentRaw, pErr := g.run(ctx, nil, "rev-parse", remoteHead+"^"); pErr == nil && strings.TrimSpace(string(parentRaw)) == task.HeadSHA {
				if same, err := sameCommit(ctx, g, task.HeadSHA, remoteHead, patch, task.title()); err != nil {
					return nil, "", err
				} else if same {
					return existing, remoteHead, nil
				}
			}
		}
	} else {
		if remoteHead, err = w.fetch(ctx, g, task.Repo, task.BaseSHA); err != nil {
			return nil, "", err
		}
	}
	if _, err := g.run(ctx, nil, "checkout", "--quiet", "--force", "--detach", remoteHead); err != nil {
		return nil, "", err
	}
	if _, err := g.run(ctx, patch, "apply", "--index", "--whitespace=nowarn"); err != nil {
		return nil, "", rejected{err}
	}
	if err := inspect(ctx, g, security); err != nil {
		return nil, "", err
	}
	if _, err := g.run(ctx, nil, "commit", "--quiet", "--no-gpg-sign", "-m", task.title()); err != nil {
		return nil, "", err
	}
	shaRaw, err := g.run(ctx, nil, "rev-parse", "HEAD")
	if err != nil {
		return nil, "", err
	}
	headSHA := strings.TrimSpace(string(shaRaw))
	// Normal push only (never force-push) so reviewer commits are never lost.
	if _, err := g.run(ctx, nil, "push", "--quiet", w.host.Remote(task.Repo), "HEAD:refs/heads/"+head); err != nil {
		return nil, "", err
	}
	if existing != nil {
		return existing, headSHA, nil
	}
	body := fmt.Sprintf("guardrake のタスク #%s を %s が承認しました。\n\n## 依頼\n\n%s", task.number(), task.ApprovedBy, task.UserPrompt)
	if task.IssueNumber > 0 {
		body += fmt.Sprintf("\n\nRefs #%d", task.IssueNumber)
	}
	pr, err := w.host.OpenPullRequest(ctx, token, task.Repo, head, task.Branch, task.title(), body)
	return pr, headSHA, err
}

// sameCommit reports whether applying patch on parent with g's fixed commit
// identity reproduces wantSHA.
func sameCommit(ctx context.Context, g git, parent, wantSHA string, patch []byte, message string) (bool, error) {
	if _, err := g.run(ctx, nil, "checkout", "--quiet", "--force", "--detach", parent); err != nil {
		return false, err
	}
	if _, err := g.run(ctx, patch, "apply", "--index", "--whitespace=nowarn"); err != nil {
		// Patch does not apply on parent, so wantSHA is not our commit.
		_, _ = g.run(ctx, nil, "reset", "--quiet", "--hard")
		_, _ = g.run(ctx, nil, "clean", "-fd", "--quiet")
		return false, nil
	}
	if _, err := g.run(ctx, nil, "commit", "--quiet", "--no-gpg-sign", "-m", message); err != nil {
		return false, err
	}
	got, err := g.run(ctx, nil, "rev-parse", "HEAD")
	if err != nil {
		return false, err
	}
	return strings.TrimSpace(string(got)) == wantSHA, nil
}

// inspect looks at what is staged, as git itself sees it, and refuses what a
// person cannot review or what must not be changed.
func inspect(ctx context.Context, g git, security securitySettings) error {
	// Each entry is ":<old mode> <new mode> <old> <new> <status>\0<path>\0".
	raw, err := g.run(ctx, nil, "diff", "--cached", "--raw", "--no-renames", "-z")
	if err != nil {
		return err
	}
	fields := strings.Split(strings.TrimSuffix(string(raw), "\x00"), "\x00")
	if len(fields) < 2 {
		return rejected{errors.New("the patch changes nothing")}
	}
	for i := 0; i+1 < len(fields); i += 2 {
		modes, name := strings.Fields(fields[i]), fields[i+1]
		if mode := modes[1]; mode == "120000" || mode == "160000" {
			return rejected{errors.New("a link or a submodule may not be added: " + name)}
		}
		if err := security.checkPath(name); err != nil {
			return rejected{err}
		}
	}
	// git counts no lines, only "-", for a binary file.
	numbers, err := g.run(ctx, nil, "diff", "--cached", "--numstat", "--no-renames", "-z")
	if err != nil {
		return err
	}
	for _, line := range strings.Split(string(numbers), "\x00") {
		if strings.HasPrefix(line, "-\t") {
			return rejected{errors.New("a binary file cannot be reviewed")}
		}
	}
	return nil
}
