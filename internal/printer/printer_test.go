package printer_test

import (
	"bytes"
	"testing"
	"time"

	"github.com/jasondilworth56/orka/internal/event"
	"github.com/jasondilworth56/orka/internal/printer"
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
	notRead := event.Event{Time: noon, Kind: event.TaskFileNotRead, Ref: ".tasks/a.md", Message: "no frontmatter"}

	if line := printer.Line(notRead); line != "12:00:00 Task file not read: .tasks/a.md: no frontmatter" {
		t.Fatalf("Line = %q", line)
	}
}

// TestAMessageWithManyProblemsStaysOnOneLine proves that joined errors do not break the one-line rule.
func TestAMessageWithManyProblemsStaysOnOneLine(t *testing.T) {
	notRead := event.Event{Time: noon, Kind: event.TaskFileNotRead, Ref: ".tasks/a.md", Message: "line 1: unknown key \"a\"\nline 2: unknown key \"b\""}

	if line := printer.Line(notRead); line != `12:00:00 Task file not read: .tasks/a.md: line 1: unknown key "a" | line 2: unknown key "b"` {
		t.Fatalf("Line = %q", line)
	}
}

// TestANewlineInAFileNameCannotFakeAnEvent proves that the Ref is escaped whole, not split into parts.
func TestANewlineInAFileNameCannotFakeAnEvent(t *testing.T) {
	notRead := event.Event{Time: noon, Kind: event.TaskFileNotRead, Ref: ".tasks/x\n12:00:00 Task found: deploy (Done)", Message: "not a Task file"}

	if line := printer.Line(notRead); line != `12:00:00 Task file not read: .tasks/x\x0a12:00:00 Task found: deploy (Done): not a Task file` {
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
