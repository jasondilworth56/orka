package worktree_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/jasondilworth56/orka/internal/testproject"
	"github.com/jasondilworth56/orka/internal/worktree"
)

// repoWithBranch makes a git repo with one commit on main and a Task Branch orka/7.
func repoWithBranch(t *testing.T) string {
	t.Helper()
	project := t.TempDir()
	testproject.GitRepo(t, project)
	testproject.Git(t, project, "branch", "orka/7", "main")
	return project
}

// add runs Add and fails the test if it fails.
func add(t *testing.T, project, runID string) string {
	t.Helper()
	folder, err := worktree.Add(project, runID, "orka/7")
	if err != nil {
		t.Fatal(err)
	}
	return folder
}

// TestARunGetsAWorktreeOfTheTaskBranchInTheOrkaFolder proves where the Worktree is and what it checks out.
func TestARunGetsAWorktreeOfTheTaskBranchInTheOrkaFolder(t *testing.T) {
	project := repoWithBranch(t)

	folder := add(t, project, "7/build-1")

	if folder != filepath.Join(project, ".orka", "worktrees", "7", "build-1") {
		t.Fatalf("folder = %q", folder)
	}
	if head, err := os.ReadFile(filepath.Join(folder, ".git")); err != nil || len(head) == 0 {
		t.Fatalf("%s is not a Worktree: %v", folder, err)
	}
}

// TestRemoveDeletesACleanWorktree proves that an ended Run leaves no folder behind.
func TestRemoveDeletesACleanWorktree(t *testing.T) {
	project := repoWithBranch(t)
	folder := add(t, project, "7/build-1")

	if err := worktree.Remove(project, "7/build-1"); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(folder); !os.IsNotExist(err) {
		t.Fatalf("the Worktree is still there: %v", err)
	}
}

// TestRemoveKeepsAWorktreeThatHasChangesThatAreNotCommitted proves that orka never deletes work.
func TestRemoveKeepsAWorktreeThatHasChangesThatAreNotCommitted(t *testing.T) {
	project := repoWithBranch(t)
	folder := add(t, project, "7/build-1")
	if err := os.WriteFile(filepath.Join(folder, "work.txt"), []byte("work"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := worktree.Remove(project, "7/build-1"); err == nil {
		t.Fatal("Remove removed a Worktree with work that is not committed")
	}

	if _, err := os.Stat(filepath.Join(folder, "work.txt")); err != nil {
		t.Fatal(err)
	}
}

// TestCheckedOutInNamesTheWorktreeThatHasTheBranch proves how orka finds a worktree that would go stale if a branch moved.
func TestCheckedOutInNamesTheWorktreeThatHasTheBranch(t *testing.T) {
	project := repoWithBranch(t)
	add(t, project, "7/build-1")

	folder, err := worktree.CheckedOutIn(project, "orka/7")
	if err != nil {
		t.Fatal(err)
	}
	resolved, _ := filepath.EvalSymlinks(filepath.Join(project, ".orka", "worktrees", "7", "build-1"))
	if folder != resolved {
		t.Fatalf("folder = %q", folder)
	}
}

// TestCheckedOutInGivesNothingForABranchThatNoWorktreeHas proves that a branch with no checkout is free to move.
func TestCheckedOutInGivesNothingForABranchThatNoWorktreeHas(t *testing.T) {
	project := repoWithBranch(t)

	if folder, err := worktree.CheckedOutIn(project, "orka/7"); err != nil || folder != "" {
		t.Fatalf("folder = %q, %v", folder, err)
	}
}

// TestRemoveEmptyFoldersRemovesTheFolderOfATaskWithNoWorktreeAndKeepsTheOthers proves that no empty Task folder stays behind.
func TestRemoveEmptyFoldersRemovesTheFolderOfATaskWithNoWorktreeAndKeepsTheOthers(t *testing.T) {
	project := repoWithBranch(t)
	add(t, project, "7/build-1")
	if err := worktree.Remove(project, "7/build-1"); err != nil {
		t.Fatal(err)
	}
	testproject.Git(t, project, "branch", "orka/8", "main")
	if _, err := worktree.Add(project, "8/build-1", "orka/8"); err != nil {
		t.Fatal(err)
	}

	if err := worktree.RemoveEmptyFolders(project); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(filepath.Join(project, ".orka", "worktrees", "7")); !os.IsNotExist(err) {
		t.Fatal("the empty folder of Task 7 is still there")
	}
	if !worktree.Exists(project, "8/build-1") {
		t.Fatal("the Worktree of Task 8 is gone")
	}
}
