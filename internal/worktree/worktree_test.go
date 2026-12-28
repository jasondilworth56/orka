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

// TestAddRemovesACleanWorktreeThatAnEarlierCopyLeftOnTheTaskBranch proves that a Worktree left by a crash does not block the Task.
func TestAddRemovesACleanWorktreeThatAnEarlierCopyLeftOnTheTaskBranch(t *testing.T) {
	project := repoWithBranch(t)
	left := add(t, project, "7/design-1")

	add(t, project, "7/build-1")

	if _, err := os.Stat(left); !os.IsNotExist(err) {
		t.Fatalf("the left Worktree is still there: %v", err)
	}
}

// TestAddFailsWhenALeftWorktreeHasChangesThatAreNotCommitted proves that the next Run waits until a person deals with the work.
func TestAddFailsWhenALeftWorktreeHasChangesThatAreNotCommitted(t *testing.T) {
	project := repoWithBranch(t)
	left := add(t, project, "7/design-1")
	if err := os.WriteFile(filepath.Join(left, "work.txt"), []byte("work"), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := worktree.Add(project, "7/build-1", "orka/7"); err == nil {
		t.Fatal("Add removed a Worktree with work that is not committed")
	}
}
