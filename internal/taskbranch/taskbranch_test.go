package taskbranch_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jasondilworth56/orka/internal/settings"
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

var (
	githubSource   = settings.Source{Kind: "github"}
	markdownSource = settings.Source{Kind: "markdown"}
)

// ensure runs Ensure for a GitHub Source with main as the Base Branch and fails the test if it fails.
func ensure(t *testing.T, project string, owner task.Task) string {
	t.Helper()
	return ensureFor(t, project, githubSource, owner)
}

// ensureFor runs Ensure for the Source with main as the Base Branch and fails the test if it fails.
func ensureFor(t *testing.T, project string, source settings.Source, owner task.Task) string {
	t.Helper()
	name, err := taskbranch.Ensure(project, "main", source, owner)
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

// TestAMarkdownTaskGetsItsIDAsTheBranchName proves that a Markdown Task gets no slug, even if its ID is a number.
func TestAMarkdownTaskGetsItsIDAsTheBranchName(t *testing.T) {
	text := taskbranch.Name(markdownSource, task.Task{ID: "fix-login", Title: "Fix the login page"})
	number := taskbranch.Name(markdownSource, task.Task{ID: "7", Title: "Fix login"})

	if text != "orka/fix-login" || number != "orka/7" {
		t.Fatalf("names = %q and %q", text, number)
	}
}

// TestTaskSevenGetsItsOwnBranchWhenTheMarkdownTaskWithASlugIDGetsItsFirst proves that Task 7 does not take the branch of Task 7-fix-login.
func TestTaskSevenGetsItsOwnBranchWhenTheMarkdownTaskWithASlugIDGetsItsFirst(t *testing.T) {
	project := repo(t)
	textName := ensureFor(t, project, markdownSource, task.Task{ID: "7-fix-login", Title: "Fix login"})

	numberName := ensureFor(t, project, markdownSource, task.Task{ID: "7", Title: "Fix login"})

	if textName != "orka/7-fix-login" || numberName != "orka/7" {
		t.Fatalf("names = %q and %q", textName, numberName)
	}
}

// TestTheMarkdownTaskWithASlugIDGetsItsOwnBranchWhenTaskSevenGetsItsFirst proves that Task 7-fix-login does not take the branch of Task 7.
func TestTheMarkdownTaskWithASlugIDGetsItsOwnBranchWhenTaskSevenGetsItsFirst(t *testing.T) {
	project := repo(t)
	numberName := ensureFor(t, project, markdownSource, task.Task{ID: "7", Title: "Fix login"})

	textName := ensureFor(t, project, markdownSource, task.Task{ID: "7-fix-login", Title: "Fix login"})

	if numberName != "orka/7" || textName != "orka/7-fix-login" {
		t.Fatalf("names = %q and %q", numberName, textName)
	}
}

// TestAMarkdownTaskKeepsItsBranchAfterTheTitleChanges proves that a new title does not give a Markdown Task a second branch.
func TestAMarkdownTaskKeepsItsBranchAfterTheTitleChanges(t *testing.T) {
	project := repo(t)
	first := ensureFor(t, project, markdownSource, task.Task{ID: "7", Title: "Fix login"})

	second := ensureFor(t, project, markdownSource, task.Task{ID: "7", Title: "Mend the sign-in page"})

	if first != "orka/7" || second != first {
		t.Fatalf("names = %q and %q", first, second)
	}
}

// TestATitleWithNoLettersOrDigitsGivesOnlyTheID proves that an empty slug leaves no hyphen at the end.
func TestATitleWithNoLettersOrDigitsGivesOnlyTheID(t *testing.T) {
	if name := taskbranch.Name(githubSource, task.Task{ID: "12", Title: "Ελληνικά !!"}); name != "orka/12" {
		t.Fatalf("name = %q", name)
	}
}

// TestALongTitleIsCutAtAHyphen proves that the slug stops at a word end and holds no more than 40 characters.
func TestALongTitleIsCutAtAHyphen(t *testing.T) {
	name := taskbranch.Name(githubSource, task.Task{ID: "30", Title: "Git: Task Branches with readable names, and a Worktree for each Run"})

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

// repoWithIdentity makes a git repo with one commit on main and a git identity, so git can rebase in it.
func repoWithIdentity(t *testing.T) string {
	t.Helper()
	project := repo(t)
	testproject.Git(t, project, "config", "user.name", "orka")
	testproject.Git(t, project, "config", "user.email", "orka@example.com")
	testproject.Git(t, project, "config", "commit.gpgsign", "false")
	return project
}

// commitFile checks out the branch and commits the file with the content.
func commitFile(t *testing.T, project, branch, file, content string) {
	t.Helper()
	testproject.Git(t, project, "checkout", "--quiet", branch)
	if err := os.WriteFile(filepath.Join(project, file), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	testproject.Git(t, project, "add", file)
	testproject.Git(t, project, "commit", "--quiet", "--message", content)
	testproject.Git(t, project, "checkout", "--quiet", "main")
}

// TestRebasePutsTheTaskBranchOnTheLatestBaseBranch proves that a clean rebase moves the Task Branch and keeps its commits.
func TestRebasePutsTheTaskBranchOnTheLatestBaseBranch(t *testing.T) {
	project := repoWithIdentity(t)
	name := ensure(t, project, task.Task{ID: "7", Title: "Fix login"})
	commitFile(t, project, name, "task.txt", "task")
	commitFile(t, project, "main", "base.txt", "base")

	rebased, moved, err := taskbranch.Rebase(project, "main", githubSource, task.Task{ID: "7"})

	if err != nil || rebased != name || !moved {
		t.Fatalf("Rebase = %q, %v, %v", rebased, moved, err)
	}
	if commitOf(t, project, name+"~1") != commitOf(t, project, "main") || commitOf(t, project, name+":task.txt") == "" {
		t.Fatalf("%s is not its commit on top of main", name)
	}
}

// TestRebaseLeavesATaskBranchThatHasTheBaseBranchAsItIs proves that a Task Branch with nothing new under it does not move.
func TestRebaseLeavesATaskBranchThatHasTheBaseBranchAsItIs(t *testing.T) {
	project := repoWithIdentity(t)
	name := ensure(t, project, task.Task{ID: "7", Title: "Fix login"})
	commitFile(t, project, name, "task.txt", "task")
	before := commitOf(t, project, name)

	_, moved, err := taskbranch.Rebase(project, "main", githubSource, task.Task{ID: "7"})

	if err != nil || moved || commitOf(t, project, name) != before {
		t.Fatalf("Rebase moved = %v, err = %v", moved, err)
	}
}

// TestRebaseOnAConflictGivesErrConflictAndLeavesTheTaskBranchAsItWas proves that a failed rebase changes nothing.
func TestRebaseOnAConflictGivesErrConflictAndLeavesTheTaskBranchAsItWas(t *testing.T) {
	project := repoWithIdentity(t)
	name := ensure(t, project, task.Task{ID: "7", Title: "Fix login"})
	commitFile(t, project, name, "same.txt", "task")
	commitFile(t, project, "main", "same.txt", "base")
	before := commitOf(t, project, name)

	_, moved, err := taskbranch.Rebase(project, "main", githubSource, task.Task{ID: "7"})

	if !errors.Is(err, taskbranch.ErrConflict) || moved {
		t.Fatalf("Rebase moved = %v, err = %v", moved, err)
	}
	if commitOf(t, project, name) != before {
		t.Fatalf("%s moved", name)
	}
	if worktrees := gitList(t, project, "worktree", "list"); strings.Count(worktrees, "\n") != 0 {
		t.Fatalf("a worktree is left: %q", worktrees)
	}
}

// TestRebaseOfATaskWithNoTaskBranchDoesNothing proves that a new Task gets its Task Branch from Ensure, not from Rebase.
func TestRebaseOfATaskWithNoTaskBranchDoesNothing(t *testing.T) {
	project := repoWithIdentity(t)

	name, moved, err := taskbranch.Rebase(project, "main", githubSource, task.Task{ID: "7"})

	if name != "" || moved || err != nil {
		t.Fatalf("Rebase = %q, %v, %v", name, moved, err)
	}
}

// TestPushRebasedReplacesTheTaskBranchOnOrigin proves that a rebased Task Branch reaches origin, although it is not a fast-forward.
func TestPushRebasedReplacesTheTaskBranchOnOrigin(t *testing.T) {
	origin := t.TempDir()
	testproject.Git(t, origin, "init", "--quiet", "--bare")
	project := repoWithIdentity(t)
	testproject.Git(t, project, "remote", "add", "origin", origin)
	name := ensure(t, project, task.Task{ID: "7", Title: "Fix login"})
	commitFile(t, project, name, "task.txt", "task")
	if err := taskbranch.Push(project, name); err != nil {
		t.Fatal(err)
	}
	testproject.Git(t, project, "fetch", "--quiet", "origin")
	commitFile(t, project, "main", "base.txt", "base")
	testproject.Git(t, project, "push", "--quiet", "origin", "main")
	if _, _, err := taskbranch.Rebase(project, "main", githubSource, task.Task{ID: "7"}); err != nil {
		t.Fatal(err)
	}

	if err := taskbranch.PushRebased(project, name); err != nil {
		t.Fatal(err)
	}

	if commitOf(t, origin, "refs/heads/"+name) != commitOf(t, project, name) {
		t.Fatalf("origin does not have the rebased %s", name)
	}
}

// TestPushRebasedRefusesToDropACommitThatGitHasNotSeenOnOrigin proves the lease on the Task Branch of origin.
func TestPushRebasedRefusesToDropACommitThatGitHasNotSeenOnOrigin(t *testing.T) {
	origin := t.TempDir()
	testproject.Git(t, origin, "init", "--quiet", "--bare")
	project := repoWithIdentity(t)
	testproject.Git(t, project, "remote", "add", "origin", origin)
	name := ensure(t, project, task.Task{ID: "7", Title: "Fix login"})
	if err := taskbranch.Push(project, name); err != nil {
		t.Fatal(err)
	}
	other := t.TempDir()
	testproject.Git(t, other, "clone", "--quiet", "--branch", name, origin, ".")
	testproject.Git(t, other, "-c", "user.name=other", "-c", "user.email=other@example.com", "-c", "commit.gpgsign=false",
		"commit", "--quiet", "--allow-empty", "--message", "other")
	testproject.Git(t, other, "push", "--quiet", "origin", "HEAD:refs/heads/"+name)
	commitFile(t, project, name, "task.txt", "task")

	if err := taskbranch.PushRebased(project, name); err == nil {
		t.Fatal("PushRebased replaced a commit that git had not seen")
	}
}

// TestATaskBranchThatOriginHasMoreCommitsOfIsNotUnpushed proves that orka does not push over commits that someone else pushed.
func TestATaskBranchThatOriginHasMoreCommitsOfIsNotUnpushed(t *testing.T) {
	origin := t.TempDir()
	testproject.Git(t, origin, "init", "--quiet", "--bare")
	project := repoWithIdentity(t)
	testproject.Git(t, project, "remote", "add", "origin", origin)
	name := ensure(t, project, task.Task{ID: "7", Title: "Fix login"})
	commitFile(t, project, name, "task.txt", "task")
	if err := taskbranch.Push(project, name); err != nil {
		t.Fatal(err)
	}
	testproject.Git(t, project, "branch", "--force", name, name+"~1")

	if taskbranch.Unpushed(project, name) {
		t.Fatal("Unpushed is true for a Task Branch that origin has more commits of")
	}
}

// TestARebasedTaskBranchThatOriginDoesNotHaveIsUnpushed proves that a rebase whose push failed is found on the next pass.
func TestARebasedTaskBranchThatOriginDoesNotHaveIsUnpushed(t *testing.T) {
	origin := t.TempDir()
	testproject.Git(t, origin, "init", "--quiet", "--bare")
	project := repoWithIdentity(t)
	testproject.Git(t, project, "remote", "add", "origin", origin)
	name := ensure(t, project, task.Task{ID: "7", Title: "Fix login"})
	commitFile(t, project, name, "task.txt", "task")
	if err := taskbranch.Push(project, name); err != nil {
		t.Fatal(err)
	}
	commitFile(t, project, "main", "base.txt", "base")
	if _, _, err := taskbranch.Rebase(project, "main", githubSource, task.Task{ID: "7"}); err != nil {
		t.Fatal(err)
	}

	if !taskbranch.Unpushed(project, name) {
		t.Fatal("Unpushed is false for a rebased Task Branch that origin does not have")
	}
}

// TestRebaseOfARebasedTaskBranchPushesItOnTopOfTheBaseBranch proves that a split from a rebase by hand is repaired and pushed.
func TestRebaseOfARebasedTaskBranchPushesItOnTopOfTheBaseBranch(t *testing.T) {
	origin := t.TempDir()
	testproject.Git(t, origin, "init", "--quiet", "--bare")
	project := repoWithIdentity(t)
	testproject.Git(t, project, "remote", "add", "origin", origin)
	name := ensure(t, project, task.Task{ID: "7", Title: "Fix login"})
	commitFile(t, project, name, "task.txt", "task")
	if err := taskbranch.Push(project, name); err != nil {
		t.Fatal(err)
	}
	testproject.Git(t, project, "checkout", "--quiet", name)
	testproject.Git(t, project, "commit", "--quiet", "--amend", "--message", "rebased by hand")
	commitFile(t, project, "main", "base.txt", "base")

	rebased, moved, err := taskbranch.Rebase(project, "main", githubSource, task.Task{ID: "7"})
	if err != nil || rebased != name || !moved {
		t.Fatalf("Rebase = %q, %v, %v", rebased, moved, err)
	}
	if err := taskbranch.PushRebased(project, name); err != nil {
		t.Fatal(err)
	}

	if commitOf(t, origin, "refs/heads/"+name) != commitOf(t, project, name) {
		t.Fatalf("origin does not have the rebased %s", name)
	}
}

// TestRebaseIgnoresACommitOnOriginWhoseChangeIsOnTheBaseBranch proves that a commit on origin that the Base Branch has does not stop the rebase.
func TestRebaseIgnoresACommitOnOriginWhoseChangeIsOnTheBaseBranch(t *testing.T) {
	origin := t.TempDir()
	testproject.Git(t, origin, "init", "--quiet", "--bare")
	project := repoWithIdentity(t)
	testproject.Git(t, project, "remote", "add", "origin", origin)
	name := ensure(t, project, task.Task{ID: "7", Title: "Fix login"})
	commitFile(t, project, name, "task.txt", "task")
	commitFile(t, project, name, "other.txt", "other")
	if err := taskbranch.Push(project, name); err != nil {
		t.Fatal(err)
	}
	commitFile(t, project, "main", "task.txt", "task")
	testproject.Git(t, project, "branch", "--force", name, "main~1")
	commitFile(t, project, name, "other.txt", "other")

	rebased, _, err := taskbranch.Rebase(project, "main", githubSource, task.Task{ID: "7"})
	if err != nil || rebased != name {
		t.Fatalf("Rebase = %q, %v", rebased, err)
	}
	if err := taskbranch.PushRebased(project, name); err != nil {
		t.Fatal(err)
	}

	if commitOf(t, origin, "refs/heads/"+name) != commitOf(t, project, name) {
		t.Fatalf("origin does not have the rebased %s", name)
	}
}

// TestRebaseRefusesATaskBranchWhenOriginHasACommitThatNeitherBranchHas proves that a split with no matching change still stops the rebase.
func TestRebaseRefusesATaskBranchWhenOriginHasACommitThatNeitherBranchHas(t *testing.T) {
	origin := t.TempDir()
	testproject.Git(t, origin, "init", "--quiet", "--bare")
	project := repoWithIdentity(t)
	testproject.Git(t, project, "remote", "add", "origin", origin)
	name := ensure(t, project, task.Task{ID: "7", Title: "Fix login"})
	commitFile(t, project, name, "task.txt", "task")
	commitFile(t, project, name, "other.txt", "other")
	if err := taskbranch.Push(project, name); err != nil {
		t.Fatal(err)
	}
	testproject.Git(t, project, "branch", "--force", name, name+"~1")
	commitFile(t, project, "main", "base.txt", "base")

	_, _, err := taskbranch.Rebase(project, "main", githubSource, task.Task{ID: "7"})

	want := "origin/" + name + " has commits that the local Task Branch does not have"
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("Rebase err = %v, want %q", err, want)
	}
}

// TestRebaseRefusesATaskBranchWhenOriginHasACommitThatDiffersOnlyInWhitespace proves that whitespace counts when orka compares changes.
func TestRebaseRefusesATaskBranchWhenOriginHasACommitThatDiffersOnlyInWhitespace(t *testing.T) {
	origin := t.TempDir()
	testproject.Git(t, origin, "init", "--quiet", "--bare")
	project := repoWithIdentity(t)
	testproject.Git(t, project, "remote", "add", "origin", origin)
	name := ensure(t, project, task.Task{ID: "7", Title: "Fix login"})
	commitFile(t, project, name, "task.txt", "a\nb\n")
	commitFile(t, project, name, "task.txt", "a\n    b\n")
	if err := taskbranch.Push(project, name); err != nil {
		t.Fatal(err)
	}
	testproject.Git(t, project, "branch", "--force", name, name+"~1")
	commitFile(t, project, name, "task.txt", "a\n\tb\n")
	commitFile(t, project, "main", "base.txt", "base")

	_, _, err := taskbranch.Rebase(project, "main", githubSource, task.Task{ID: "7"})

	want := "origin/" + name + " has commits that the local Task Branch does not have"
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("Rebase err = %v, want %q", err, want)
	}
}

// TestRebaseRefusesATaskBranchWhenOriginReappliesAChangeThatLocalHasOnce proves that each local change matches one origin commit only.
func TestRebaseRefusesATaskBranchWhenOriginReappliesAChangeThatLocalHasOnce(t *testing.T) {
	origin := t.TempDir()
	testproject.Git(t, origin, "init", "--quiet", "--bare")
	project := repoWithIdentity(t)
	testproject.Git(t, project, "remote", "add", "origin", origin)
	name := ensure(t, project, task.Task{ID: "7", Title: "Fix login"})
	commitFile(t, project, name, "task.txt", "a\n")
	commitFile(t, project, name, "task.txt", "a\nx\n")
	commitFile(t, project, name, "task.txt", "a\n")
	commitFile(t, project, name, "task.txt", "a\nx\n")
	if err := taskbranch.Push(project, name); err != nil {
		t.Fatal(err)
	}
	testproject.Git(t, project, "branch", "--force", name, name+"~1")
	commitFile(t, project, "main", "base.txt", "base")
	testproject.Git(t, project, "rebase", "--quiet", "main", name)
	testproject.Git(t, project, "checkout", "--quiet", "main")
	commitFile(t, project, "main", "later.txt", "later")

	_, _, err := taskbranch.Rebase(project, "main", githubSource, task.Task{ID: "7"})

	want := "origin/" + name + " has commits that the local Task Branch does not have"
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("Rebase err = %v, want %q", err, want)
	}
}

// TestRebaseKeepsAnOriginCommitThatOrkaDidNotCheck proves that the repair push leases the origin commit that orka checked.
func TestRebaseKeepsAnOriginCommitThatOrkaDidNotCheck(t *testing.T) {
	origin := t.TempDir()
	testproject.Git(t, origin, "init", "--quiet", "--bare")
	project := repoWithIdentity(t)
	testproject.Git(t, project, "remote", "add", "origin", origin)
	name := ensure(t, project, task.Task{ID: "7", Title: "Fix login"})
	commitFile(t, project, name, "task.txt", "task")
	if err := taskbranch.Push(project, name); err != nil {
		t.Fatal(err)
	}
	testproject.Git(t, project, "checkout", "--quiet", name)
	testproject.Git(t, project, "commit", "--quiet", "--amend", "--message", "rebased by hand")
	testproject.Git(t, project, "checkout", "--quiet", "main")
	commitFile(t, project, "main", "base.txt", "base")
	other := t.TempDir()
	testproject.Git(t, other, "clone", "--quiet", "--branch", name, origin, ".")
	testproject.Git(t, other, "-c", "user.name=other", "-c", "user.email=other@example.com", "-c", "commit.gpgsign=false",
		"commit", "--quiet", "--allow-empty", "--message", "pushed by someone else")
	testproject.Git(t, other, "push", "--quiet", "origin", name)
	pushed := commitOf(t, other, "HEAD")

	_, moved, err := taskbranch.Rebase(project, "main", githubSource, task.Task{ID: "7"})

	if err == nil || moved {
		t.Fatalf("Rebase = %v, %v, want a failed push", moved, err)
	}
	if commitOf(t, origin, "refs/heads/"+name) != pushed {
		t.Fatalf("origin lost the commit that someone else pushed to %s", name)
	}
}

// mergeOnOrigin clones the Task Branch from origin, runs the git merge arguments there, and pushes the result back, as
// the code host does when it updates a pull request. It gives the commit that origin then has.
func mergeOnOrigin(t *testing.T, origin, name string, mergeArgs ...string) string {
	t.Helper()
	clone := t.TempDir()
	testproject.Git(t, clone, "clone", "--quiet", "--branch", name, origin, ".")
	testproject.Git(t, clone, "config", "user.name", "GitHub")
	testproject.Git(t, clone, "config", "user.email", "noreply@github.com")
	testproject.Git(t, clone, "config", "commit.gpgsign", "false")
	testproject.Git(t, clone, append([]string{"merge", "--quiet", "--no-ff", "--no-edit"}, mergeArgs...)...)
	testproject.Git(t, clone, "push", "--quiet", "origin", name)
	return commitOf(t, clone, "HEAD")
}

// originWithTaskBranch makes a project with a Task Branch that has one commit and is pushed, and a main that is pushed
// with one more commit. It gives the project, the bare origin and the name of the Task Branch.
func originWithTaskBranch(t *testing.T) (project, origin, name string) {
	t.Helper()
	origin = t.TempDir()
	testproject.Git(t, origin, "init", "--quiet", "--bare")
	project = repoWithIdentity(t)
	testproject.Git(t, project, "remote", "add", "origin", origin)
	name = ensure(t, project, task.Task{ID: "7", Title: "Fix login"})
	commitFile(t, project, name, "task.txt", "task")
	commitFile(t, project, "main", "base.txt", "base")
	testproject.Git(t, project, "push", "--quiet", "origin", "main")
	if err := taskbranch.Push(project, name); err != nil {
		t.Fatal(err)
	}
	return project, origin, name
}

// TestRebaseAcceptsACleanMergeOfTheBaseBranchThatOriginHas proves that the merge of the code host does not stop the rebase.
func TestRebaseAcceptsACleanMergeOfTheBaseBranchThatOriginHas(t *testing.T) {
	project, origin, name := originWithTaskBranch(t)
	mergeOnOrigin(t, origin, name, "origin/main")
	commitFile(t, project, "main", "later.txt", "later")
	testproject.Git(t, project, "push", "--quiet", "origin", "main")

	rebased, moved, err := taskbranch.Rebase(project, "main", githubSource, task.Task{ID: "7"})
	if err != nil || rebased != name || !moved {
		t.Fatalf("Rebase = %q, %v, %v", rebased, moved, err)
	}
	if err := taskbranch.PushRebased(project, name); err != nil {
		t.Fatal(err)
	}

	if commitOf(t, origin, "refs/heads/"+name) != commitOf(t, project, name) {
		t.Fatalf("origin does not have the rebased %s", name)
	}
	if gitList(t, project, "rev-list", "--merges", "main.."+name) != "" {
		t.Fatalf("the rebased %s still has the merge commit", name)
	}
}

// TestRebaseAcceptsASignedCleanMergeWhenTheGitConfigShowsSignatures proves that a signature line in the output of git show does not make a clean merge look like a change.
func TestRebaseAcceptsASignedCleanMergeWhenTheGitConfigShowsSignatures(t *testing.T) {
	project, origin, name := originWithTaskBranch(t)
	testproject.Git(t, project, "config", "log.showSignature", "true")
	signOnOrigin(t, origin, name, mergeOnOrigin(t, origin, name, "origin/main"))
	commitFile(t, project, "main", "later.txt", "later")
	testproject.Git(t, project, "push", "--quiet", "origin", "main")

	rebased, moved, err := taskbranch.Rebase(project, "main", githubSource, task.Task{ID: "7"})

	if err != nil || rebased != name || !moved {
		t.Fatalf("Rebase = %q, %v, %v", rebased, moved, err)
	}
}

// signOnOrigin gives the commit a signature header that no key can check, as the code host signs its merge commits,
// and moves the Task Branch of origin to the signed commit.
func signOnOrigin(t *testing.T, origin, name, commit string) {
	t.Helper()
	header := "gpgsig -----BEGIN PGP SIGNATURE-----\n \n iQEzBAABCAAdFiEEfake\n =abcd\n -----END PGP SIGNATURE-----\n"
	unsigned := gitList(t, origin, "cat-file", "commit", commit)
	headers, message, _ := strings.Cut(unsigned, "\n\n")
	file := filepath.Join(t.TempDir(), "signed-commit")
	if err := os.WriteFile(file, []byte(headers+"\n"+header+"\n"+message+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	signed := gitList(t, origin, "hash-object", "-t", "commit", "-w", file)
	testproject.Git(t, origin, "update-ref", "refs/heads/"+name, signed)
}

// TestRebaseRefusesAMergeCommitOnOriginThatHasAConflictFix proves that a merge with a fix can hold work, so it stops the rebase.
func TestRebaseRefusesAMergeCommitOnOriginThatHasAConflictFix(t *testing.T) {
	project, origin, name := originWithTaskBranch(t)
	commitFile(t, project, name, "shared.txt", "task")
	commitFile(t, project, "main", "shared.txt", "base")
	testproject.Git(t, project, "push", "--quiet", "origin", "main", name)
	clone := t.TempDir()
	testproject.Git(t, clone, "clone", "--quiet", "--branch", name, origin, ".")
	testproject.Git(t, clone, "config", "user.name", "person")
	testproject.Git(t, clone, "config", "user.email", "person@example.com")
	testproject.Git(t, clone, "config", "commit.gpgsign", "false")
	if err := exec.Command("git", "-C", clone, "merge", "--no-edit", "origin/main").Run(); err == nil { //nolint:gosec // The test gives the arguments.
		t.Fatal("the merge has no conflict")
	}
	if err := os.WriteFile(filepath.Join(clone, "shared.txt"), []byte("fixed by a person"), 0o600); err != nil {
		t.Fatal(err)
	}
	testproject.Git(t, clone, "add", "shared.txt")
	testproject.Git(t, clone, "commit", "--quiet", "--no-edit")
	testproject.Git(t, clone, "push", "--quiet", "origin", name)
	commitFile(t, project, "main", "later.txt", "later")

	_, _, err := taskbranch.Rebase(project, "main", githubSource, task.Task{ID: "7"})

	want := "origin/" + name + " has commits that the local Task Branch does not have"
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("Rebase err = %v, want %q", err, want)
	}
}

// TestRebaseRefusesAMergeCommitOnOriginWithAParentThatIsNotLocalOrOnTheBaseBranch proves that a merge of other work stops the rebase.
func TestRebaseRefusesAMergeCommitOnOriginWithAParentThatIsNotLocalOrOnTheBaseBranch(t *testing.T) {
	project, origin, name := originWithTaskBranch(t)
	testproject.Git(t, project, "branch", "side", "main")
	commitFile(t, project, "side", "side.txt", "side")
	testproject.Git(t, project, "push", "--quiet", "origin", "side")
	testproject.Git(t, project, "branch", "--delete", "--force", "side")
	mergeOnOrigin(t, origin, name, "origin/side")
	commitFile(t, project, "main", "later.txt", "later")

	_, _, err := taskbranch.Rebase(project, "main", githubSource, task.Task{ID: "7"})

	want := "origin/" + name + " has commits that the local Task Branch does not have"
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("Rebase err = %v, want %q", err, want)
	}
}

// gitList runs git in the project and gives its output with no space at the ends.
func gitList(t *testing.T, project string, args ...string) string {
	t.Helper()
	output, err := exec.Command("git", append([]string{"-C", project}, args...)...).Output() //nolint:gosec // The test gives the arguments.
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return strings.TrimSpace(string(output))
}

// merged runs Merged with main as the Base Branch and fails the test if it fails.
func merged(t *testing.T, project, name string) bool {
	t.Helper()
	isMerged, err := taskbranch.Merged(project, "main", name)
	if err != nil {
		t.Fatal(err)
	}
	return isMerged
}

// TestATaskBranchWhoseCommitsWereRebasedOntoTheBaseBranchIsMerged proves that a rebased merge counts as merged.
func TestATaskBranchWhoseCommitsWereRebasedOntoTheBaseBranchIsMerged(t *testing.T) {
	project := repoWithIdentity(t)
	name := ensure(t, project, task.Task{ID: "7", Title: "Fix login"})
	commitFile(t, project, name, "task.txt", "task")
	commitFile(t, project, "main", "base.txt", "base")
	testproject.Git(t, project, "cherry-pick", name)

	if !merged(t, project, name) {
		t.Fatal("the rebased Task Branch is not merged")
	}
}

// TestATaskBranchWithACommitThatTheBaseBranchDoesNotHaveIsNotMerged proves that orka keeps work that is not merged.
func TestATaskBranchWithACommitThatTheBaseBranchDoesNotHaveIsNotMerged(t *testing.T) {
	project := repoWithIdentity(t)
	name := ensure(t, project, task.Task{ID: "7", Title: "Fix login"})
	commitFile(t, project, name, "task.txt", "task")

	if merged(t, project, name) {
		t.Fatal("a Task Branch with its own commit is merged")
	}
}

// TestATaskBranchWithAChangeOnlyInAMergeCommitIsNotMerged proves that orka keeps a change that git cherry cannot see.
func TestATaskBranchWithAChangeOnlyInAMergeCommitIsNotMerged(t *testing.T) {
	project := repoWithIdentity(t)
	name := ensure(t, project, task.Task{ID: "7", Title: "Fix login"})
	testproject.Git(t, project, "branch", "side", "main")
	commitFile(t, project, name, "task.txt", "task")
	commitFile(t, project, "side", "side.txt", "side")
	testproject.Git(t, project, "checkout", "--quiet", name)
	testproject.Git(t, project, "merge", "--quiet", "--no-ff", "--no-commit", "side")
	if err := os.WriteFile(filepath.Join(project, "merge.txt"), []byte("merge"), 0o600); err != nil {
		t.Fatal(err)
	}
	testproject.Git(t, project, "add", "merge.txt")
	testproject.Git(t, project, "commit", "--quiet", "--message", "merge side")
	testproject.Git(t, project, "checkout", "--quiet", "main")
	testproject.Git(t, project, "cherry-pick", name+"~1", "side")

	if merged(t, project, name) {
		t.Fatal("a Task Branch with a change only in a merge commit is merged")
	}
}

// TestATaskBranchThatDiffersFromTheBaseBranchOnlyInIndentationIsNotMerged proves that orka keeps a change that the
// patch IDs of git cherry ignore.
func TestATaskBranchThatDiffersFromTheBaseBranchOnlyInIndentationIsNotMerged(t *testing.T) {
	project := repoWithIdentity(t)
	name := ensure(t, project, task.Task{ID: "7", Title: "Fix login"})
	commitFile(t, project, "main", "f.yml", "c:\nd: 2\n")
	commitFile(t, project, name, "f.yml", "c:\n  d: 2\n")

	if merged(t, project, name) {
		t.Fatal("a Task Branch with a change of indentation is merged")
	}
}

// TestATaskBranchWithACommitOnlyOnOriginIsNotMerged proves that orka keeps a Task Branch that someone pushed more work to.
func TestATaskBranchWithACommitOnlyOnOriginIsNotMerged(t *testing.T) {
	origin := t.TempDir()
	testproject.Git(t, origin, "init", "--quiet", "--bare")
	project := repoWithIdentity(t)
	testproject.Git(t, project, "remote", "add", "origin", origin)
	name := ensure(t, project, task.Task{ID: "7", Title: "Fix login"})
	commitFile(t, project, name, "task.txt", "task")
	testproject.Git(t, project, "push", "--quiet", "origin", name)
	testproject.Git(t, project, "branch", "--force", name, "main")

	if merged(t, project, name) {
		t.Fatal("a Task Branch with a commit on origin is merged")
	}
}

// TestDeleteRefusesATaskBranchThatAWorktreeHasCheckedOut proves that orka never takes the branch from a person's folder.
func TestDeleteRefusesATaskBranchThatAWorktreeHasCheckedOut(t *testing.T) {
	project := repo(t)
	name := ensure(t, project, task.Task{ID: "7", Title: "Fix login"})
	testproject.Git(t, project, "worktree", "add", "--quiet", filepath.Join(t.TempDir(), "mine"), name)

	if err := taskbranch.Delete(project, "main", name); err == nil {
		t.Fatal("Delete deleted a Task Branch that a worktree has checked out")
	}
}

// TestDeleteRefusesATaskBranchThatIsNotMerged proves that Delete checks the rule itself.
func TestDeleteRefusesATaskBranchThatIsNotMerged(t *testing.T) {
	project := repoWithIdentity(t)
	name := ensure(t, project, task.Task{ID: "7", Title: "Fix login"})
	commitFile(t, project, name, "task.txt", "task")

	if err := taskbranch.Delete(project, "main", name); err == nil {
		t.Fatal("Delete deleted a Task Branch that is not merged")
	}
}

// TestLeftGivesEachLocalTaskBranch proves how the cleanup finds Task Branches, also of Tasks that the Source no longer lists.
func TestLeftGivesEachLocalTaskBranch(t *testing.T) {
	project := repo(t)
	ensure(t, project, task.Task{ID: "8", Title: "Eight"})
	ensure(t, project, task.Task{ID: "fix"})

	left, err := taskbranch.Left(project)

	if err != nil || strings.Join(left, " ") != "orka/8-eight orka/fix" {
		t.Fatalf("left = %v, %v", left, err)
	}
}

// TestTaskOfPrefersAKnownMarkdownTaskIDToANumber proves that orka/2026-fix belongs to the Task 2026-fix when it is known.
func TestTaskOfPrefersAKnownMarkdownTaskIDToANumber(t *testing.T) {
	if owner := taskbranch.TaskOf(markdownSource, "orka/2026-fix", []string{"2026-fix"}); owner != "2026-fix" {
		t.Fatalf("owner = %q", owner)
	}
}

// TestTaskOfTakesTheNumberBeforeTheSlugOfATaskThatIsNotKnown proves how orka finds the Task of a branch that the Source no longer lists.
func TestTaskOfTakesTheNumberBeforeTheSlugOfATaskThatIsNotKnown(t *testing.T) {
	if owner := taskbranch.TaskOf(githubSource, "orka/34-git-cleanup", nil); owner != "34" {
		t.Fatalf("owner = %q", owner)
	}
}

// TestTaskOfDoesNotGiveAMarkdownTaskTheBranchOfATaskWhoseIDStartsWithItsID proves that the cleanup and the joins of
// Task 7 leave the branch of the Markdown Task 7-fix-login alone.
func TestTaskOfDoesNotGiveAMarkdownTaskTheBranchOfATaskWhoseIDStartsWithItsID(t *testing.T) {
	if owner := taskbranch.TaskOf(markdownSource, "orka/7-fix-login", []string{"7"}); owner != "7-fix-login" {
		t.Fatalf("owner = %q", owner)
	}
}

// TestFetchBaseGetsTheLatestBaseBranchFromOrigin proves that orka can see a merge that the code host made.
func TestFetchBaseGetsTheLatestBaseBranchFromOrigin(t *testing.T) {
	origin := t.TempDir()
	testproject.Git(t, origin, "init", "--quiet", "--bare")
	project := repoWithIdentity(t)
	testproject.Git(t, project, "remote", "add", "origin", origin)
	commitFile(t, project, "main", "base.txt", "base")
	testproject.Git(t, project, "push", "--quiet", "origin", "main")
	testproject.Git(t, project, "update-ref", "-d", "refs/remotes/origin/main")

	if err := taskbranch.FetchBase(project, "main"); err != nil {
		t.Fatal(err)
	}

	if commitOf(t, project, "refs/remotes/origin/main") != commitOf(t, project, "main") {
		t.Fatal("origin/main is not the latest main")
	}
}
