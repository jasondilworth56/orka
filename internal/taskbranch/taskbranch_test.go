package taskbranch_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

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

// sshRemote gives the project an origin that git reaches through a fake ssh, which runs the shell script.
func sshRemote(t *testing.T, project, script string) string {
	t.Helper()
	fakeSSH := filepath.Join(t.TempDir(), "ssh")
	if err := os.WriteFile(fakeSSH, []byte("#!/bin/sh\n"+script+"\n"), 0o700); err != nil { //nolint:gosec // The fake ssh must run.
		t.Fatal(err)
	}
	t.Setenv("GIT_SSH_COMMAND", fakeSSH)
	testproject.Git(t, project, "remote", "add", "origin", "ssh://orka.invalid/repo.git")
	return ensure(t, project, task.Task{ID: "7", Title: "Fix login"})
}

// TestPushStopsSSHFromAskingOnTheTerminal proves that ssh never asks for a password or a host key in orka's terminal.
func TestPushStopsSSHFromAskingOnTheTerminal(t *testing.T) {
	project := repo(t)
	seen := filepath.Join(t.TempDir(), "ssh.args")
	name := sshRemote(t, project, `echo "$@" > `+seen+`; exit 255`)

	if err := taskbranch.Push(project, name); err == nil {
		t.Fatal("Push gave no error")
	}

	args, err := os.ReadFile(seen) //nolint:gosec // The test gives the path.
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(args), "BatchMode=yes") {
		t.Fatalf("ssh args = %q", args)
	}
}

// TestPushGivesUpWhenTheRemoteDoesNotAnswer proves that a hung push cannot stop the loop.
func TestPushGivesUpWhenTheRemoteDoesNotAnswer(t *testing.T) {
	taskbranch.SetPushLimit(t, 500*time.Millisecond)
	project := repo(t)
	name := sshRemote(t, project, "exec sleep 60")

	started := time.Now()
	err := taskbranch.Push(project, name)

	if err == nil {
		t.Fatal("Push gave no error")
	}
	if waited := time.Since(started); waited > 10*time.Second {
		t.Fatalf("Push waited %s", waited)
	}
}

// TestPushKeepsTheSSHCommandFromTheGitConfig proves that BatchMode does not throw away the person's own ssh setup.
func TestPushKeepsTheSSHCommandFromTheGitConfig(t *testing.T) {
	project := repo(t)
	seen := filepath.Join(t.TempDir(), "ssh.args")
	name := sshRemote(t, project, `echo "$@" > `+seen+`; exit 255`)
	testproject.Git(t, project, "config", "core.sshCommand", os.Getenv("GIT_SSH_COMMAND")+" -i my-key")
	t.Setenv("GIT_SSH_COMMAND", "")

	if err := taskbranch.Push(project, name); err == nil {
		t.Fatal("Push gave no error")
	}

	args, err := os.ReadFile(seen) //nolint:gosec // The test gives the path.
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(args), "-i my-key -o BatchMode=yes") {
		t.Fatalf("ssh args = %q", args)
	}
}
