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

// TestAnEmptyPriorityIsNoPriority proves that a Task with no priority has no Priority.
func TestAnEmptyPriorityIsNoPriority(t *testing.T) {
	priority, err := task.ParsePriority("")
	if err != nil || priority != task.NoPriority {
		t.Fatalf("ParsePriority(\"\") = %q, %v, want no Priority", priority, err)
	}
}

// TestEachPriorityIsReadFromItsName proves the three names that a Task can give for its Priority.
func TestEachPriorityIsReadFromItsName(t *testing.T) {
	want := map[string]task.Priority{"high": task.High, "medium": task.Medium, "low": task.Low}
	for text, wantPriority := range want {
		priority, err := task.ParsePriority(text)
		if err != nil || priority != wantPriority {
			t.Errorf("ParsePriority(%q) = %q, %v, want %q", text, priority, err, wantPriority)
		}
	}
}

// TestAnUnknownPriorityIsAnErrorThatNamesTheKnownPriorities proves that a typo in a Priority does not pass.
func TestAnUnknownPriorityIsAnErrorThatNamesTheKnownPriorities(t *testing.T) {
	_, err := task.ParsePriority("urgent")
	if err == nil || err.Error() != `unknown priority "urgent": use high, medium or low` {
		t.Fatalf("ParsePriority(\"urgent\") error = %v", err)
	}
}

// TestEachModeIsReadFromItsName proves the names that a Task can give for its Task Mode, and that no name is NoMode.
func TestEachModeIsReadFromItsName(t *testing.T) {
	want := map[string]task.Mode{"hitl": task.HITL, "afk": task.AFK, "": task.NoMode}
	for text, wantMode := range want {
		mode, err := task.ParseMode(text)
		if err != nil || mode != wantMode {
			t.Errorf("ParseMode(%q) = %q, %v, want %q", text, mode, err, wantMode)
		}
	}
}

// TestAnUnknownModeIsAnErrorThatNamesTheKnownModes proves that a typo in a Task Mode does not pass.
func TestAnUnknownModeIsAnErrorThatNamesTheKnownModes(t *testing.T) {
	_, err := task.ParseMode("alone")
	if err == nil || err.Error() != `unknown mode "alone": use hitl or afk` {
		t.Fatalf("ParseMode(\"alone\") error = %v", err)
	}
}

// TestAHighPriorityTaskStartsBeforeAHigherNumberWithNoPriority proves that Priority comes before the Task number.
func TestAHighPriorityTaskStartsBeforeAHigherNumberWithNoPriority(t *testing.T) {
	high := task.Task{ID: "10", Priority: task.High}
	none := task.Task{ID: "5"}
	if task.CompareStartOrder(high, none) >= 0 {
		t.Fatalf("high Task 10 does not come before Task 5 with no Priority")
	}
}

// TestNoPriorityStartsBeforeLowAndAfterMedium proves the place of a Task with no Priority.
func TestNoPriorityStartsBeforeLowAndAfterMedium(t *testing.T) {
	medium := task.Task{ID: "9", Priority: task.Medium}
	none := task.Task{ID: "1"}
	low := task.Task{ID: "2", Priority: task.Low}
	if task.CompareStartOrder(medium, none) >= 0 || task.CompareStartOrder(none, low) >= 0 {
		t.Fatalf("order is not medium, no Priority, low")
	}
}

// TestTasksWithTheSamePriorityStartInNumberOrder proves that the number decides inside one Priority.
func TestTasksWithTheSamePriorityStartInNumberOrder(t *testing.T) {
	five := task.Task{ID: "5", Priority: task.High}
	ten := task.Task{ID: "10", Priority: task.High}
	if task.CompareStartOrder(five, ten) >= 0 {
		t.Fatalf("Task 5 does not come before Task 10 with the same Priority")
	}
}

// TestATaskHasALabelInAnyLetterCase proves that label names compare as GitHub compares them.
func TestATaskHasALabelInAnyLetterCase(t *testing.T) {
	labelled := task.Task{Labels: []string{"Orka:Triage"}}

	if !labelled.HasLabel("orka:triage") {
		t.Fatal("HasLabel(\"orka:triage\") = false, want true")
	}
}

// TestATaskDoesNotHaveALabelThatItLacks proves that HasLabel is false for another label and for no labels.
func TestATaskDoesNotHaveALabelThatItLacks(t *testing.T) {
	if (task.Task{Labels: []string{"bug"}}).HasLabel("orka:triage") || (task.Task{}).HasLabel("orka:triage") {
		t.Fatal("HasLabel(\"orka:triage\") = true, want false")
	}
}
