package task_test

import (
	"testing"

	"github.com/jasondilworth56/orka/internal/task"
)

// TestAnEmptyStateIsReady proves that a Task with no state starts in Ready.
func TestAnEmptyStateIsReady(t *testing.T) {
	state, err := task.ParseState("")
	if err != nil || state != task.Ready {
		t.Fatalf("ParseState(\"\") = %q, %v, want Ready", state, err)
	}
}

// TestEachTaskStateIsReadFromItsWrittenName proves the four names that a Task file can hold.
func TestEachTaskStateIsReadFromItsWrittenName(t *testing.T) {
	want := map[string]task.State{
		"ready":       task.Ready,
		"in progress": task.InProgress,
		"done":        task.Done,
		"not done":    task.NotDone,
	}
	for text, wantState := range want {
		state, err := task.ParseState(text)
		if err != nil || state != wantState {
			t.Errorf("ParseState(%q) = %q, %v, want %q", text, state, err, wantState)
		}
	}
}

// TestAnUnknownStateIsAnErrorThatNamesTheKnownStates proves that a typo in a state does not pass.
func TestAnUnknownStateIsAnErrorThatNamesTheKnownStates(t *testing.T) {
	_, err := task.ParseState("doing")
	if err == nil || err.Error() != `unknown state "doing": use ready, in progress, done or not done` {
		t.Fatalf("ParseState(\"doing\") error = %v", err)
	}
}

// TestEachTaskStatePrintsWithTheNameFromTheGlossary proves the names that the printer shows.
func TestEachTaskStatePrintsWithTheNameFromTheGlossary(t *testing.T) {
	want := map[task.State]string{
		task.Ready:      "Ready",
		task.InProgress: "In Progress",
		task.Done:       "Done",
		task.NotDone:    "Not Done",
	}
	for state, wantName := range want {
		if name := state.String(); name != wantName {
			t.Errorf("%q.String() = %q, want %q", string(state), name, wantName)
		}
	}
}
