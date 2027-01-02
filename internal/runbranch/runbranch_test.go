package runbranch_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jasondilworth56/orka/internal/runbranch"
	"github.com/jasondilworth56/orka/internal/testproject"
	"github.com/jasondilworth56/orka/internal/worktree"
)

const taskBranch = "orka/7"

// repo makes a git repo with one commit on main, a Task Branch orka/7 with no slug, and a git identity for rebases.
func repo(t *testing.T) string {
	t.Helper()
	project := t.TempDir()
	testproject.GitRepo(t, project)
	testproject.Git(t, project, "config", "user.name", "orka")
	testproject.Git(t, project, "config", "user.email", "orka@example.com")
	testproject.Git(t, project, "config", "commit.gpgsign", "false")
	testproject.Git(t, project, "branch", taskBranch, "main")
	return project
}

// start makes the Run Branch and the Worktree of a Run, as the loop does, and gives the Worktree folder.
func start(t *testing.T, project, runID string) string {
	t.Helper()
	name, err := runbranch.Make(project, runID, taskBranch)
	if err != nil {
		t.Fatal(err)
	}
	folder, err := worktree.Add(project, runID, name)
	if err != nil {
		t.Fatal(err)
	}
	return folder
}

// commitFile writes a file in the folder and commits it.
func commitFile(t *testing.T, folder, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(folder, name), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	testproject.Git(t, folder, "add", name)
	testproject.Git(t, folder, "commit", "--quiet", "--message", "add "+name)
}

// gitOutput runs git in the folder and gives its output with no space at the ends.
func gitOutput(t *testing.T, folder string, args ...string) string {
	t.Helper()
	output, err := exec.Command("git", append([]string{"-C", folder}, args...)...).Output() //nolint:gosec // The test gives the arguments.
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return strings.TrimSpace(string(output))
}

// join runs Join and fails the test if it fails.
func join(t *testing.T, project, runID string) {
	t.Helper()
	if _, err := runbranch.Join(project, runID, taskBranch); err != nil {
		t.Fatal(err)
	}
}

// TestADoneRunsCommitsReachTheTaskBranch proves the first acceptance criterion of the join.
func TestADoneRunsCommitsReachTheTaskBranch(t *testing.T) {
	project := repo(t)
	folder := start(t, project, "7/build-1")
	commitFile(t, folder, "work.txt", "work")

	join(t, project, "7/build-1")

	if gitOutput(t, project, "show", taskBranch+":work.txt") != "work" {
		t.Fatal("work.txt is not on the Task Branch")
	}
}

// TestTwoRunsFromOneTipJoinOneAfterTheOther proves that the second Run's commits go on top of the first Run's commits.
func TestTwoRunsFromOneTipJoinOneAfterTheOther(t *testing.T) {
	project := repo(t)
	first, second := start(t, project, "7/build-1"), start(t, project, "7/docs-1")
	commitFile(t, first, "code.txt", "code")
	commitFile(t, second, "docs.txt", "docs")

	join(t, project, "7/build-1")
	join(t, project, "7/docs-1")

	subjects := gitOutput(t, project, "log", "--format=%s", "main.."+taskBranch)
	if subjects != "add docs.txt\nadd code.txt" {
		t.Fatalf("the Task Branch has %q", subjects)
	}
}

// TestAConflictLeavesBothBranchesAsTheyWere proves that a Join that cannot finish loses nothing.
func TestAConflictLeavesBothBranchesAsTheyWere(t *testing.T) {
	project := repo(t)
	first, second := start(t, project, "7/build-1"), start(t, project, "7/docs-1")
	commitFile(t, first, "same.txt", "first")
	commitFile(t, second, "same.txt", "second")
	join(t, project, "7/build-1")
	taskTip, runTip := gitOutput(t, project, "rev-parse", taskBranch), gitOutput(t, project, "rev-parse", "orka-runs/7/docs-1")

	_, err := runbranch.Join(project, "7/docs-1", taskBranch)

	if !errors.Is(err, runbranch.ErrConflict) {
		t.Fatalf("err = %v", err)
	}
	if gitOutput(t, project, "rev-parse", taskBranch) != taskTip || gitOutput(t, project, "rev-parse", "orka-runs/7/docs-1") != runTip {
		t.Fatal("a branch moved")
	}
}

// TestARunWithNoCommitsLeavesTheTaskBranchAsItWas proves that a Run that only reads changes nothing.
func TestARunWithNoCommitsLeavesTheTaskBranchAsItWas(t *testing.T) {
	project := repo(t)
	start(t, project, "7/review-1")
	before := gitOutput(t, project, "rev-parse", taskBranch)

	join(t, project, "7/review-1")

	if gitOutput(t, project, "rev-parse", taskBranch) != before {
		t.Fatal("the Task Branch moved")
	}
}

// TestAWorktreeWithChangesThatAreNotCommittedDoesNotJoin proves that orka never joins over work that it could lose.
func TestAWorktreeWithChangesThatAreNotCommittedDoesNotJoin(t *testing.T) {
	project := repo(t)
	first, second := start(t, project, "7/build-1"), start(t, project, "7/docs-1")
	commitFile(t, first, "code.txt", "code")
	join(t, project, "7/build-1")
	commitFile(t, second, "docs.txt", "docs")
	if err := os.WriteFile(filepath.Join(second, "docs.txt"), []byte("more"), 0o600); err != nil {
		t.Fatal(err)
	}
	before := gitOutput(t, project, "rev-parse", taskBranch)

	if _, err := runbranch.Join(project, "7/docs-1", taskBranch); err == nil {
		t.Fatal("Join joined over changes that are not committed")
	}

	if gitOutput(t, project, "rev-parse", taskBranch) != before {
		t.Fatal("the Task Branch moved")
	}
}

// TestTheTaskBranchDoesNotMoveWhenAPersonHasItCheckedOut proves that orka does not leave a person's files out of date.
func TestTheTaskBranchDoesNotMoveWhenAPersonHasItCheckedOut(t *testing.T) {
	project := repo(t)
	folder := start(t, project, "7/build-1")
	commitFile(t, folder, "work.txt", "work")
	testproject.Git(t, project, "checkout", "--quiet", taskBranch)
	before := gitOutput(t, project, "rev-parse", taskBranch)

	if _, err := runbranch.Join(project, "7/build-1", taskBranch); err == nil {
		t.Fatal("Join moved a branch that a person has checked out")
	}

	if gitOutput(t, project, "rev-parse", taskBranch) != before {
		t.Fatal("the Task Branch moved")
	}
}

// TestTheTaskBranchDoesNotMoveWhenItChangedDuringTheJoin proves that a commit that a person makes during a Join is not lost.
func TestTheTaskBranchDoesNotMoveWhenItChangedDuringTheJoin(t *testing.T) {
	project := repo(t)
	first, second := start(t, project, "7/build-1"), start(t, project, "7/docs-1")
	commitFile(t, first, "code.txt", "code")
	join(t, project, "7/build-1")
	commitFile(t, second, "docs.txt", "docs")
	// git runs post-rewrite after the rebase and before orka moves the Task Branch.
	hook := "#!/bin/sh\nunset $(git rev-parse --local-env-vars)\ncd " + project + "\n" +
		"git update-ref refs/heads/" + taskBranch + " $(git commit-tree -p " + taskBranch + " -m person " + taskBranch + "^{tree})\n"
	if err := os.WriteFile(filepath.Join(project, ".git", "hooks", "post-rewrite"), []byte(hook), 0o700); err != nil { //nolint:gosec // A hook must be executable.
		t.Fatal(err)
	}

	if _, err := runbranch.Join(project, "7/docs-1", taskBranch); err == nil {
		t.Fatal("Join moved a Task Branch that changed during the join")
	}

	if gitOutput(t, project, "log", "-1", "--format=%s", taskBranch) != "person" {
		t.Fatal("the person's commit is not on the Task Branch")
	}
}

// TestDeleteRefusesARunBranchWhoseCommitsAreNotOnTheTaskBranch proves that orka never deletes work that did not join.
func TestDeleteRefusesARunBranchWhoseCommitsAreNotOnTheTaskBranch(t *testing.T) {
	project := repo(t)
	folder := start(t, project, "7/build-1")
	commitFile(t, folder, "work.txt", "work")
	if err := worktree.Remove(project, "7/build-1"); err != nil {
		t.Fatal(err)
	}

	if err := runbranch.Delete(project, "7/build-1", taskBranch); err == nil {
		t.Fatal("Delete deleted a Run Branch that did not join")
	}
}

// TestDeleteDeletesAJoinedRunBranch proves that a joined Run leaves no branch behind.
func TestDeleteDeletesAJoinedRunBranch(t *testing.T) {
	project := repo(t)
	folder := start(t, project, "7/build-1")
	commitFile(t, folder, "work.txt", "work")
	join(t, project, "7/build-1")
	if err := worktree.Remove(project, "7/build-1"); err != nil {
		t.Fatal(err)
	}

	if err := runbranch.Delete(project, "7/build-1", taskBranch); err != nil {
		t.Fatal(err)
	}

	if left, err := runbranch.Left(project); err != nil || len(left) != 0 {
		t.Fatalf("left = %v, %v", left, err)
	}
}

// TestARunBranchDoesNotClashWithATaskBranchThatHasNoSlug proves that orka-runs/7/build-1 and orka/7 can both exist.
func TestARunBranchDoesNotClashWithATaskBranchThatHasNoSlug(t *testing.T) {
	project := repo(t)

	name, err := runbranch.Make(project, "7/build-1", taskBranch)

	if err != nil || name != "orka-runs/7/build-1" {
		t.Fatalf("name = %q, %v", name, err)
	}
}

// TestLeftGivesTheRunIDOfEachRunBranch proves how orka finds Run Branches that a stopped copy did not join.
func TestLeftGivesTheRunIDOfEachRunBranch(t *testing.T) {
	project := repo(t)
	start(t, project, "7/docs-1")
	start(t, project, "7/build-1")

	left, err := runbranch.Left(project)

	if err != nil || !slices.Equal(left, []string{"7/build-1", "7/docs-1"}) {
		t.Fatalf("left = %v, %v", left, err)
	}
}

// TestARunBranchWhoseChangesAreOnTheTaskBranchUnderNewCommitsIsJoined proves that a rebased join still counts as joined.
func TestARunBranchWhoseChangesAreOnTheTaskBranchUnderNewCommitsIsJoined(t *testing.T) {
	project := repo(t)
	folder := start(t, project, "7/build-1")
	commitFile(t, folder, "work.txt", "work")
	other := start(t, project, "7/docs-1")
	commitFile(t, other, "docs.txt", "docs")
	join(t, project, "7/docs-1")
	testproject.Git(t, other, "cherry-pick", "orka-runs/7/build-1")
	join(t, project, "7/docs-1")

	joined, err := runbranch.Joined(project, "7/build-1", taskBranch)

	if err != nil || !joined {
		t.Fatalf("joined = %v, %v", joined, err)
	}
}

// TestARunBranchWithACommitThatTheTaskBranchDoesNotHaveIsNotJoined proves the rule that keeps work that did not join.
func TestARunBranchWithACommitThatTheTaskBranchDoesNotHaveIsNotJoined(t *testing.T) {
	project := repo(t)
	folder := start(t, project, "7/build-1")
	commitFile(t, folder, "work.txt", "work")

	joined, err := runbranch.Joined(project, "7/build-1", taskBranch)

	if err != nil || joined {
		t.Fatalf("joined = %v, %v", joined, err)
	}
}

// rewriteTaskBranch joins a Run that adds shared.txt, then starts a second Run that puts the same change on main again,
// as an agent does when it splits or squashes a commit that is already on the Task Branch. It gives the second Worktree.
func rewriteTaskBranch(t *testing.T, project string) string {
	t.Helper()
	first := start(t, project, "7/build-1")
	commitFile(t, first, "shared.txt", "first")
	join(t, project, "7/build-1")
	rewriter := start(t, project, "7/build-2")
	testproject.Git(t, rewriter, "reset", "--quiet", "--hard", "main")
	commitFile(t, rewriter, "shared.txt", "changed")
	return rewriter
}

// TestARunThatRewritesTheTaskBranchReplacesItWhenNothingJoinedAfterItStarted proves the Task 109 case: a Run can split
// or squash commits on the Task Branch.
func TestARunThatRewritesTheTaskBranchReplacesItWhenNothingJoinedAfterItStarted(t *testing.T) {
	project := repo(t)
	rewriteTaskBranch(t, project)
	runTip := gitOutput(t, project, "rev-parse", "orka-runs/7/build-2")

	replaced, err := runbranch.Join(project, "7/build-2", taskBranch)

	if err != nil || !replaced {
		t.Fatalf("replaced = %v, %v", replaced, err)
	}
	if gitOutput(t, project, "rev-parse", taskBranch) != runTip {
		t.Fatal("the Task Branch is not at the tip of the Run Branch")
	}
}

// TestARunThatRewritesTheTaskBranchIsRefusedWhenItLosesALaterJoin proves that a rewrite cannot drop the work of a parallel Run.
func TestARunThatRewritesTheTaskBranchIsRefusedWhenItLosesALaterJoin(t *testing.T) {
	project := repo(t)
	rewriteTaskBranch(t, project)
	parallel := start(t, project, "7/docs-1")
	commitFile(t, parallel, "docs.txt", "docs")
	join(t, project, "7/docs-1")
	taskTip := gitOutput(t, project, "rev-parse", taskBranch)

	_, err := runbranch.Join(project, "7/build-2", taskBranch)

	if !errors.Is(err, runbranch.ErrLosesJoins) || !strings.Contains(err.Error(), taskTip) {
		t.Fatalf("err = %v", err)
	}
	if gitOutput(t, project, "rev-parse", taskBranch) != taskTip {
		t.Fatal("the Task Branch moved")
	}
}

// TestALaterJoinThatTheRewritingRunCherryPickedCountsAsHeld proves how an agent keeps the work of a parallel Run.
func TestALaterJoinThatTheRewritingRunCherryPickedCountsAsHeld(t *testing.T) {
	project := repo(t)
	rewriter := rewriteTaskBranch(t, project)
	parallel := start(t, project, "7/docs-1")
	commitFile(t, parallel, "docs.txt", "docs")
	join(t, project, "7/docs-1")
	testproject.Git(t, rewriter, "cherry-pick", taskBranch)

	lost, err := runbranch.LostJoins(project, "7/build-2", taskBranch)

	if err != nil || len(lost) != 0 {
		t.Fatalf("lost = %v, %v", lost, err)
	}
}

// TestARunBranchWithNoReflogJoinsByARebase proves that a Run Branch with no Start Commit joins as before,
// and does not stop each Task.
func TestARunBranchWithNoReflogJoinsByARebase(t *testing.T) {
	project := repo(t)
	testproject.Git(t, project, "config", "core.logAllRefUpdates", "false")
	folder := start(t, project, "7/build-1")
	commitFile(t, folder, "work.txt", "work")

	replaced, err := runbranch.Join(project, "7/build-1", taskBranch)

	if err != nil || replaced || gitOutput(t, project, "show", taskBranch+":work.txt") != "work" {
		t.Fatalf("replaced = %v, %v", replaced, err)
	}
}

// TestARunThatRewritesOnlyItsOwnCommitsStillJoins proves that a Run that tidies its own work joins by a rebase.
func TestARunThatRewritesOnlyItsOwnCommitsStillJoins(t *testing.T) {
	project := repo(t)
	folder := start(t, project, "7/build-1")
	commitFile(t, folder, "work.txt", "first draft")
	testproject.Git(t, folder, "commit", "--quiet", "--amend", "--message", "add work.txt")

	_, err := runbranch.Join(project, "7/build-1", taskBranch)

	if err != nil || gitOutput(t, project, "show", taskBranch+":work.txt") != "first draft" {
		t.Fatalf("err = %v", err)
	}
}
