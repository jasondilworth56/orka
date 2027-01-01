package loop_test

import (
	"testing"

	"github.com/jasondilworth56/orka/internal/event"
	"github.com/jasondilworth56/orka/internal/testproject"
)

// stoppedRunRecord is a Run Record of a Failed Run that orka stopped, for the worker, from the start time to the end time.
func stoppedRunRecord(worker, started, ended string) string {
	return "---\nversion: 3\nworker: " + worker + "\nstate: failed\norka_stopped: true\nfailure: orka stopped while the Run was running\n" +
		"started: 2026-12-28T" + started + "Z\nended: 2026-12-28T" + ended + "Z\n---\n"
}

// TestAtTheNextStartARunningProgramRunThatOrkaStoppedGetsANewRunOfItsStep proves that the rule covers program Runs too.
func TestAtTheNextStartARunningProgramRunThatOrkaStoppedGetsANewRunOfItsStep(t *testing.T) {
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\n---\n"})
	_, events, stop := runningWith(t, project, withStep("sleep 30"))
	waitFor(t, events, event.RunStarted, runIs("fix/build-1"))
	stop()

	_, events, _ = runningWith(t, project, withStep("sleep 30"))

	waitFor(t, events, event.RunStarted, runIs("fix/build-2"))
}

// TestANewRunAfterAStoppedRunStillGetsTheFindingsOfTheRunThatSentTheTaskBack proves that a stop of orka does not lose the
// Outcome and the summary of the review, as it did for the design Step of Task 16.
func TestANewRunAfterAStoppedRunStillGetsTheFindingsOfTheRunThatSentTheTaskBack(t *testing.T) {
	testproject.FakeRex(t)
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\nstate: in progress\n---\n"})
	testproject.GitRepo(t, project)
	for name, content := range map[string]string{
		"build-1.md":  "---\nversion: 1\nworker: claude\nstate: done\noutcome: done\nstarted: 2026-12-28T10:00:00Z\nended: 2026-12-28T10:01:00Z\n---\n",
		"review-1.md": "---\nversion: 1\nworker: claude\nstate: done\noutcome: changes-needed\nstarted: 2026-12-28T10:02:00Z\nended: 2026-12-28T10:03:00Z\n---\nFinding one.\n",
		"build-2.md":  stoppedRunRecord("claude", "10:04:00", "10:05:00"),
	} {
		testproject.WriteRunRecord(t, project, "fix", name, content)
	}
	_, events := runningAgentsInRepo(t, project, withAReviewThatSendsTheTaskBack(), "sleep 30")

	waitFor(t, events, event.RunStarted, runIs("fix/build-3"))

	testproject.AssertContains(t, readRunPrompt(t, project, "fix/build-3"), "Act on each finding")
}

// TestAStoppedRunOfTheFirstStepDoesNotBringBackTheRunsOfAnEarlierTimeThroughTheSteps proves that a Task that a person
// reopened starts its first Step again, and not its Step that the old Runs had Done.
func TestAStoppedRunOfTheFirstStepDoesNotBringBackTheRunsOfAnEarlierTimeThroughTheSteps(t *testing.T) {
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\nstate: in progress\n---\n"})
	for name, content := range map[string]string{
		"build-1.md": doneRunRecord("done", "10:00:00", "10:01:00"),
		"check-1.md": doneRunRecord("done", "10:02:00", "10:03:00"),
		"build-2.md": stoppedRunRecord("script", "10:10:00", "10:11:00"),
	} {
		testproject.WriteRunRecord(t, project, "fix", name, content)
	}
	_, events, _ := runningWith(t, project, withTwoSteps())

	waitFor(t, events, event.RunStarted, runIs("fix/build-3"))
}
