package loop_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jasondilworth56/orka/internal/event"
	"github.com/jasondilworth56/orka/internal/settings"
	"github.com/jasondilworth56/orka/internal/testproject"
)

// failedRecord is the Run Record of a build Run that failed.
const failedRecord = "---\nversion: 1\nworker: claude\nstate: failed\nstarted: 2026-12-28T10:00:00Z\n---\n"

// mergedDoneTask makes a Done Task fix with a Task Branch orka/fix whose commit main has under a new commit ID, as after
// a merge that rebased it. The Task also has a Run Branch orka-runs/fix/build-1, with no commits, of a failed Run.
func mergedDoneTask(t *testing.T) string {
	t.Helper()
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\nstate: done\n---\n"})
	testproject.WriteRunRecord(t, project, "fix", "build-1.md", failedRecord)
	repoWithIdentity(t, project)
	testproject.Git(t, project, "branch", "orka-runs/fix/build-1", "main")
	testproject.Git(t, project, "checkout", "--quiet", "-b", "orka/fix")
	commitFile(t, project, "work.txt", "work")
	testproject.Git(t, project, "checkout", "--quiet", "main")
	commitFile(t, project, "base.txt", "base")
	testproject.Git(t, project, "cherry-pick", "orka/fix")
	return project
}

// waitForNoBranch waits up to ten seconds until git has no branch that matches the pattern.
func waitForNoBranch(t *testing.T, project, pattern string) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if gitOutput(project, "branch", "--list", pattern) == "" {
			return
		}
	}
	t.Fatalf("git still has %s after ten seconds", pattern)
}

// waitForNoPath waits up to ten seconds until nothing is at the path.
func waitForNoPath(t *testing.T, path, what string) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if _, err := os.Stat(path); os.IsNotExist(err) {
			return
		}
	}
	t.Fatalf("%s is still there after ten seconds", what)
}

// TestTheBranchesOfADoneTaskWhoseCommitsAreInTheBaseBranchAreDeleted proves the first acceptance criterion of the cleanup.
func TestTheBranchesOfADoneTaskWhoseCommitsAreInTheBaseBranchAreDeleted(t *testing.T) {
	testproject.FakeRex(t)
	project := mergedDoneTask(t)
	emptyFolder := filepath.Join(project, ".orka", "worktrees", "fix")
	if err := os.MkdirAll(emptyFolder, 0o750); err != nil {
		t.Fatal(err)
	}
	runningAgentsInRepo(t, project, withAgent(true), "sleep 30")

	waitForNoBranch(t, project, "orka/*")
	waitForNoPath(t, emptyFolder, "the empty Worktree folder of the Task")

	if gitOutput(project, "branch", "--list", "orka-runs/*") != "" {
		t.Fatal("the Run Branch is still there")
	}
}

// TestARunBranchWithCommitsThatAreNotJoinedIsKeptAndNamedOnce proves the second acceptance criterion of the cleanup.
func TestARunBranchWithCommitsThatAreNotJoinedIsKeptAndNamedOnce(t *testing.T) {
	testproject.FakeRex(t)
	project := mergedDoneTask(t)
	testproject.Git(t, project, "checkout", "--quiet", "orka-runs/fix/build-1")
	commitFile(t, project, "half.txt", "half")
	testproject.Git(t, project, "checkout", "--quiet", "main")
	_, events := runningAgentsInRepo(t, project, withAgent(true), "sleep 30")

	kept := waitFor(t, events, event.BranchKept, anyEvent)

	if kept.Ref != "orka-runs/fix/build-1" {
		t.Fatalf("kept = %+v", kept)
	}
	for _, received := range collectFor(events, 20*testInterval) {
		if received.Kind == event.BranchKept {
			t.Fatalf("a second branch kept Event: %+v", received)
		}
	}
	if gitOutput(project, "for-each-ref", "--format=%(refname:short)", "refs/heads/orka-runs/fix/build-1", "refs/heads/orka/fix") != "orka-runs/fix/build-1\norka/fix" {
		t.Fatal("orka deleted a branch of the Task")
	}
}

// TestATaskBranchThatAPersonHasCheckedOutIsKeptAndNamed proves that orka never takes the branch from a person's folder.
func TestATaskBranchThatAPersonHasCheckedOutIsKeptAndNamed(t *testing.T) {
	testproject.FakeRex(t)
	project := mergedDoneTask(t)
	testproject.Git(t, project, "worktree", "add", "--quiet", filepath.Join(t.TempDir(), "mine"), "orka/fix")
	_, events := runningAgentsInRepo(t, project, withAgent(true), "sleep 30")

	kept := waitFor(t, events, event.BranchKept, anyEvent)

	if kept.Ref != "orka/fix" {
		t.Fatalf("kept = %+v", kept)
	}
}

// TestTheTaskBranchOfAnInProgressTaskIsKeptWhenItHasNoCommitsOfItsOwn proves that a new Task Branch does not look merged.
func TestTheTaskBranchOfAnInProgressTaskIsKeptWhenItHasNoCommitsOfItsOwn(t *testing.T) {
	testproject.FakeRex(t)
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\nstate: in progress\n---\n"})
	repoWithIdentity(t, project)
	testproject.Git(t, project, "branch", "orka/fix", "main")
	loaded := withAgent(true)
	loaded.Workers["human"] = settings.Worker{Kind: "human"}
	loaded.Steps = []settings.Step{
		{Name: "design", Worker: "human"},
		{Name: "build", Kind: "build", Worker: "claude", Needs: []string{"design"}},
	}
	_, events := runningAgentsInRepo(t, project, loaded, "sleep 30")

	waitFor(t, events, event.RunStarted, anyEvent)
	collectFor(events, 10*testInterval)

	if gitOutput(project, "branch", "--list", "orka/fix") == "" {
		t.Fatal("orka deleted the Task Branch of an In Progress Task")
	}
}

// TestTheTaskBranchOfADoneTaskIsDeletedWhenOnlyOriginHasTheMerge proves that orka fetches the Base Branch to see a code host merge.
func TestTheTaskBranchOfADoneTaskIsDeletedWhenOnlyOriginHasTheMerge(t *testing.T) {
	testproject.FakeRex(t)
	project := mergedDoneTask(t)
	origin := t.TempDir()
	testproject.Git(t, origin, "init", "--quiet", "--bare")
	testproject.Git(t, project, "remote", "add", "origin", origin)
	testproject.Git(t, project, "push", "--quiet", "origin", "main")
	testproject.Git(t, project, "reset", "--quiet", "--hard", "main~2")
	testproject.Git(t, project, "update-ref", "-d", "refs/remotes/origin/main")
	runningAgentsInRepo(t, project, withAgent(true), "sleep 30")

	waitForNoBranch(t, project, "orka/fix")
}

// TestOrkaFetchesTheBaseBranchNoMoreThanOnceInFiveMinutes proves that a Task Branch that stays unmerged does not make
// orka fetch on each pass.
func TestOrkaFetchesTheBaseBranchNoMoreThanOnceInFiveMinutes(t *testing.T) {
	testproject.FakeRex(t)
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\nstate: done\n---\n"})
	repoWithIdentity(t, project)
	testproject.Git(t, project, "checkout", "--quiet", "-b", "orka/fix")
	commitFile(t, project, "work.txt", "work")
	testproject.Git(t, project, "checkout", "--quiet", "main")
	origin := t.TempDir()
	testproject.Git(t, origin, "init", "--quiet", "--bare")
	testproject.Git(t, project, "remote", "add", "origin", origin)
	testproject.Git(t, project, "push", "--quiet", "origin", "main")
	fetchLog := filepath.Join(t.TempDir(), "fetches.log")
	countingUploadPack := filepath.Join(t.TempDir(), "upload-pack")
	script := "#!/bin/sh\necho fetch >> '" + fetchLog + "'\nexec git-upload-pack \"$@\"\n"
	if err := os.WriteFile(countingUploadPack, []byte(script), 0o700); err != nil { //nolint:gosec // git must run the script.
		t.Fatal(err)
	}
	testproject.Git(t, project, "config", "remote.origin.uploadpack", countingUploadPack)
	_, events := runningAgentsInRepo(t, project, withAgent(true), "sleep 30")

	for deadline := time.Now().Add(10 * time.Second); fetchCount(fetchLog) == 0 && time.Now().Before(deadline); time.Sleep(testInterval) {
	}
	collectFor(events, 20*testInterval)

	if count := fetchCount(fetchLog); count != 1 {
		t.Fatalf("orka fetched %d times, want 1", count)
	}
}

// fetchCount gives the number of fetches that the counting upload-pack wrote to fetchLog.
func fetchCount(fetchLog string) int {
	content, err := os.ReadFile(fetchLog) //nolint:gosec // The test gives the path.
	if err != nil {
		return 0
	}
	return strings.Count(string(content), "fetch\n")
}
