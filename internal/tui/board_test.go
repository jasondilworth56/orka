package tui_test

import (
	"bytes"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/jasondilworth56/orka/internal/event"
	"github.com/jasondilworth56/orka/internal/run"
	"github.com/jasondilworth56/orka/internal/task"
	"github.com/jasondilworth56/orka/internal/tui"
)

var noon = time.Date(2026, 12, 28, 12, 0, 0, 0, time.Local)

// fed gives a Board after each Event goes through Update, as the Bubble Tea program would send them.
func fed(t *testing.T, events ...event.Event) tea.Model {
	t.Helper()
	queue := make(chan event.Event, len(events))
	for _, each := range events {
		queue <- each
	}
	close(queue)
	var model tea.Model = tui.New(queue, func() {})
	model, _ = model.Update(tea.WindowSizeMsg{Width: 160, Height: 40})
	command := model.Init()
	for command != nil {
		message := command()
		if _, closed := message.(tea.QuitMsg); closed {
			break
		}
		model, command = model.Update(message)
	}
	return model
}

// shown gives the text of the board with its styles removed.
func shown(model tea.Model) string {
	return ansi.Strip(model.View().Content)
}

// TestTheBoardShowsEachTaskWithItsTaskStateAndItsOpenRuns proves the main job of the board.
func TestTheBoardShowsEachTaskWithItsTaskStateAndItsOpenRuns(t *testing.T) {
	building := run.Run{ID: "fix/build-1", TaskID: "fix", Step: "build", Worker: "claude", State: run.Running}
	model := fed(t,
		event.Event{Time: noon, Kind: event.TaskFound, Task: task.Task{ID: "fix", Title: "Fix the login", State: task.InProgress}},
		event.Event{Time: noon, Kind: event.TaskFound, Task: task.Task{ID: "docs", Title: "Write the docs", State: task.Ready}},
		event.Event{Time: noon, Kind: event.RunStarted, Run: building},
	)

	board := shown(model)

	for _, want := range []string{"Ready (1)", "In Progress (1)", "fix Fix the login", "docs Write the docs", "build-1 claude · Running"} {
		if !strings.Contains(board, want) {
			t.Fatalf("the board has no %q:\n%s", want, board)
		}
	}
}

// TestAnEndedRunLeavesTheBoardAndTheTaskMovesColumn proves that the board shows only open Runs.
func TestAnEndedRunLeavesTheBoardAndTheTaskMovesColumn(t *testing.T) {
	building := run.Run{ID: "fix/build-1", TaskID: "fix", Step: "build", Worker: "claude", State: run.Running}
	ended := building
	ended.State, ended.Outcome = run.Done, run.OutcomeDone
	model := fed(t,
		event.Event{Time: noon, Kind: event.TaskFound, Task: task.Task{ID: "fix", Title: "Fix", State: task.InProgress}},
		event.Event{Time: noon, Kind: event.RunStarted, Run: building},
		event.Event{Time: noon, Kind: event.RunEnded, Run: ended},
		event.Event{Time: noon, Kind: event.TaskChanged, Task: task.Task{ID: "fix", Title: "Fix", State: task.Done}},
	)

	board := shown(model)

	if strings.Contains(board, "· Running") || !strings.Contains(board, "Done (1)") || !strings.Contains(board, "In Progress (0)") {
		t.Fatalf("board:\n%s", board)
	}
}

// TestAWaitingRunShowsItsOpenQuestion proves that a person sees what a Run waits for.
func TestAWaitingRunShowsItsOpenQuestion(t *testing.T) {
	waiting := run.Run{ID: "fix/build-1", TaskID: "fix", Step: "build", Worker: "claude", State: run.Waiting,
		Questions: []run.Question{{Text: "Which port?", Asked: noon}}}
	model := fed(t,
		event.Event{Time: noon, Kind: event.TaskFound, Task: task.Task{ID: "fix", State: task.InProgress}},
		event.Event{Time: noon, Kind: event.RunFound, Run: waiting},
	)

	if board := shown(model); !strings.Contains(board, "? Which port?") {
		t.Fatalf("board:\n%s", board)
	}
}

// TestTextFromTheSourceCannotSendEscapeSequences proves that every Task and Run field goes through safetext.
func TestTextFromTheSourceCannotSendEscapeSequences(t *testing.T) {
	waiting := run.Run{ID: "fix/build-1", TaskID: "fix", Step: "build", Worker: "w\x1b]52;c;d2s=\a", State: run.Waiting,
		Questions: []run.Question{{Text: "q\x1b]52;c;cQ==\a\nfake", Asked: noon}}}
	model := fed(t,
		event.Event{Time: noon, Kind: event.TaskFound, Task: task.Task{ID: "fix", Title: "t\x1b]52;c;dA==\a\u202e", State: task.InProgress}},
		event.Event{Time: noon, Kind: event.TaskFound, Task: task.Task{ID: "old", Title: "o", State: task.NotDone, NotDoneReason: "r\x1b]52;c;cg==\a"}},
		event.Event{Time: noon, Kind: event.RunFound, Run: waiting},
	)

	content := model.View().Content

	if strings.Contains(content, "\x1b]52") || strings.Contains(content, "\a") || strings.Contains(content, "\u202e") {
		t.Fatalf("raw control text reached the board: %q", content)
	}
	for _, want := range []string{`t\x1b]52;c;dA==\x07\u202e`, `r\x1b]52;c;cg==\x07`, `w\x1b]52;c;d2s=\x07`, `q\x1b]52;c;cQ==\x07 fake`} {
		if !strings.Contains(ansi.Strip(content), want) {
			t.Fatalf("the board has no escaped %q:\n%s", want, ansi.Strip(content))
		}
	}
}

// TestCtrlCCallsStopAndTheBoardSaysThatOrkaStops proves that the key takes the place of the signal.
func TestCtrlCCallsStopAndTheBoardSaysThatOrkaStops(t *testing.T) {
	stops := 0
	var model tea.Model = tui.New(make(chan event.Event), func() { stops++ })

	model, command := model.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})

	if stops != 1 || command != nil || !strings.Contains(shown(model), "Stopping") {
		t.Fatalf("stops = %d, command = %v, board:\n%s", stops, command, shown(model))
	}
}

// TestTheBoardEndsWhenTheLoopClosesItsEvents proves that orka exits once the loop has stopped.
func TestTheBoardEndsWhenTheLoopClosesItsEvents(t *testing.T) {
	events := make(chan event.Event)
	var output bytes.Buffer
	finished := make(chan error, 1)
	// The test has no terminal, so the program reads no keys.
	program := tea.NewProgram(tui.New(events, func() {}), tea.WithInput(nil), tea.WithOutput(&output), tea.WithoutSignalHandler())
	go func() {
		_, err := program.Run()
		finished <- err
	}()

	events <- event.Event{Time: noon, Kind: event.TaskFound, Task: task.Task{ID: "fix", State: task.Ready}}
	close(events)

	select {
	case err := <-finished:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the board still runs after the Events closed")
	}
}
