// Package runbranch makes the Run Branch of each agent Run, and joins its commits back onto the Task Branch.
package runbranch

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jasondilworth56/orka/internal/gittrack"
	"github.com/jasondilworth56/orka/internal/run"
	"github.com/jasondilworth56/orka/internal/settings"
	"github.com/jasondilworth56/orka/internal/worktree"
)

// Prefix holds each Run Branch, apart from the Task Branches under orka/.
// git cannot hold orka/32 and orka/32/build-1 at the same time, because one ref would be a file and the other a folder.
const Prefix = "orka-runs/"

const localRefs = "refs/heads/"

// ErrConflict is the error of a Join that stopped on a conflict. The Run Branch is as it was before the Join.
var ErrConflict = errors.New("the commits of the Run conflict with the Task Branch")

// ErrLosesJoins is the error of a Join whose Run Branch rewrote the Task Branch and would drop the commits of a later join.
var ErrLosesJoins = errors.New("the Run rewrote commits of the Task Branch and does not hold the commits that joined after it started")

// ErrNoStart is the error of StartCommit when git did not record where the Run Branch was made from.
var ErrNoStart = errors.New("git has no record of the commit that the Run Branch started from")

// Name gives the Run Branch of a Run, such as orka-runs/32/build-1.
func Name(runID string) (string, error) {
	relative, err := run.FilePath(runID, "")
	if err != nil {
		return "", err
	}
	name := Prefix + relative
	if err := settings.CheckBranchName(name); err != nil {
		return "", fmt.Errorf("the Run Branch: %w", err)
	}
	return name, nil
}

// Make makes the Run Branch of a Run from the tip of the Task Branch, and gives its name.
// It fails if the Run Branch exists, because Run numbers do not repeat.
func Make(projectFolder, runID, taskBranch string) (string, error) {
	name, err := Name(runID)
	if err != nil {
		return "", err
	}
	_, err = gittrack.Run(projectFolder, "branch", "--no-track", name, localRefs+taskBranch)
	return name, err
}

// Join puts the commits of the Run Branch in the Worktree of the Run on the Task Branch. It gives true if it replaced the
// Task Branch with a Run Branch that rewrote it, so the caller pushes with a lease and not as a fast-forward.
// A Run Branch that holds its Start Commit is rebased onto the Task Branch. A rewrite takes the place of the Task Branch,
// but only if it holds each later join. A rebase would replay the rewritten commits on top of the commits they replace.
func Join(projectFolder, runID, taskBranch string) (bool, error) {
	name, err := Name(runID)
	if err != nil {
		return false, err
	}
	relative, err := worktree.RelativePath(runID)
	if err != nil {
		return false, err
	}
	folder := filepath.Join(projectFolder, relative)
	if err := checkJoinable(projectFolder, folder, name, taskBranch); err != nil {
		return false, err
	}
	before, err := gittrack.Run(projectFolder, "rev-parse", "--verify", localRefs+taskBranch)
	if err != nil {
		return false, err
	}
	rewrites, err := Rewrites(projectFolder, runID)
	if err != nil {
		return false, err
	}
	if rewrites {
		return true, replace(projectFolder, runID, taskBranch, before)
	}
	if err := rebase(folder, before); err != nil {
		return false, err
	}
	after, err := gittrack.Run(folder, "rev-parse", "--verify", "HEAD")
	if err != nil || after == before {
		return false, err
	}
	return false, moveTaskBranch(projectFolder, taskBranch, after, before)
}

// replace moves the Task Branch from before to the tip of a Run Branch that rewrote it, if it loses no later join.
func replace(projectFolder, runID, taskBranch, before string) error {
	lost, err := LostJoins(projectFolder, runID, before)
	if err != nil {
		return err
	}
	if len(lost) > 0 {
		return fmt.Errorf("%w: %s", ErrLosesJoins, strings.Join(lost, ", "))
	}
	name, err := Name(runID)
	if err != nil {
		return err
	}
	tip, err := gittrack.Run(projectFolder, "rev-parse", "--verify", localRefs+name)
	if err != nil {
		return err
	}
	return moveTaskBranch(projectFolder, taskBranch, tip, before)
}

// moveTaskBranch moves the Task Branch to the commit. git moves it only if it is still at before,
// so a commit that a person or a parallel join made meanwhile is not lost.
func moveTaskBranch(projectFolder, taskBranch, commit, before string) error {
	_, err := gittrack.Run(projectFolder, "update-ref", localRefs+taskBranch, commit, before)
	return err
}

// checkJoinable refuses a Join that would leave a checkout stale or join the wrong branch.
func checkJoinable(projectFolder, folder, runBranch, taskBranch string) error {
	checkedOut, err := worktree.CheckedOutIn(projectFolder, taskBranch)
	if err != nil {
		return err
	}
	if checkedOut != "" {
		return fmt.Errorf("%s has the Task Branch %s checked out: check out another branch there, so orka can move it", checkedOut, taskBranch)
	}
	head, err := gittrack.Run(folder, "symbolic-ref", "--quiet", "HEAD")
	if err != nil || head != localRefs+runBranch {
		return fmt.Errorf("the Worktree %s does not have the Run Branch %s checked out", folder, runBranch)
	}
	return nil
}

// StartCommit gives the Start Commit of the Run: the Task Branch tip at the time orka made the Run Branch.
// It is the oldest entry of the reflog of the Run Branch. It gives ErrNoStart if that entry is not the one that made the
// branch, such as when core.logAllRefUpdates is off or git expired the oldest entries.
func StartCommit(projectFolder, runID string) (string, error) {
	name, err := Name(runID)
	if err != nil {
		return "", err
	}
	output, err := gittrack.Run(projectFolder, "log", "--walk-reflogs", "--format=%H %gs", localRefs+name)
	if err != nil {
		return "", err
	}
	lines := strings.Split(output, "\n")
	commit, subject, _ := strings.Cut(lines[len(lines)-1], " ")
	if commit == "" || !strings.HasPrefix(subject, "branch: Created from") {
		return "", fmt.Errorf("%w: %s", ErrNoStart, name)
	}
	return commit, nil
}

// Rewrites reports whether the Run Branch no longer holds its Start Commit. If git has no Start Commit for it,
// it reports false, so the Run Branch joins by a rebase as if it had not rewritten the Task Branch.
func Rewrites(projectFolder, runID string) (bool, error) {
	start, err := StartCommit(projectFolder, runID)
	if errors.Is(err, ErrNoStart) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	name, err := Name(runID)
	if err != nil {
		return false, err
	}
	shared, err := gittrack.Run(projectFolder, "merge-base", start, localRefs+name)
	if err != nil {
		return false, err
	}
	return shared != start, nil
}

// LostJoins gives each commit that joined the Task Branch after the Run started, up to taskTip, whose change the
// Run Branch does not hold. A commit that the agent cherry-picked counts as held.
func LostJoins(projectFolder, runID, taskTip string) ([]string, error) {
	start, err := StartCommit(projectFolder, runID)
	if err != nil {
		return nil, err
	}
	name, err := Name(runID)
	if err != nil {
		return nil, err
	}
	output, err := gittrack.Run(projectFolder, "cherry", localRefs+name, taskTip, start)
	if err != nil {
		return nil, err
	}
	var lost []string
	for line := range strings.Lines(output) {
		if commit, missing := strings.CutPrefix(strings.TrimSpace(line), "+ "); missing {
			lost = append(lost, commit)
		}
	}
	return lost, nil
}

// Exists reports whether the Run has a Run Branch. A rebase Run and a Run of a program have none.
func Exists(projectFolder, runID string) bool {
	name, err := Name(runID)
	if err != nil {
		return false
	}
	_, err = gittrack.Run(projectFolder, "rev-parse", "--verify", "--quiet", localRefs+name)
	return err == nil
}

// rebase rebases the branch in the folder onto the commit. If the rebase stops on a conflict, it puts the branch back.
// git refuses to rebase over changes that are not committed, so such changes are never lost.
func rebase(folder, onto string) error {
	_, err := gittrack.Run(folder, "rebase", "--no-autostash", onto)
	if err == nil {
		return nil
	}
	if _, abortErr := gittrack.Run(folder, "rebase", "--abort"); abortErr != nil {
		return err
	}
	return fmt.Errorf("%w: %w", ErrConflict, err)
}

// Delete deletes a joined Run Branch. It refuses one with a commit that into does not hold, by Joined.
func Delete(projectFolder, runID, into string) error {
	name, err := Name(runID)
	if err != nil {
		return err
	}
	joined, err := Joined(projectFolder, runID, into)
	if err != nil {
		return err
	}
	if !joined {
		return fmt.Errorf("the commits of %s are not on %s", name, strings.TrimPrefix(into, localRefs))
	}
	_, err = gittrack.Run(projectFolder, "branch", "--delete", "--force", name)
	return err
}

// Joined reports whether into, a branch or a full ref, holds each commit of the Run Branch, or a commit with the same change.
// A join rebases the commits, so they get new IDs, and only their changes can show that they joined.
func Joined(projectFolder, runID, into string) (bool, error) {
	name, err := Name(runID)
	if err != nil {
		return false, err
	}
	return gittrack.Holds(projectFolder, into, localRefs+name)
}

// Left gives the Run ID of each Run Branch that exists, in order.
func Left(projectFolder string) ([]string, error) {
	output, err := gittrack.Run(projectFolder, "for-each-ref", "--format=%(refname)", localRefs+Prefix)
	if err != nil {
		return nil, err
	}
	var ids []string
	for ref := range strings.Lines(output) {
		id := strings.TrimPrefix(strings.TrimSpace(ref), localRefs+Prefix)
		if _, _, _, err := run.ParseID(id); err == nil {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids, nil
}
