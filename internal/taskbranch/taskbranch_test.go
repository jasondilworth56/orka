package taskbranch_test

import (
	"os/exec"
	"strings"
	"testing"

	"github.com/jasondilworth56/orka/internal/task"
	"github.com/jasondilworth56/orka/internal/taskbranch"
	"github.com/jasondilworth56/orka/internal/testproject"
)

// repo makes a git repo with one commit on main.
func repo(t *testing.T) string {
	t.Helper()
	project := t.TempDir()
	testproject.GitRepo(t, project)
	return project
}

// ensure runs Ensure with main as the Base Branch and fails the test if it fails.
func ensure(t *testing.T, project string, owner task.Task) string {
	t.Helper()
	name, err := taskbranch.Ensure(project, "main", owner)
	if err != nil {
		t.Fatal(err)
	}
	return name
}

// commitOf gives the commit that a ref points at.
func commitOf(t *testing.T, project, ref string) string {
	t.Helper()
	output, err := exec.Command("git", "-C", project, "rev-parse", ref).Output() //nolint:gosec // The test gives the arguments.
	if err != nil {
		t.Fatalf("git rev-parse %s: %v", ref, err)
	}
	return strings.TrimSpace(string(output))
}

// TestTwoTasksWithTheSameTitleGetDifferentBranchNames proves that the Task ID keeps the names apart.
func TestTwoTasksWithTheSameTitleGetDifferentBranchNames(t *testing.T) {
	project := repo(t)

	first := ensure(t, project, task.Task{ID: "7", Title: "Fix login"})
	second := ensure(t, project, task.Task{ID: "8", Title: "Fix login"})

	if first != "orka/7-fix-login" || second != "orka/8-fix-login" {
		t.Fatalf("names = %q and %q", first, second)
	}
}

// TestTheTaskKeepsItsFirstBranchNameAfterTheTitleChanges proves that a new title does not give a Task a second branch.
func TestTheTaskKeepsItsFirstBranchNameAfterTheTitleChanges(t *testing.T) {
	project := repo(t)
	ensure(t, project, task.Task{ID: "7", Title: "Fix login"})

	name := ensure(t, project, task.Task{ID: "7", Title: "Mend the sign-in page"})

	if name != "orka/7-fix-login" {
		t.Fatalf("name = %q", name)
	}
}

// TestTask3DoesNotFindTheBranchOfTask30 proves that one ID that starts another ID does not take its branch.
func TestTask3DoesNotFindTheBranchOfTask30(t *testing.T) {
	project := repo(t)
	ensure(t, project, task.Task{ID: "30", Title: "Thirty"})

	name := ensure(t, project, task.Task{ID: "3", Title: "Three"})

	if name != "orka/3-three" {
		t.Fatalf("name = %q", name)
	}
}

// TestAMarkdownTaskGetsItsIDAsTheBranchName proves that an ID that is not a number gets no slug.
func TestAMarkdownTaskGetsItsIDAsTheBranchName(t *testing.T) {
	if name := taskbranch.Name(task.Task{ID: "fix-login", Title: "Fix the login page"}); name != "orka/fix-login" {
		t.Fatalf("name = %q", name)
	}
}

// TestATitleWithNoLettersOrDigitsGivesOnlyTheID proves that an empty slug leaves no hyphen at the end.
func TestATitleWithNoLettersOrDigitsGivesOnlyTheID(t *testing.T) {
	if name := taskbranch.Name(task.Task{ID: "12", Title: "Ελληνικά !!"}); name != "orka/12" {
		t.Fatalf("name = %q", name)
	}
}

// TestALongTitleIsCutAtAHyphen proves that the slug stops at a word end and holds no more than 40 characters.
func TestALongTitleIsCutAtAHyphen(t *testing.T) {
	name := taskbranch.Name(task.Task{ID: "30", Title: "Git: Task Branches with readable names, and a Worktree for each Run"})

	if name != "orka/30-git-task-branches-with-readable-names" {
		t.Fatalf("name = %q", name)
	}
}

// TestTheTaskBranchStartsFromTheBaseBranch proves that a new Task Branch starts at the Base Branch's latest commit.
func TestTheTaskBranchStartsFromTheBaseBranch(t *testing.T) {
	project := repo(t)

	name := ensure(t, project, task.Task{ID: "7", Title: "Fix login"})

	if commitOf(t, project, name) != commitOf(t, project, "main") {
		t.Fatalf("%s does not start at main", name)
	}
}

// TestTheTaskBranchOfOriginIsUsedWhenTheLocalOneIsMissing proves that a Task Branch from another machine is not made again.
func TestTheTaskBranchOfOriginIsUsedWhenTheLocalOneIsMissing(t *testing.T) {
	origin := repo(t)
	testproject.Git(t, origin, "branch", "orka/7-old-title", "main")
	project := t.TempDir()
	testproject.Git(t, project, "clone", "--quiet", origin, ".")

	name := ensure(t, project, task.Task{ID: "7", Title: "New title"})

	if name != "orka/7-old-title" || commitOf(t, project, "refs/heads/"+name) != commitOf(t, project, "origin/"+name) {
		t.Fatalf("name = %q", name)
	}
}

// TestPushPutsTheTaskBranchOnOrigin proves that joined commits reach origin.
func TestPushPutsTheTaskBranchOnOrigin(t *testing.T) {
	origin := t.TempDir()
	testproject.Git(t, origin, "init", "--quiet", "--bare")
	project := repo(t)
	testproject.Git(t, project, "remote", "add", "origin", origin)
	name := ensure(t, project, task.Task{ID: "7", Title: "Fix login"})

	if err := taskbranch.Push(project, name); err != nil {
		t.Fatal(err)
	}

	if commitOf(t, origin, "refs/heads/"+name) != commitOf(t, project, name) {
		t.Fatalf("origin does not have %s", name)
	}
}

// TestPushDoesNothingInARepoWithNoOrigin proves that a local-only project needs no remote.
func TestPushDoesNothingInARepoWithNoOrigin(t *testing.T) {
	project := repo(t)
	name := ensure(t, project, task.Task{ID: "7", Title: "Fix login"})

	if err := taskbranch.Push(project, name); err != nil {
		t.Fatal(err)
	}
}
