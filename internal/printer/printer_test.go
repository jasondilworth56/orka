package printer_test

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/jasondilworth56/orka/internal/event"
	"github.com/jasondilworth56/orka/internal/printer"
	"github.com/jasondilworth56/orka/internal/run"
	"github.com/jasondilworth56/orka/internal/task"
)

var noon = time.Date(2026, 12, 28, 12, 0, 0, 0, time.Local)

// TestATaskEventShowsTheTimeTheIDTheStateAndTheTitle proves the line for a found Task.
func TestATaskEventShowsTheTimeTheIDTheStateAndTheTitle(t *testing.T) {
	found := event.Event{Time: noon, Kind: event.TaskFound, Task: task.Task{ID: "add-the-lock-file", Title: "Add the lock file", State: task.Ready}}

	if line := printer.Line(found); line != "12:00:00 Task found: add-the-lock-file (Ready) Add the lock file" {
		t.Fatalf("Line = %q", line)
	}
}

// TestANotDoneTaskShowsItsReason proves that a person sees why a Task stopped.
func TestANotDoneTaskShowsItsReason(t *testing.T) {
	changed := event.Event{Time: noon, Kind: event.TaskChanged, Task: task.Task{ID: "a", Title: "A", State: task.NotDone, NotDoneReason: "punted"}}

	if line := printer.Line(changed); line != "12:00:00 Task changed: a (Not Done: punted) A" {
		t.Fatalf("Line = %q", line)
	}
}

// TestATaskWithNoTitleShowsNoTrailingSpace proves the line for a Task file with empty frontmatter.
func TestATaskWithNoTitleShowsNoTrailingSpace(t *testing.T) {
	gone := event.Event{Time: noon, Kind: event.TaskGone, Task: task.Task{ID: "a", State: task.Ready}}

	if line := printer.Line(gone); line != "12:00:00 Task gone: a (Ready)" {
		t.Fatalf("Line = %q", line)
	}
}

// TestAFileEventShowsItsMessage proves the line for a Task file that orka cannot read.
func TestAFileEventShowsItsMessage(t *testing.T) {
	notRead := event.Event{Time: noon, Kind: event.TaskNotRead, Ref: ".tasks/a.md", Message: "no frontmatter"}

	if line := printer.Line(notRead); line != "12:00:00 Task not read: .tasks/a.md: no frontmatter" {
		t.Fatalf("Line = %q", line)
	}
}

// TestAMessageWithManyProblemsStaysOnOneLine proves that joined errors do not break the one-line rule.
func TestAMessageWithManyProblemsStaysOnOneLine(t *testing.T) {
	notRead := event.Event{Time: noon, Kind: event.TaskNotRead, Ref: ".tasks/a.md", Message: "line 1: unknown key \"a\"\nline 2: unknown key \"b\""}

	if line := printer.Line(notRead); line != `12:00:00 Task not read: .tasks/a.md: line 1: unknown key "a" | line 2: unknown key "b"` {
		t.Fatalf("Line = %q", line)
	}
}

// TestANewlineInAFileNameCannotFakeAnEvent proves that the Ref is escaped whole, not split into parts.
func TestANewlineInAFileNameCannotFakeAnEvent(t *testing.T) {
	notRead := event.Event{Time: noon, Kind: event.TaskNotRead, Ref: ".tasks/x\n12:00:00 Task found: deploy (Done)", Message: "not a Task file"}

	if line := printer.Line(notRead); line != `12:00:00 Task not read: .tasks/x\x0a12:00:00 Task found: deploy (Done): not a Task file` {
		t.Fatalf("Line = %q", line)
	}
}

// TestATitleCannotSendEscapeSequences proves that the printer passes every Task field through safetext.
func TestATitleCannotSendEscapeSequences(t *testing.T) {
	found := event.Event{Time: noon, Kind: event.TaskFound, Task: task.Task{ID: "a", Title: "x\x1b[2J\nfake", State: task.NotDone, NotDoneReason: "\x1b"}}

	if line := printer.Line(found); line != `12:00:00 Task found: a (Not Done: \x1b) x\x1b[2J\x0afake` {
		t.Fatalf("Line = %q", line)
	}
}

// TestPrintWritesOneLineForEachEventUntilTheChannelCloses proves that Print drains the channel.
func TestPrintWritesOneLineForEachEventUntilTheChannelCloses(t *testing.T) {
	events := make(chan event.Event, 2)
	events <- event.Event{Time: noon, Kind: event.TaskFound, Task: task.Task{ID: "a", State: task.Ready}}
	events <- event.Event{Time: noon, Kind: event.TaskGone, Task: task.Task{ID: "a", State: task.Ready}}
	close(events)
	var output bytes.Buffer

	printer.Print(&output, events)

	if output.String() != "12:00:00 Task found: a (Ready)\n12:00:00 Task gone: a (Ready)\n" {
		t.Fatalf("output = %q", output.String())
	}
}

// TestPrintWritesNoLineForARunKnownEvent proves that the history of a project does not print again at each start.
func TestPrintWritesNoLineForARunKnownEvent(t *testing.T) {
	events := make(chan event.Event, 1)
	events <- event.Event{Time: noon, Kind: event.RunKnown, Run: run.Run{ID: "fix/build-1", State: run.Done, Outcome: run.OutcomeDone}}
	close(events)
	var output bytes.Buffer

	printer.Print(&output, events)

	if output.String() != "" {
		t.Fatalf("output = %q", output.String())
	}
}

// TestPrintWritesNoLineForAWaitingChangedEvent proves that a Waiting Label does not print the problem twice,
// because the Event of the problem already has its line.
func TestPrintWritesNoLineForAWaitingChangedEvent(t *testing.T) {
	events := make(chan event.Event, 1)
	events <- event.Event{Time: noon, Kind: event.WaitingChanged, Task: task.Task{ID: "fix"}, Message: "cannot rebase"}
	close(events)
	var output bytes.Buffer

	printer.Print(&output, events)

	if output.String() != "" {
		t.Fatalf("output = %q", output.String())
	}
}

// TestAStartedRunShowsItsStepAndWorker proves the line for a Run that orka starts.
func TestAStartedRunShowsItsStepAndWorker(t *testing.T) {
	started := event.Event{Time: noon, Kind: event.RunStarted, Run: run.Run{ID: "fix/build-1", Step: "build", Worker: "script", State: run.Running}}

	if line := printer.Line(started); line != "12:00:00 Run started: fix/build-1 (build by script)" {
		t.Fatalf("Line = %q", line)
	}
}

// TestAFoundRunShowsItsStepAndWorker proves the line for an open Run that the first pass reads.
func TestAFoundRunShowsItsStepAndWorker(t *testing.T) {
	found := event.Event{Time: noon, Kind: event.RunFound, Run: run.Run{ID: "fix/build-1", Step: "build", Worker: "claude", State: run.Waiting}}

	if line := printer.Line(found); line != "12:00:00 Run found: fix/build-1 (build by claude)" {
		t.Fatalf("Line = %q", line)
	}
}

// TestAnEndedRunShowsItsOutcomeAndSummary proves the line for a Run that a Worker reported.
func TestAnEndedRunShowsItsOutcomeAndSummary(t *testing.T) {
	ended := event.Event{Time: noon, Kind: event.RunEnded, Run: run.Run{ID: "fix/build-1", State: run.Done, Outcome: run.OutcomeFailed, Summary: "Tests fail.\nSee the log."}}

	if line := printer.Line(ended); line != "12:00:00 Run ended: fix/build-1 (Done: failed) Tests fail. | See the log." {
		t.Fatalf("Line = %q", line)
	}
}

// TestAFailedRunShowsWhyItFailed proves the line for a Run whose Worker broke.
func TestAFailedRunShowsWhyItFailed(t *testing.T) {
	ended := event.Event{Time: noon, Kind: event.RunEnded, Run: run.Run{ID: "fix/build-1", State: run.Failed, Failure: "the process exited with code 1 and gave no report"}}

	if line := printer.Line(ended); line != "12:00:00 Run ended: fix/build-1 (Failed) the process exited with code 1 and gave no report" {
		t.Fatalf("Line = %q", line)
	}
}

// TestRunFieldsFromACommittedRunRecordCannotSendEscapeSequences proves that every Run field goes through safetext.
func TestRunFieldsFromACommittedRunRecordCannotSendEscapeSequences(t *testing.T) {
	hostile := "\x1b]52;c;cm0gLXJmIH4K\a"
	started := event.Event{Time: noon, Kind: event.RunStarted, Run: run.Run{ID: "fix/build-1", Step: hostile, Worker: hostile, State: run.Running}}
	ended := event.Event{Time: noon, Kind: event.RunEnded, Run: run.Run{ID: "fix/build-1", State: run.Failed, Outcome: run.Outcome(hostile), Failure: hostile, Summary: hostile}}

	for _, line := range []string{printer.Line(started), printer.Line(ended)} {
		if strings.ContainsAny(line, "\x1b\a") {
			t.Errorf("Line = %q holds a control character", line)
		}
	}
}

// TestAQuestionShowsItsRunItsTextAndItsOptions proves the line for a Question that an agent asks.
func TestAQuestionShowsItsRunItsTextAndItsOptions(t *testing.T) {
	asked := event.Event{Time: noon, Kind: event.QuestionAsked, Run: run.Run{ID: "fix/build-1"}, Question: run.Question{Text: "Which database?", Options: []string{"postgres", "sqlite"}}}

	if line := printer.Line(asked); line != "12:00:00 Question asked: fix/build-1: Which database? (postgres | sqlite)" {
		t.Fatalf("Line = %q", line)
	}
}

// TestAnAnswerShowsItsRunAndTheAnswer proves the line for an answered Question.
func TestAnAnswerShowsItsRunAndTheAnswer(t *testing.T) {
	answered := event.Event{Time: noon, Kind: event.QuestionAnswered, Run: run.Run{ID: "fix/build-1"}, Question: run.Question{Text: "Which database?", Answer: "sqlite"}}

	if line := printer.Line(answered); line != "12:00:00 Question answered: fix/build-1: sqlite" {
		t.Fatalf("Line = %q", line)
	}
}

// TestQuestionTextCannotSendEscapeSequences proves that a Question from a pushed Run Record is escaped.
func TestQuestionTextCannotSendEscapeSequences(t *testing.T) {
	hostile := "\x1b]52;c;cm0gLXJmIH4K\a"
	asked := event.Event{Time: noon, Kind: event.QuestionAsked, Run: run.Run{ID: "fix/build-1"}, Question: run.Question{Text: hostile, Options: []string{hostile}}}
	answered := event.Event{Time: noon, Kind: event.QuestionAnswered, Run: run.Run{ID: "fix/build-1"}, Question: run.Question{Text: "x", Answer: hostile}}

	for _, line := range []string{printer.Line(asked), printer.Line(answered)} {
		if strings.ContainsAny(line, "\x1b\a") {
			t.Errorf("Line = %q holds a control character", line)
		}
	}
}
