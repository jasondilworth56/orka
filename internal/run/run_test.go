package run_test

import (
	"strings"
	"testing"
	"time"

	"github.com/jasondilworth56/orka/internal/run"
)

// TestARunIDSplitsBackIntoItsParts proves that ParseID reads what ID writes.
func TestARunIDSplitsBackIntoItsParts(t *testing.T) {
	taskID, step, number, err := run.ParseID(run.ID("fix-login", "build", 12))
	if err != nil || taskID != "fix-login" || step != "build" || number != 12 {
		t.Fatalf("ParseID = %q, %q, %d, %v", taskID, step, number, err)
	}
}

// TestARunIDThatCouldLeaveItsFolderOrNameTwoFilesIsRefused proves that only safe, single-spelling IDs pass.
func TestARunIDThatCouldLeaveItsFolderOrNameTwoFilesIsRefused(t *testing.T) {
	for _, id := range []string{
		"", "fix-login", "fix-login/build", "../t/build-1", "fix-login/../build-1",
		"fix-login/build-0", "fix-login/build-01", "fix-login/build-1234567890",
		"Fix/build-1", "-a/build-1", "a/-build-1", "a/build-1/x", "a/build-1\n", "a//build-1",
	} {
		if _, _, _, err := run.ParseID(id); err == nil {
			t.Errorf("ParseID(%q) passed", id)
		}
	}
}

// TestAnyNameThatFollowsTheOutcomeRuleIsAnOutcome proves that ParseOutcome does not limit Outcomes to the Step Kind defaults.
func TestAnyNameThatFollowsTheOutcomeRuleIsAnOutcome(t *testing.T) {
	for _, text := range []string{"done", "failed", "approved", "changes-needed", "2nd-try", strings.Repeat("a", 32)} {
		if _, err := run.ParseOutcome(text); err != nil {
			t.Errorf("ParseOutcome(%q) = %v", text, err)
		}
	}
}

// TestAnOutcomeNameThatCouldHarmAShellCommandOrANotDoneReasonIsRefused proves the limits of the Outcome name rule.
func TestAnOutcomeNameThatCouldHarmAShellCommandOrANotDoneReasonIsRefused(t *testing.T) {
	for _, text := range []string{"", "Done", "changes needed", "-done", "a,b", "$(id)", "done\n", strings.Repeat("a", 33)} {
		if _, err := run.ParseOutcome(text); err == nil {
			t.Errorf("ParseOutcome(%q) passed", text)
		}
	}
}

// TestOnlyATriageStepCanSplitOrPuntATask proves that split and punted belong to the triage Step Kind alone.
func TestOnlyATriageStepCanSplitOrPuntATask(t *testing.T) {
	triage, build := run.ListOutcomes(run.OutcomesFor("triage")), run.ListOutcomes(run.OutcomesFor("build"))

	if triage != "done, split, punted or failed" || build != "done or failed" {
		t.Fatalf("triage = %q, build = %q", triage, build)
	}
}

// TestOnlyDoneAndFailedRunsHaveEnded proves which Run States can change no more.
func TestOnlyDoneAndFailedRunsHaveEnded(t *testing.T) {
	want := map[run.State]bool{run.Queued: false, run.Running: false, run.Waiting: false, run.Done: true, run.Failed: true}
	for state, ended := range want {
		if state.Ended() != ended {
			t.Errorf("%s.Ended() = %v", state, state.Ended())
		}
	}
}

// TestAnUnknownRunStateIsAnError proves that a hand-edited Run State does not pass.
func TestAnUnknownRunStateIsAnError(t *testing.T) {
	if _, err := run.ParseState("finished"); err == nil {
		t.Fatal("ParseState(\"finished\") passed")
	}
}

// TestEarlierRunsAreTheOtherRunsOfTheSameTaskThatStartedFirst proves that EarlierRuns leaves out later Runs, other Tasks and the Run itself.
func TestEarlierRunsAreTheOtherRunsOfTheSameTaskThatStartedFirst(t *testing.T) {
	start := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	design := run.Run{ID: "fix/design-1", TaskID: "fix", Started: start}
	review := run.Run{ID: "fix/review-1", TaskID: "fix", Started: start.Add(time.Hour)}
	build := run.Run{ID: "fix/build-1", TaskID: "fix", Started: start.Add(2 * time.Hour)}
	otherTask := run.Run{ID: "other/design-1", TaskID: "other", Started: start}
	later := run.Run{ID: "fix/docs-1", TaskID: "fix", Started: start.Add(3 * time.Hour)}

	earlier := run.EarlierRuns([]run.Run{later, build, otherTask, review, design}, build)

	if len(earlier) != 2 || earlier[0].ID != design.ID || earlier[1].ID != review.ID {
		t.Fatalf("EarlierRuns = %+v", earlier)
	}
}
