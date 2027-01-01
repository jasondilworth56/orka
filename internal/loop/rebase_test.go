package loop_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/jasondilworth56/orka/internal/event"
	"github.com/jasondilworth56/orka/internal/markdown"
	"github.com/jasondilworth56/orka/internal/run"
	"github.com/jasondilworth56/orka/internal/settings"
	"github.com/jasondilworth56/orka/internal/task"
	"github.com/jasondilworth56/orka/internal/testproject"
)

// withRebaseStep gives settings where build needs design, and an agent does the rebase Step.
func withRebaseStep() settings.Settings {
	loaded := withAgent(true)
	loaded.Steps = []settings.Step{
		{Name: "design", Kind: "build", Worker: "claude"},
		{Name: "build", Kind: "build", Worker: "claude", Needs: []string{"design"}},
		{Name: "rebase", Kind: "rebase", Worker: "claude"},
	}
	return loaded
}

// withoutRebaseStep gives settings where build needs design, and no Step can rebase the Task Branch.
func withoutRebaseStep() settings.Settings {
	loaded := withRebaseStep()
	loaded.Steps = loaded.Steps[:2]
	return loaded
}

// waitingIs gives a match for the WaitingChanged Event of the Task, with the reason. An empty reason means that the mark went.
func waitingIs(taskID, reason string) func(event.Event) bool {
	return func(received event.Event) bool { return received.Task.ID == taskID && received.Message == reason }
}

// resolveTaskBranchByHand rebases the Task Branch of fix on main in a Worktree of its own, and keeps both sides of same.txt.
func resolveTaskBranchByHand(t *testing.T, project string) {
	t.Helper()
	folder := filepath.Join(t.TempDir(), "fix")
	testproject.Git(t, project, "worktree", "add", "--quiet", folder, "orka/fix")
	script := "git rebase --quiet main || { echo both > same.txt && git add same.txt && GIT_EDITOR=true git rebase --continue; }"
	command := exec.Command("sh", "-c", script) //nolint:gosec // The test gives the script.
	command.Dir = folder
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("rebase by hand: %v: %s", err, output)
	}
}

// taskBehindMain makes an In Progress Task fix whose design Run is Done, with a Task Branch orka/fix that commits
// same.txt with task. Then main commits the file with the content, so main is ahead of the Task Branch.
func taskBehindMain(t *testing.T, file, content string) string {
	t.Helper()
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\nstate: in progress\n---\n"})
	testproject.WriteRunRecord(t, project, "fix", "design-1.md", "---\nversion: 1\nworker: claude\nstate: done\noutcome: done\nstarted: 2026-12-28T10:00:00Z\n---\n")
	repoWithIdentity(t, project)
	testproject.Git(t, project, "checkout", "--quiet", "-b", "orka/fix")
	commitSame(t, project, "task")
	testproject.Git(t, project, "checkout", "--quiet", "main")
	commitFile(t, project, file, content)
	return project
}

// commitFile commits the file with the content on the branch that is checked out.
func commitFile(t *testing.T, project, file, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(project, file), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	testproject.Git(t, project, "add", file)
	testproject.Git(t, project, "commit", "--quiet", "--message", content)
}

// reportOutcome does what orka report does for a Run that ends Done with the Outcome.
func reportOutcome(t *testing.T, markdownSource *markdown.Source, id string, outcome run.Outcome) {
	t.Helper()
	if err := markdownSource.UpdateRun(id, func(changed *run.Run) error {
		changed.State, changed.Outcome, changed.Ended = run.Done, outcome, time.Now()
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// TestACleanRebaseOnTheBaseBranchNeedsNoRun proves that orka rebases the Task Branch itself before the next Step starts.
func TestACleanRebaseOnTheBaseBranchNeedsNoRun(t *testing.T) {
	testproject.FakeRex(t)
	project := taskBehindMain(t, "base.txt", "base")
	_, events := runningAgentsInRepo(t, project, withRebaseStep(), "sleep 30")

	started := waitFor(t, events, event.RunStarted, anyEvent)

	if started.Run.ID != "fix/build-1" {
		t.Fatalf("started = %+v", started.Run)
	}
	if gitOutput(project, "rev-parse", "orka/fix~1") != gitOutput(project, "rev-parse", "main") {
		t.Fatal("the Task Branch is not on the latest main")
	}
	if gitOutput(project, "rev-parse", "orka-runs/fix/build-1") != gitOutput(project, "rev-parse", "orka/fix") {
		t.Fatal("the Run Branch does not start from the rebased Task Branch")
	}
}

// TestAConflictWithTheBaseBranchStartsARebaseRunInAWorktreeOfTheTaskBranch proves that a conflict goes to the rebase Step.
func TestAConflictWithTheBaseBranchStartsARebaseRunInAWorktreeOfTheTaskBranch(t *testing.T) {
	testproject.FakeRex(t)
	project := taskBehindMain(t, "same.txt", "base")
	before := gitOutput(project, "rev-parse", "orka/fix")
	script := `git branch --show-current > "$ORKA_PROJECT/where.tmp"; mv "$ORKA_PROJECT/where.tmp" "$ORKA_PROJECT/where.seen"; sleep 30`
	_, events := runningAgentsInRepo(t, project, withRebaseStep(), script)

	started := waitFor(t, events, event.RunStarted, anyEvent)

	if started.Run.ID != "fix/rebase-1" {
		t.Fatalf("started = %+v", started.Run)
	}
	if seen := waitForContent(t, filepath.Join(project, "where.seen")); seen != "orka/fix\n" {
		t.Fatalf("where.seen = %q", seen)
	}
	if gitOutput(project, "rev-parse", "orka/fix") != before {
		t.Fatal("orka moved the Task Branch on a conflict")
	}
	for _, received := range collectFor(events, 20*testInterval) {
		if received.Kind == event.RunStarted {
			t.Fatalf("a Run started next to the rebase Run: %+v", received.Run)
		}
	}
}

// resolveScript is a fake claude that rebases the Task Branch on main, keeps both sides of same.txt, and writes the
// file resolved in the project. In any other Worktree it waits.
const resolveScript = `if [ "$(git branch --show-current)" = orka/fix ]; then ` +
	`git rebase --quiet main || { echo both > same.txt && git add same.txt && GIT_EDITOR=true git rebase --continue; }; ` +
	`echo yes > "$ORKA_PROJECT/resolved"; fi; sleep 30`

// TestAResolvedRebaseRunLetsTheNextStepStartOnTheRebasedTaskBranch proves the path of a Task through a rebase Run.
func TestAResolvedRebaseRunLetsTheNextStepStartOnTheRebasedTaskBranch(t *testing.T) {
	testproject.FakeRex(t)
	project := taskBehindMain(t, "same.txt", "base")
	markdownSource, events := runningAgentsInRepo(t, project, withRebaseStep(), resolveScript)
	rebase := waitFor(t, events, event.RunStarted, anyEvent)
	waitForContent(t, filepath.Join(project, "resolved"))

	reportOutcome(t, markdownSource, rebase.Run.ID, run.OutcomeResolved)
	build := waitFor(t, events, event.RunStarted, anyEvent)

	if build.Run.ID != "fix/build-1" {
		t.Fatalf("build = %+v", build.Run)
	}
	if gitOutput(project, "show", "orka/fix:same.txt") != "both" || gitOutput(project, "rev-parse", "orka/fix~1") != gitOutput(project, "rev-parse", "main") {
		t.Fatal("the Task Branch is not the resolved rebase on main")
	}
	if _, err := os.Stat(filepath.Join(project, ".orka", "worktrees", "fix", "rebase-1")); !os.IsNotExist(err) {
		t.Fatal("the Worktree of the rebase Run is still there")
	}
}

// TestARebaseRunThatCannotResolveMakesTheTaskNotDone proves that a conflict that the rebase Step cannot resolve stops the Task.
func TestARebaseRunThatCannotResolveMakesTheTaskNotDone(t *testing.T) {
	testproject.FakeRex(t)
	project := taskBehindMain(t, "same.txt", "base")
	markdownSource, events := runningAgentsInRepo(t, project, withRebaseStep(), "sleep 30")
	rebase := waitFor(t, events, event.RunStarted, anyEvent)

	reportOutcome(t, markdownSource, rebase.Run.ID, run.OutcomeCannotResolve)

	changed := waitFor(t, events, event.TaskChanged, taskIs("fix", task.NotDone))
	if changed.Task.NotDoneReason != "cannot-resolve" {
		t.Fatalf("changed = %+v", changed.Task)
	}
}

// TestAConflictWithNoRebaseStepWaitsAndSaysWhy proves that a Task does not drift on an old base when no Step can rebase it.
func TestAConflictWithNoRebaseStepWaitsAndSaysWhy(t *testing.T) {
	testproject.FakeRex(t)
	project := taskBehindMain(t, "same.txt", "base")
	loaded := withRebaseStep()
	loaded.Steps = loaded.Steps[:2]
	_, events := runningAgentsInRepo(t, project, loaded, "sleep 30")

	failed := waitFor(t, events, event.RebaseFailed, anyEvent)

	if failed.Ref != "fix" {
		t.Fatalf("failed = %+v", failed)
	}
	testproject.AssertContains(t, failed.Message, "add a rebase Step to the settings, or rebase the Task Branch by hand")
	for _, received := range collectFor(events, 20*testInterval) {
		if received.Kind == event.RunStarted || received.Kind == event.RebaseFailed {
			t.Fatalf("got %+v", received)
		}
	}
}

// refuseOnceHook is a pre-receive hook that refuses the first push to the repo, and lets each later push in.
const refuseOnceHook = "#!/bin/sh\nif [ -e refused-once ]; then exit 0; fi\ntouch refused-once\nexit 1\n"

// TestARebasedTaskBranchThatOriginRefusedOnceIsPushedOnALaterPass proves that orka pushes a rebase again after a push fails.
func TestARebasedTaskBranchThatOriginRefusedOnceIsPushedOnALaterPass(t *testing.T) {
	testproject.FakeRex(t)
	project := taskBehindMain(t, "base.txt", "base")
	origin := t.TempDir()
	testproject.Git(t, origin, "init", "--quiet", "--bare")
	testproject.Git(t, project, "remote", "add", "origin", origin)
	testproject.Git(t, project, "push", "--quiet", "origin", "main", "orka/fix")
	if err := os.WriteFile(filepath.Join(origin, "hooks", "pre-receive"), []byte(refuseOnceHook), 0o700); err != nil { //nolint:gosec // git runs only an executable hook.
		t.Fatal(err)
	}
	loaded := withRebaseStep()
	loaded.Steps = append(loaded.Steps, settings.Step{Name: "review", Kind: "build", Worker: "claude", Needs: []string{"build"}})
	markdownSource, events := runningAgentsInRepo(t, project, loaded, "sleep 30")
	waitFor(t, events, event.TaskBranchNotPushed, anyEvent)
	build := waitFor(t, events, event.RunStarted, anyEvent)

	reportOutcome(t, markdownSource, build.Run.ID, run.OutcomeDone)
	review := waitFor(t, events, event.RunStarted, anyEvent)

	if review.Run.ID != "fix/review-1" {
		t.Fatalf("review = %+v", review.Run)
	}
	if gitOutput(origin, "rev-parse", "orka/fix") != gitOutput(project, "rev-parse", "orka/fix") {
		t.Fatal("origin does not have the rebased Task Branch")
	}
}

// TestATaskThatOrkaCannotRebaseShowsTheReasonAsItsWaitingMark proves that a Task waiting for a rebase says why.
func TestATaskThatOrkaCannotRebaseShowsTheReasonAsItsWaitingMark(t *testing.T) {
	testproject.FakeRex(t)
	project := taskBehindMain(t, "same.txt", "base")
	_, events := runningAgentsInRepo(t, project, withoutRebaseStep(), "sleep 30")

	waitFor(t, events, event.WaitingChanged, waitingIs("fix", "cannot rebase"))
}

// TestTheWaitingMarkGoesWhenTheRebaseSucceedsAndTheNextStepStarts proves that a Task continues by itself once its rebase works.
func TestTheWaitingMarkGoesWhenTheRebaseSucceedsAndTheNextStepStarts(t *testing.T) {
	testproject.FakeRex(t)
	project := taskBehindMain(t, "same.txt", "base")
	_, events := runningAgentsInRepo(t, project, withoutRebaseStep(), "sleep 30")
	waitFor(t, events, event.WaitingChanged, waitingIs("fix", "cannot rebase"))

	resolveTaskBranchByHand(t, project)

	build := waitFor(t, events, event.RunStarted, runIs("fix/build-1"))
	waitFor(t, events, event.WaitingChanged, waitingIs("fix", ""))
	if build.Run.ID != "fix/build-1" {
		t.Fatalf("build = %+v", build.Run)
	}
}
