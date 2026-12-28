package run_test

import (
	"testing"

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

// TestOnlyDoneAndFailedAreOutcomes proves that orka report refuses any other Outcome.
func TestOnlyDoneAndFailedAreOutcomes(t *testing.T) {
	for _, text := range []string{"done", "failed"} {
		if _, err := run.ParseOutcome(text); err != nil {
			t.Errorf("ParseOutcome(%q) = %v", text, err)
		}
	}
	if _, err := run.ParseOutcome("approved"); err == nil || err.Error() != `unknown outcome "approved": use done or failed` {
		t.Errorf("ParseOutcome(\"approved\") error = %v", err)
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
