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

// ErrRewritten is the error of a Join whose Run Branch no longer holds the commit it began from.
var ErrRewritten = errors.New("the Run rewrote commits that are on the Task Branch")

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

// Join rebases the Run Branch in the Worktree of the Run onto the Task Branch, and moves the Task Branch to the result.
func Join(projectFolder, runID, taskBranch string) error {
	name, err := Name(runID)
	if err != nil {
		return err
	}
	relative, err := worktree.RelativePath(runID)
	if err != nil {
		return err
	}
	folder := filepath.Join(projectFolder, relative)
	if err := checkJoinable(projectFolder, folder, name, taskBranch); err != nil {
		return err
	}
	if err := checkKeepsStart(projectFolder, name); err != nil {
		return err
	}
	before, err := gittrack.Run(projectFolder, "rev-parse", "--verify", localRefs+taskBranch)
	if err != nil {
		return err
	}
	if err := rebase(folder, before); err != nil {
		return err
	}
	after, err := gittrack.Run(folder, "rev-parse", "--verify", "HEAD")
	if err != nil || after == before {
		return err
	}
	// git moves the branch only if it is still at before, so a commit that a person made during the join is not lost.
	_, err = gittrack.Run(projectFolder, "update-ref", localRefs+taskBranch, after, before)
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

// checkKeepsStart refuses a Run Branch that no longer holds the commit it began from. A rebase would then replay
// the rewritten commits on top of the commits they replace.
func checkKeepsStart(projectFolder, runBranch string) error {
	start, err := startOf(projectFolder, runBranch)
	if err != nil {
		return err
	}
	shared, err := gittrack.Run(projectFolder, "merge-base", start, localRefs+runBranch)
	if err != nil {
		return err
	}
	if shared != start {
		return fmt.Errorf("%w: %s no longer holds %s", ErrRewritten, runBranch, start)
	}
	return nil
}

// startOf gives the commit that a branch was made from, which is the oldest entry of its reflog.
// git lists the reflog newest first, so the oldest entry is the last line.
func startOf(projectFolder, branch string) (string, error) {
	output, err := gittrack.Run(projectFolder, "log", "-g", "--format=%H", localRefs+branch)
	if err != nil {
		return "", err
	}
	lines := strings.Split(output, "\n")
	return lines[len(lines)-1], nil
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
