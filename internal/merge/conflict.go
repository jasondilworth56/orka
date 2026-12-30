package merge

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jasondilworth56/orka/internal/gittrack"
	"github.com/jasondilworth56/orka/internal/taskbranch"
	"github.com/jasondilworth56/orka/internal/worktree"
)

// AllowedTools are the tools of the agent that resolves a conflict: it reads and edits files, runs the checks and commits.
var AllowedTools = []string{
	"Read", "Edit", "Write", "Glob", "Grep",
	"Bash(git status)", "Bash(git status *)", "Bash(git diff)", "Bash(git diff *)", "Bash(git log *)",
	"Bash(git add *)", "Bash(git commit *)", "Bash(make check)", "Bash(make test)",
}

// resolveConflicts merges the Base Branch into the Task Branch in a Worktree, lets the agent resolve the conflicts,
// checks its work, and pushes the Task Branch to origin.
func (merger Merger) resolveConflicts(ctx context.Context, base string) error {
	project, branch := merger.ProjectFolder, merger.TaskBranch
	if err := taskbranch.FetchBase(project, base); err != nil {
		return err
	}
	if err := taskbranch.Fetch(project, branch); err != nil {
		return err
	}
	if err := ensureLocal(project, branch); err != nil {
		return err
	}
	folder, err := worktree.Add(project, merger.RunID, branch)
	if err != nil {
		return err
	}
	resolved := false
	defer func() {
		if !resolved {
			_, _ = gittrack.Run(folder, "merge", "--abort")
		}
		_ = worktree.Remove(project, merger.RunID)
	}()

	// GitHub can have added commits to the Task Branch, such as when it updated the branch.
	if _, err := gittrack.Run(folder, "merge", "--ff-only", "--quiet", "refs/remotes/origin/"+branch); err != nil {
		return fmt.Errorf("the local Task Branch %s and the one on origin have different commits: join them, so orka can resolve the conflict: %w", branch, err)
	}
	baseRef := taskbranch.BaseRef(project, base)
	if _, err := gittrack.Run(folder, "merge", "--no-edit", "--quiet", baseRef); err != nil {
		if !merging(folder) {
			return err
		}
		agent := merger.Agent
		agent.Folder = folder
		if err := agent.Run(ctx, conflictPrompt(base, branch), merger.Output); err != nil {
			return err
		}
	}
	if err := checkResolved(folder, baseRef); err != nil {
		return err
	}
	resolved = true
	return taskbranch.Push(project, branch)
}

// ensureLocal makes the local Task Branch from the one on origin, if there is no local one.
func ensureLocal(project, branch string) error {
	if _, err := gittrack.Run(project, "rev-parse", "--verify", "--quiet", "refs/remotes/origin/"+branch); err != nil {
		return fmt.Errorf("git remote origin has no Task Branch %s", branch)
	}
	if _, err := gittrack.Run(project, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch); err == nil {
		return nil
	}
	_, err := gittrack.Run(project, "branch", "--no-track", branch, "refs/remotes/origin/"+branch)
	return err
}

// merging reports whether a merge in the folder stopped and waits for a commit.
func merging(folder string) bool {
	_, err := gittrack.Run(folder, "rev-parse", "--verify", "--quiet", "MERGE_HEAD")
	return err == nil
}

// checkResolved refuses the agent's work unless the merge is committed, no file has a conflict, and the Task Branch
// holds the Base Branch.
func checkResolved(folder, baseRef string) error {
	unmerged, err := gittrack.Run(folder, "diff", "--name-only", "--diff-filter=U")
	if err != nil {
		return err
	}
	if unmerged != "" {
		return fmt.Errorf("the agent did not resolve the conflicts in %s", strings.ReplaceAll(unmerged, "\n", ", "))
	}
	if merging(folder) {
		return errors.New("the agent resolved the conflicts but did not commit the merge")
	}
	if _, err := gittrack.Run(folder, "merge-base", "--is-ancestor", baseRef, "HEAD"); err != nil {
		return errors.New("after the agent's work, the Task Branch does not hold the Base Branch")
	}
	changed, err := gittrack.Run(folder, "status", "--porcelain", "--untracked-files=no")
	if err != nil {
		return err
	}
	if changed != "" {
		return errors.New("the agent left changes that it did not commit")
	}
	return nil
}

// conflictPrompt tells the agent how to resolve the conflicts of the merge that stopped in its folder.
func conflictPrompt(base, branch string) string {
	return "git merged the branch " + base + " into the branch " + branch + " in this folder, and stopped on conflicts.\n" +
		"- Resolve each conflict. Keep the changes of both sides. Do not drop the work of either side.\n" +
		"- If the project has make check or make test, run it, and fix what fails because of the merge.\n" +
		"- Stage each file, then commit the merge with git commit --no-edit.\n" +
		"- Do not push, and do not change another branch. orka checks your work and pushes it.\n"
}
