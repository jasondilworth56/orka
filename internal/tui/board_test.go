package tui_test

import (
	"bytes"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/jasondilworth56/orka/internal/event"
	"github.com/jasondilworth56/orka/internal/run"
	"github.com/jasondilworth56/orka/internal/task"
	"github.com/jasondilworth56/orka/internal/testproject"
	"github.com/jasondilworth56/orka/internal/tui"
)

var noon = time.Date(2026, 12, 28, 12, 0, 0, 0, time.Local)

// nobody is Actions for a project with no human Step.
var nobody = tui.Actions{HumanStep: func(string) bool { return false }, StepOutcomes: outcomesOfStep, Report: func(string, run.Outcome) error { return nil }}

// outcomesOfStep gives the Outcomes of a Step whose name is its Step Kind, as the Project Settings would.
func outcomesOfStep(step string) []run.Outcome {
	return run.OutcomesFor(step)
}

// fed gives a Board after each Event goes through Update, as the Bubble Tea program would send them.
func fed(t *testing.T, events ...event.Event) tea.Model {
	t.Helper()
	return fedWith(t, nobody, events...)
}

// fedWith is fed for a project whose human Steps and reports actions gives.
func fedWith(t *testing.T, actions tui.Actions, events ...event.Event) tea.Model {
	t.Helper()
	return fedWithCalls(t, actions, func() {}, func() {}, events...)
}

// fedWithCalls is fedWith for a Board that calls stop on Ctrl-C and startDrain on a confirmed drain.
func fedWithCalls(t *testing.T, actions tui.Actions, stop, startDrain func(), events ...event.Event) tea.Model {
	t.Helper()
	queue := make(chan event.Event, len(events))
	for _, each := range events {
		queue <- each
	}
	close(queue)
	var model tea.Model = tui.New(queue, stop, startDrain, actions)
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

// TestTheParallelRunsOfOneTaskShowAsSeparateRuns proves that a branch shows each of its open Runs on its own line.
func TestTheParallelRunsOfOneTaskShowAsSeparateRuns(t *testing.T) {
	reviewing := run.Run{ID: "fix/review-1", TaskID: "fix", Step: "review", Worker: "claude", State: run.Running}
	writing := run.Run{ID: "fix/docs-1", TaskID: "fix", Step: "docs", Worker: "pi", State: run.Running}
	model := fed(t,
		event.Event{Time: noon, Kind: event.TaskFound, Task: task.Task{ID: "fix", Title: "Fix the login", State: task.InProgress}},
		event.Event{Time: noon, Kind: event.RunStarted, Run: reviewing},
		event.Event{Time: noon, Kind: event.RunStarted, Run: writing},
	)

	board := shown(model)

	for _, want := range []string{"2 open Runs", "review-1 claude · Running", "docs-1 pi · Running"} {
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

// TestTheColumnsShowNoRunThatEndedBeforeOrkaStarted proves that the board keeps a known Run for the detail view only.
func TestTheColumnsShowNoRunThatEndedBeforeOrkaStarted(t *testing.T) {
	ended := run.Run{ID: "fix/build-1", TaskID: "fix", Step: "build", Worker: "claude", State: run.Done, Outcome: run.OutcomeDone}
	model := fed(t,
		event.Event{Time: noon, Kind: event.TaskFound, Task: task.Task{ID: "fix", Title: "Fix", State: task.Done}},
		event.Event{Time: noon, Kind: event.RunKnown, Run: ended},
	)

	board := shown(model)

	if strings.Contains(board, "build-1") || !strings.Contains(board, "0 open Runs") {
		t.Fatalf("board:\n%s", board)
	}
}

// TestARunKnownEventAddsNoRecentLine proves that the history of the project does not fill the recent lines at start.
func TestARunKnownEventAddsNoRecentLine(t *testing.T) {
	ended := run.Run{ID: "fix/build-1", TaskID: "fix", Step: "build", Worker: "claude", State: run.Done, Outcome: run.OutcomeDone}
	model := fed(t, event.Event{Time: noon, Kind: event.RunKnown, Run: ended})

	if board := shown(model); strings.Contains(board, "Run known") {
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

// TestAWaitingMarkShowsItsReasonOnTheCard proves that a person sees why a Task that orka cannot move on waits.
func TestAWaitingMarkShowsItsReasonOnTheCard(t *testing.T) {
	model := fed(t,
		event.Event{Time: noon, Kind: event.TaskFound, Task: task.Task{ID: "fix", State: task.InProgress}},
		event.Event{Time: noon, Kind: event.WaitingChanged, Task: task.Task{ID: "fix", State: task.InProgress}, Message: "cannot rebase"},
	)

	if board := shown(model); !strings.Contains(board, "waits: cannot rebase") {
		t.Fatalf("board:\n%s", board)
	}
}

// TestAClearedWaitingMarkLeavesTheCard proves that the card stops to show a reason once orka removes the mark.
func TestAClearedWaitingMarkLeavesTheCard(t *testing.T) {
	model := fed(t,
		event.Event{Time: noon, Kind: event.TaskFound, Task: task.Task{ID: "fix", State: task.InProgress}},
		event.Event{Time: noon, Kind: event.WaitingChanged, Task: task.Task{ID: "fix", State: task.InProgress}, Message: "cannot rebase"},
		event.Event{Time: noon, Kind: event.WaitingChanged, Task: task.Task{ID: "fix", State: task.InProgress}},
	)

	if board := shown(model); strings.Contains(board, "waits:") {
		t.Fatalf("board:\n%s", board)
	}
}

// TestAWaitingChangedEventAddsNoRecentLine proves that the mark does not repeat the problem line above it.
func TestAWaitingChangedEventAddsNoRecentLine(t *testing.T) {
	model := fed(t,
		event.Event{Time: noon, Kind: event.TaskFound, Task: task.Task{ID: "fix", State: task.InProgress}},
		event.Event{Time: noon, Kind: event.WaitingChanged, Task: task.Task{ID: "fix", State: task.InProgress}, Message: "cannot rebase"},
	)

	if board := shown(model); strings.Contains(board, "Waiting changed") {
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
	var model tea.Model = tui.New(make(chan event.Event), func() { stops++ }, func() {}, nobody)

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
	program := tea.NewProgram(tui.New(events, func() {}, func() {}, nobody), tea.WithInput(nil), tea.WithOutput(&output), tea.WithoutSignalHandler())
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

// report is one call that the board made to end a Run.
type report struct {
	runID   string
	outcome run.Outcome
}

// humanBoard gives a Board with two human Runs that wait and one agent Run that waits for an answer.
// The reports that the board makes go into the returned list, and each one fails with err.
func humanBoard(t *testing.T, err error) (tea.Model, *[]report) {
	t.Helper()
	var reports []report
	actions := tui.Actions{
		HumanStep:    func(step string) bool { return step == "merge" },
		StepOutcomes: outcomesOfStep,
		Report: func(runID string, outcome run.Outcome) error {
			reports = append(reports, report{runID, outcome})
			return err
		},
	}
	return fedWith(t, actions, humanBoardEvents()...), &reports
}

// humanBoardEvents gives the Events of humanBoard: three Tasks, two human Runs that wait and one agent Run with a Question.
func humanBoardEvents() []event.Event {
	return []event.Event{
		{Time: noon, Kind: event.TaskFound, Task: task.Task{ID: "a", Title: "First", State: task.InProgress}},
		{Time: noon, Kind: event.TaskFound, Task: task.Task{ID: "b", Title: "Second", State: task.InProgress}},
		{Time: noon, Kind: event.TaskFound, Task: task.Task{ID: "c", Title: "Third", State: task.InProgress}},
		{Time: noon, Kind: event.RunFound, Run: run.Run{ID: "a/build-1", TaskID: "a", Step: "build", Worker: "claude", State: run.Waiting,
			Questions: []run.Question{{Text: "Which port?", Asked: noon}}}},
		{Time: noon, Kind: event.RunFound, Run: run.Run{ID: "b/merge-1", TaskID: "b", Step: "merge", Worker: "human", State: run.Waiting}},
		{Time: noon, Kind: event.RunFound, Run: run.Run{ID: "c/merge-1", TaskID: "c", Step: "merge", Worker: "human", State: run.Waiting}},
	}
}

// pressed sends each key to the board, and runs each command that a key gives, as the Bubble Tea program would.
func pressed(model tea.Model, keys ...tea.KeyPressMsg) tea.Model {
	for _, key := range keys {
		var command tea.Cmd
		model, command = model.Update(key)
		if command != nil {
			model, _ = model.Update(command())
		}
	}
	return model
}

var (
	keyR     = tea.KeyPressMsg{Code: 'r', Text: "r"}
	keyOne   = tea.KeyPressMsg{Code: '1', Text: "1"}
	keyTwo   = tea.KeyPressMsg{Code: '2', Text: "2"}
	keyThree = tea.KeyPressMsg{Code: '3', Text: "3"}
	keyNine  = tea.KeyPressMsg{Code: '9', Text: "9"}
	keyUp    = tea.KeyPressMsg{Code: tea.KeyUp}
	keyDown  = tea.KeyPressMsg{Code: tea.KeyDown}
	keyLeft  = tea.KeyPressMsg{Code: tea.KeyLeft}
	keyRight = tea.KeyPressMsg{Code: tea.KeyRight}
	keyEsc   = tea.KeyPressMsg{Code: tea.KeyEscape}
	keyS     = tea.KeyPressMsg{Code: 's', Text: "s"}
)

// TestTheRKeyEndsTheWaitingHumanRunOfTheSelectedTask proves that the key is a front for orka report.
func TestTheRKeyEndsTheWaitingHumanRunOfTheSelectedTask(t *testing.T) {
	model, reports := humanBoard(t, nil)

	model = pressed(model, keyDown, keyR, keyOne)

	if len(*reports) != 1 || (*reports)[0] != (report{"b/merge-1", run.OutcomeDone}) {
		t.Fatalf("reports = %v", *reports)
	}
	testproject.AssertContains(t, shown(model), "Run b/merge-1 ended with the outcome done")
}

// TestTheKeyOffersOnlyTheOutcomesThatOrkaReportAccepts proves that the person can choose no other Outcome.
func TestTheKeyOffersOnlyTheOutcomesThatOrkaReportAccepts(t *testing.T) {
	model, reports := humanBoard(t, nil)

	model = pressed(model, keyDown, keyR)

	testproject.AssertContains(t, shown(model), "End the Run b/merge-1 with the outcome: 1 done · 2 failed · Esc cancels")
	pressed(model, keyThree)
	if len(*reports) != 0 {
		t.Fatalf("a key after the last Outcome made a report: %v", *reports)
	}
}

// TestTheKeyOffersSplitAndPuntedForAHumanTriageRun proves that a person can triage from the board.
func TestTheKeyOffersSplitAndPuntedForAHumanTriageRun(t *testing.T) {
	var reports []report
	actions := tui.Actions{
		HumanStep:    func(string) bool { return true },
		StepOutcomes: outcomesOfStep,
		Report: func(runID string, outcome run.Outcome) error {
			reports = append(reports, report{runID, outcome})
			return nil
		},
	}
	model := fedWith(t, actions,
		event.Event{Time: noon, Kind: event.TaskFound, Task: task.Task{ID: "a", Title: "First", State: task.InProgress}},
		event.Event{Time: noon, Kind: event.RunFound, Run: run.Run{ID: "a/triage-1", TaskID: "a", Step: "triage", Worker: "human", State: run.Waiting}},
	)

	model = pressed(model, keyR)
	testproject.AssertContains(t, shown(model), "End the Run a/triage-1 with the outcome: 1 done · 2 split · 3 punted · 4 failed · Esc cancels")
	pressed(model, keyThree)

	if len(reports) != 1 || reports[0] != (report{"a/triage-1", run.OutcomePunted}) {
		t.Fatalf("reports = %v", reports)
	}
}

// TestTheDownKeySelectsTheNextTaskInTheColumn proves that down moves the selection one Task down its column.
func TestTheDownKeySelectsTheNextTaskInTheColumn(t *testing.T) {
	model, reports := humanBoard(t, nil)

	pressed(model, keyDown, keyDown, keyR, keyTwo)

	if len(*reports) != 1 || (*reports)[0] != (report{"c/merge-1", run.OutcomeFailed}) {
		t.Fatalf("reports = %v", *reports)
	}
}

// TestTheUpKeySelectsThePreviousTaskInTheColumn proves that up moves the selection one Task up its column.
func TestTheUpKeySelectsThePreviousTaskInTheColumn(t *testing.T) {
	model, reports := humanBoard(t, nil)

	pressed(model, keyDown, keyDown, keyUp, keyR, keyOne)

	if len(*reports) != 1 || (*reports)[0] != (report{"b/merge-1", run.OutcomeDone}) {
		t.Fatalf("reports = %v", *reports)
	}
}

// mergeReporter gives Actions whose merge Step has a Human Worker, and whose reports go into the list.
func mergeReporter(reports *[]report) tui.Actions {
	return tui.Actions{
		HumanStep:    func(step string) bool { return step == "merge" },
		StepOutcomes: outcomesOfStep,
		Report: func(runID string, outcome run.Outcome) error {
			*reports = append(*reports, report{runID, outcome})
			return nil
		},
	}
}

// TestTheArrowKeysSelectATaskInEachColumn proves that the selection moves across all four columns.
func TestTheArrowKeysSelectATaskInEachColumn(t *testing.T) {
	var reports []report
	model := fedWith(t, mergeReporter(&reports),
		event.Event{Time: noon, Kind: event.TaskFound, Task: task.Task{ID: "a", State: task.Ready}},
		event.Event{Time: noon, Kind: event.TaskFound, Task: task.Task{ID: "b", State: task.InProgress}},
		event.Event{Time: noon, Kind: event.TaskFound, Task: task.Task{ID: "c", State: task.Done}},
		event.Event{Time: noon, Kind: event.TaskFound, Task: task.Task{ID: "d", State: task.NotDone}},
		event.Event{Time: noon, Kind: event.RunFound, Run: run.Run{ID: "b/merge-1", TaskID: "b", Step: "merge", Worker: "human", State: run.Waiting}},
		event.Event{Time: noon, Kind: event.RunFound, Run: run.Run{ID: "c/merge-1", TaskID: "c", Step: "merge", Worker: "human", State: run.Waiting}},
		event.Event{Time: noon, Kind: event.RunFound, Run: run.Run{ID: "d/merge-1", TaskID: "d", Step: "merge", Worker: "human", State: run.Waiting}},
	)

	pressed(model, keyRight, keyR, keyOne, keyRight, keyR, keyOne, keyRight, keyR, keyOne)

	want := []report{{"b/merge-1", run.OutcomeDone}, {"c/merge-1", run.OutcomeDone}, {"d/merge-1", run.OutcomeDone}}
	if !slices.Equal(reports, want) {
		t.Fatalf("reports = %v, want %v", reports, want)
	}
}

// TestTheRightKeySkipsColumnsWithNoTasks proves that the selection moves to the next column that has Tasks.
func TestTheRightKeySkipsColumnsWithNoTasks(t *testing.T) {
	var reports []report
	model := fedWith(t, mergeReporter(&reports),
		event.Event{Time: noon, Kind: event.TaskFound, Task: task.Task{ID: "a", State: task.Ready}},
		event.Event{Time: noon, Kind: event.TaskFound, Task: task.Task{ID: "d", State: task.NotDone}},
		event.Event{Time: noon, Kind: event.RunFound, Run: run.Run{ID: "d/merge-1", TaskID: "d", Step: "merge", Worker: "human", State: run.Waiting}},
	)

	pressed(model, keyRight, keyR, keyOne)

	if len(reports) != 1 || reports[0] != (report{"d/merge-1", run.OutcomeDone}) {
		t.Fatalf("reports = %v", reports)
	}
}

// TestTheLeftKeySkipsColumnsWithNoTasks proves that the selection moves back to the previous column that has Tasks.
func TestTheLeftKeySkipsColumnsWithNoTasks(t *testing.T) {
	var reports []report
	model := fedWith(t, mergeReporter(&reports),
		event.Event{Time: noon, Kind: event.TaskFound, Task: task.Task{ID: "a", State: task.Ready}},
		event.Event{Time: noon, Kind: event.TaskFound, Task: task.Task{ID: "d", State: task.NotDone}},
		event.Event{Time: noon, Kind: event.RunFound, Run: run.Run{ID: "a/merge-1", TaskID: "a", Step: "merge", Worker: "human", State: run.Waiting}},
		event.Event{Time: noon, Kind: event.RunFound, Run: run.Run{ID: "d/merge-1", TaskID: "d", Step: "merge", Worker: "human", State: run.Waiting}},
	)

	pressed(model, keyRight, keyLeft, keyR, keyOne)

	if len(reports) != 1 || reports[0] != (report{"a/merge-1", run.OutcomeDone}) {
		t.Fatalf("reports = %v", reports)
	}
}

// TestTheSelectionMovesToTheNearestTaskWhenItsTaskLeavesTheBoard proves that a Task that leaves the board hands the selection to its neighbour.
func TestTheSelectionMovesToTheNearestTaskWhenItsTaskLeavesTheBoard(t *testing.T) {
	var reports []report
	model := fedWith(t, mergeReporter(&reports),
		event.Event{Time: noon, Kind: event.TaskFound, Task: task.Task{ID: "a", State: task.Ready}},
		event.Event{Time: noon, Kind: event.TaskFound, Task: task.Task{ID: "b", State: task.Ready}},
		event.Event{Time: noon, Kind: event.TaskFound, Task: task.Task{ID: "c", State: task.Ready}},
		event.Event{Time: noon, Kind: event.RunFound, Run: run.Run{ID: "b/merge-1", TaskID: "b", Step: "merge", Worker: "human", State: run.Waiting}},
		event.Event{Time: noon, Kind: event.TaskGone, Task: task.Task{ID: "a"}},
	)

	pressed(model, keyR, keyOne)

	if len(reports) != 1 || reports[0] != (report{"b/merge-1", run.OutcomeDone}) {
		t.Fatalf("reports = %v", reports)
	}
}

// TestTheRKeyAsksWhichRunEndsWhenTheTaskHasTwoWaitingHumanRuns proves that the person picks the Run before the Outcome.
func TestTheRKeyAsksWhichRunEndsWhenTheTaskHasTwoWaitingHumanRuns(t *testing.T) {
	var reports []report
	model := fedWith(t, mergeReporter(&reports),
		event.Event{Time: noon, Kind: event.TaskFound, Task: task.Task{ID: "b", State: task.InProgress}},
		event.Event{Time: noon, Kind: event.RunFound, Run: run.Run{ID: "b/merge-1", TaskID: "b", Step: "merge", Worker: "human", State: run.Waiting}},
		event.Event{Time: noon, Kind: event.RunFound, Run: run.Run{ID: "b/merge-2", TaskID: "b", Step: "merge", Worker: "human", State: run.Waiting}},
	)

	model = pressed(model, keyR)
	testproject.AssertContains(t, shown(model), "End which Run: 1 b/merge-1 · 2 b/merge-2 · Esc cancels")
	pressed(model, keyTwo, keyOne)

	if len(reports) != 1 || reports[0] != (report{"b/merge-2", run.OutcomeDone}) {
		t.Fatalf("reports = %v", reports)
	}
}

// TestTheRKeyDoesNothingForATaskWithNoWaitingHumanRun proves that r needs a human Run that waits on the selected Task.
func TestTheRKeyDoesNothingForATaskWithNoWaitingHumanRun(t *testing.T) {
	model, reports := humanBoard(t, nil)

	model = pressed(model, keyR, keyOne)

	if len(*reports) != 0 || strings.Contains(shown(model), "with the outcome") {
		t.Fatalf("reports = %v, board:\n%s", *reports, shown(model))
	}
}

// TestTheSelectedTaskBelowTheBottomOfAColumnIsShown proves that the column scrolls to the selected Task.
func TestTheSelectedTaskBelowTheBottomOfAColumnIsShown(t *testing.T) {
	events := []event.Event{}
	for number := 1; number <= 30; number++ {
		id := strconv.Itoa(number)
		events = append(events, event.Event{Time: noon, Kind: event.TaskFound, Task: task.Task{ID: id, Title: "Task " + id, State: task.Ready}})
	}
	model := fed(t, events...)
	for range 29 {
		model = pressed(model, keyDown)
	}

	testproject.AssertContains(t, shown(model), "▶30 Task 30")
}

// TestEscapeClosesTheOutcomeChoiceWithNoReport proves that a person can change their mind.
func TestEscapeClosesTheOutcomeChoiceWithNoReport(t *testing.T) {
	model, reports := humanBoard(t, nil)

	model = pressed(model, keyDown, keyR, keyEsc, keyOne)

	if len(*reports) != 0 || !strings.Contains(shown(model), "r ends its waiting human Run") {
		t.Fatalf("reports = %v, board:\n%s", *reports, shown(model))
	}
}

// TestTheBoardShowsWhyAReportFailed proves that a refused report does not look like a success.
func TestTheBoardShowsWhyAReportFailed(t *testing.T) {
	model, _ := humanBoard(t, errors.New("the Run b/merge-1 has already ended (Done)"))

	model = pressed(model, keyDown, keyR, keyOne)

	testproject.AssertContains(t, shown(model), "Cannot end the Run b/merge-1: the Run b/merge-1 has already ended (Done)")
}

// TestTheRKeyIgnoresARunWhoseStepHasNoHumanWorker proves that the board reads the Worker from the settings, not from the Run Record.
func TestTheRKeyIgnoresARunWhoseStepHasNoHumanWorker(t *testing.T) {
	model := fed(t,
		event.Event{Time: noon, Kind: event.TaskFound, Task: task.Task{ID: "a", State: task.InProgress}},
		event.Event{Time: noon, Kind: event.RunFound, Run: run.Run{ID: "a/merge-1", TaskID: "a", Step: "merge", Worker: "human", State: run.Waiting}},
	)

	model = pressed(model, keyR)

	if board := shown(model); strings.Contains(board, "with the outcome") {
		t.Fatalf("board:\n%s", board)
	}
}

// keyD is the d key, which asks for a drain.
var keyD = tea.KeyPressMsg{Code: 'd', Text: "d"}

// mergeSteps is Actions for a project whose merge Step has a Human Worker.
func mergeSteps() tui.Actions {
	return tui.Actions{HumanStep: func(step string) bool { return step == "merge" }, StepOutcomes: outcomesOfStep, Report: func(string, run.Outcome) error { return nil }}
}

// drainCounter gives a Board whose drain counts each call, and the counter.
func drainCounter() (tea.Model, *int) {
	drains := new(int)
	var model tea.Model = tui.New(make(chan event.Event), func() {}, func() { *drains++ }, nobody)
	return model, drains
}

// TestASecondDPressStartsTheDrain proves that the first d only asks, and the second d starts the drain.
func TestASecondDPressStartsTheDrain(t *testing.T) {
	model, drains := drainCounter()

	model = pressed(model, keyD)
	if *drains != 0 {
		t.Fatalf("the first d started a drain")
	}
	pressed(model, keyD)

	if *drains != 1 {
		t.Fatalf("drains = %d, want 1 after the second d", *drains)
	}
}

// TestAnyOtherKeyCancelsTheDrainQuestion proves that a drain needs two d presses in a row.
func TestAnyOtherKeyCancelsTheDrainQuestion(t *testing.T) {
	model, drains := drainCounter()
	keyX := tea.KeyPressMsg{Code: 'x', Text: "x"}

	model = pressed(model, keyD, keyX, keyD)

	if *drains != 0 {
		t.Fatalf("drains = %d, want 0 because x cancelled the first d", *drains)
	}
	testproject.AssertContains(t, shown(model), "Press d again to drain orka")
}

// TestTheBoardSaysThatOrkaDrainsAndCountsItsAgentAndProgramRuns proves that a human Run does not count as a Run to wait for.
func TestTheBoardSaysThatOrkaDrainsAndCountsItsAgentAndProgramRuns(t *testing.T) {
	model := fedWith(t, mergeSteps(),
		event.Event{Time: noon, Kind: event.DrainStarted, Message: "orka starts no new Runs"},
		event.Event{Time: noon, Kind: event.TaskFound, Task: task.Task{ID: "a", State: task.InProgress}},
		event.Event{Time: noon, Kind: event.RunFound, Run: run.Run{ID: "a/build-1", TaskID: "a", Step: "build", Worker: "claude", State: run.Running}},
		event.Event{Time: noon, Kind: event.RunFound, Run: run.Run{ID: "a/merge-1", TaskID: "a", Step: "merge", Worker: "human", State: run.Waiting}},
	)

	board := shown(model)
	testproject.AssertContains(t, board, "draining: 1 agent and program Runs still open", "Draining: orka starts no new Runs")
}

// TestReportsStillWorkWhileOrkaDrains proves that a waiting human Run can end during a drain.
func TestReportsStillWorkWhileOrkaDrains(t *testing.T) {
	var reports []report
	actions := tui.Actions{
		HumanStep:    func(step string) bool { return step == "merge" },
		StepOutcomes: outcomesOfStep,
		Report: func(runID string, outcome run.Outcome) error {
			reports = append(reports, report{runID, outcome})
			return nil
		},
	}
	model := fedWith(t, actions,
		event.Event{Time: noon, Kind: event.DrainStarted, Message: "orka starts no new Runs"},
		event.Event{Time: noon, Kind: event.TaskFound, Task: task.Task{ID: "b", State: task.InProgress}},
		event.Event{Time: noon, Kind: event.RunFound, Run: run.Run{ID: "b/merge-1", TaskID: "b", Step: "merge", Worker: "human", State: run.Waiting}},
	)

	pressed(model, keyR, keyOne)

	if len(reports) != 1 || reports[0] != (report{"b/merge-1", run.OutcomeDone}) {
		t.Fatalf("reports = %v", reports)
	}
}

// TestTheDKeyStartsNoSecondDrainOnceOrkaDrains proves that the drain key does nothing after a drain has started.
func TestTheDKeyStartsNoSecondDrainOnceOrkaDrains(t *testing.T) {
	events := make(chan event.Event, 1)
	events <- event.Event{Time: noon, Kind: event.DrainStarted, Message: "orka starts no new Runs"}
	drains := 0
	var model tea.Model = tui.New(events, func() {}, func() { drains++ }, nobody)
	model, _ = model.Update(model.Init()())

	pressed(model, keyD, keyD)

	if drains != 0 {
		t.Fatalf("drains = %d, want 0 once orka drains", drains)
	}
}

// routingEvent gives the start-up Event that says whether Routing is on, with its Message.
func routingEvent(message string) event.Event {
	return event.Event{Time: noon, Kind: event.Routing, Message: message}
}

// TestTheUserSettingsMenuShowsRoutingOnAfterTheRoutingEvent proves that the menu keeps the Routing state of the start-up Event.
func TestTheUserSettingsMenuShowsRoutingOnAfterTheRoutingEvent(t *testing.T) {
	model := pressed(fed(t, routingEvent("on")), keyS)

	testproject.AssertContains(t, shown(model), "User Settings")
	testproject.AssertContains(t, shown(model), "Routing: on")
}

// TestTheUserSettingsMenuShowsRoutingOffForThisProject proves that the menu shows a project that turns Routing off.
func TestTheUserSettingsMenuShowsRoutingOffForThisProject(t *testing.T) {
	model := pressed(fed(t, routingEvent("off for this project")), keyS)

	testproject.AssertContains(t, shown(model), "Routing: off for this project")
}

// TestTheUserSettingsMenuSaysRoutingIsNotKnownYetBeforeTheRoutingEvent proves that the menu does not guess the Routing state.
func TestTheUserSettingsMenuSaysRoutingIsNotKnownYetBeforeTheRoutingEvent(t *testing.T) {
	model := pressed(fed(t), keyS)

	testproject.AssertContains(t, shown(model), "Routing: not known yet")
}

// TestTheSKeyOpensTheUserSettingsInPlaceOfTheColumns proves that the menu takes the place of the Task columns.
func TestTheSKeyOpensTheUserSettingsInPlaceOfTheColumns(t *testing.T) {
	model := pressed(fed(t, routingEvent("on")), keyS)

	if strings.Contains(shown(model), "Ready (") || !strings.Contains(shown(model), "User Settings") {
		t.Fatalf("the board with the settings open:\n%s", shown(model))
	}
}

// TestEscClosesTheUserSettingsMenu proves that Esc brings the Task columns back.
func TestEscClosesTheUserSettingsMenu(t *testing.T) {
	model := pressed(fed(t, routingEvent("on")), keyS, keyEsc)

	if strings.Contains(shown(model), "User Settings") || !strings.Contains(shown(model), "Ready (") {
		t.Fatalf("the board after Esc:\n%s", shown(model))
	}
}

// TestASecondSKeyClosesTheUserSettingsMenu proves that s also closes the menu it opened.
func TestASecondSKeyClosesTheUserSettingsMenu(t *testing.T) {
	model := pressed(fed(t, routingEvent("on")), keyS, keyS)

	if strings.Contains(shown(model), "User Settings") {
		t.Fatalf("the board after the second s:\n%s", shown(model))
	}
}

var keyHelpMark = tea.KeyPressMsg{Code: '?', Text: "?"}

// TestTheQuestionMarkShowsEachKeyWithWhatItDoes proves that the help view names every key of the board.
func TestTheQuestionMarkShowsEachKeyWithWhatItDoes(t *testing.T) {
	model, _ := humanBoard(t, nil)

	model = pressed(model, keyHelpMark)

	board := shown(model)
	for _, entry := range tui.BoardKeys() {
		testproject.AssertContains(t, board, entry.Label)
		testproject.AssertContains(t, board, entry.Does)
	}
}

// TestTheFooterSaysThatTheQuestionMarkShowsTheKeys proves that a person can find the help view.
func TestTheFooterSaysThatTheQuestionMarkShowsTheKeys(t *testing.T) {
	model, _ := humanBoard(t, nil)

	testproject.AssertContains(t, shown(model), "? keys")
}

// TestEscapeClosesTheHelpViewAndTheSelectionStays proves that Esc leaves the selected Task as it was.
func TestEscapeClosesTheHelpViewAndTheSelectionStays(t *testing.T) {
	events := append(humanBoardEvents(),
		event.Event{Time: noon, Kind: event.TaskFound, Task: task.Task{ID: "x", Title: "Fifth", State: task.Done}},
		event.Event{Time: noon, Kind: event.TaskFound, Task: task.Task{ID: "y", Title: "Sixth", State: task.Done}},
	)
	model := pressed(fed(t, events...), keyRight, keyDown)
	before := shown(model)
	testproject.AssertContains(t, before, "▶y Sixth")

	model = pressed(model, keyHelpMark)
	if shown(model) == before {
		t.Fatal("the help view did not open")
	}
	model = pressed(model, keyEsc)

	if got := shown(model); got != before {
		t.Fatalf("the board after Esc differs from the board before:\n%s\n---\n%s", got, before)
	}
}

// TestTheQuestionMarkClosesTheHelpView proves that the key that opens the help view also closes it.
func TestTheQuestionMarkClosesTheHelpView(t *testing.T) {
	model, _ := humanBoard(t, nil)
	before := shown(model)

	model = pressed(model, keyHelpMark, keyHelpMark)

	if got := shown(model); got != before {
		t.Fatalf("the board after ? ? differs from the board before:\n%s", got)
	}
}

// TestKeysOtherThanEscapeAndTheQuestionMarkDoNothingInTheHelpView proves that r cannot end a Run behind the help view.
func TestKeysOtherThanEscapeAndTheQuestionMarkDoNothingInTheHelpView(t *testing.T) {
	model, reports := humanBoard(t, nil)

	model = pressed(model, keyHelpMark, keyR, keyOne, keyDown)

	if len(*reports) != 0 {
		t.Fatalf("a Run ended behind the help view: %v", *reports)
	}
	testproject.AssertContains(t, shown(model), "Esc or ? closes the keys")
}

// TestCtrlCStopsOrkaFromTheHelpView proves that the help view does not trap the person.
func TestCtrlCStopsOrkaFromTheHelpView(t *testing.T) {
	stopped := false
	var model tea.Model = tui.New(make(chan event.Event), func() { stopped = true }, func() {}, nobody)

	pressed(model, keyHelpMark, tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})

	if !stopped {
		t.Fatal("Ctrl-C did not call stop")
	}
}

// keyCtrlC is Ctrl-C, which stops orka.
var keyCtrlC = tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}

// sweepCandidates gives each key that the sweep tries: every printable ASCII character, the arrows and the other named keys.
func sweepCandidates() []tea.KeyPressMsg {
	candidates := []tea.KeyPressMsg{{Code: tea.KeyUp}, {Code: tea.KeyDown}, {Code: tea.KeyLeft}, {Code: tea.KeyRight},
		{Code: tea.KeyEnter}, {Code: tea.KeyTab}, {Code: tea.KeyEscape}, {Code: tea.KeyBackspace}, {Code: tea.KeySpace, Text: " "}, keyCtrlC}
	for character := '!'; character <= '~'; character++ {
		candidates = append(candidates, tea.KeyPressMsg{Code: character, Text: string(character)})
	}
	return candidates
}

// sweepBoardEvents gives the Events of humanBoard and a fourth Task with two waiting human Runs, so that r asks which Run.
func sweepBoardEvents() []event.Event {
	return append(humanBoardEvents(),
		event.Event{Time: noon, Kind: event.TaskFound, Task: task.Task{ID: "d", Title: "Fourth", State: task.InProgress}},
		event.Event{Time: noon, Kind: event.RunFound, Run: run.Run{ID: "d/merge-1", TaskID: "d", Step: "merge", Worker: "human", State: run.Waiting}},
		event.Event{Time: noon, Kind: event.RunFound, Run: run.Run{ID: "d/merge-2", TaskID: "d", Step: "merge", Worker: "human", State: run.Waiting}},
	)
}

// sweepMode is a state of the board that the sweep puts the board in before it presses a candidate key.
type sweepMode struct {
	name      string
	selecting []tea.KeyPressMsg
	opening   []tea.KeyPressMsg
	// shows is in the footer once the mode is open. It proves that the sweep is in the mode that it names.
	shows string
	// anyKeyCloses is true where any key closes the mode, as the footer of that mode says. There a key counts only
	// if the board after it differs from the board before the mode opened.
	anyKeyCloses bool
}

// sweptBoard gives a Board in the mode, and the view that a key that press does not handle leaves.
func sweptBoard(t *testing.T, mode sweepMode, stop, startDrain func()) (tea.Model, string) {
	t.Helper()
	actions := tui.Actions{HumanStep: func(step string) bool { return step == "merge" }, StepOutcomes: outcomesOfStep, Report: func(string, run.Outcome) error { return nil }}
	model := pressed(fedWithCalls(t, actions, stop, startDrain, sweepBoardEvents()...), mode.selecting...)
	unhandled := shown(model)
	model = pressed(model, mode.opening...)
	if !mode.anyKeyCloses {
		unhandled = shown(model)
	}
	return model, unhandled
}

// handledIn reports whether press does something with the key in the mode: it changes the board, gives a Cmd, or calls stop or startDrain.
func handledIn(t *testing.T, mode sweepMode, key tea.KeyPressMsg) bool {
	t.Helper()
	calls := 0
	count := func() { calls++ }
	model, unhandled := sweptBoard(t, mode, count, count)
	model, command := model.Update(key)
	return command != nil || calls > 0 || shown(model) != unhandled
}

// TestEachKeyThatPressHandlesIsInTheHelpView proves that a key cannot work and stay out of the help view.
// The sweep does not read the help table to choose its keys, so it finds a key that press handles and the table forgets.
func TestEachKeyThatPressHandlesIsInTheHelpView(t *testing.T) {
	listed := map[string]bool{}
	for _, entry := range tui.BoardKeys() {
		for _, key := range entry.Keys {
			listed[key] = true
		}
	}
	modes := []sweepMode{
		{name: "the board", shows: "? keys"},
		{name: "the help view", opening: []tea.KeyPressMsg{keyHelpMark}, shows: "Esc or ? closes the keys"},
		{name: "the choice of a Run", selecting: []tea.KeyPressMsg{keyDown, keyDown, keyDown}, opening: []tea.KeyPressMsg{keyR},
			shows: "End which Run: 1 d/merge-1 · 2 d/merge-2", anyKeyCloses: true},
		{name: "the choice of an Outcome", selecting: []tea.KeyPressMsg{keyDown}, opening: []tea.KeyPressMsg{keyR},
			shows: "End the Run b/merge-1 with the outcome", anyKeyCloses: true},
		{name: "the drain question", opening: []tea.KeyPressMsg{keyD}, shows: "Press d again to drain orka", anyKeyCloses: true},
		{name: "the User Settings", opening: []tea.KeyPressMsg{keyS}, shows: "Esc closes the settings"},
		{name: "the detail view", opening: []tea.KeyPressMsg{keyEnter}, shows: "Esc goes back"},
	}

	for _, mode := range modes {
		model, _ := sweptBoard(t, mode, func() {}, func() {})
		testproject.AssertContains(t, shown(model), mode.shows)
		for _, candidate := range sweepCandidates() {
			if handledIn(t, mode, candidate) && !listed[candidate.String()] {
				t.Errorf("in %s, press handles %q, and the help view does not list it", mode.name, candidate.String())
			}
		}
	}
}

var keyO = tea.KeyPressMsg{Code: 'o', Text: "o"}

// openBoard gives a Board with one Task at the address, and the list of addresses that the board gives to the opener.
// The opener fails with err.
func openBoard(t *testing.T, address string, err error) (tea.Model, *[]string) {
	t.Helper()
	var opened []string
	actions := nobody
	actions.Open = func(given string) error {
		opened = append(opened, given)
		return err
	}
	model := fedWith(t, actions, event.Event{Time: noon, Kind: event.TaskFound, Task: task.Task{ID: "a", Title: "First", State: task.Ready, URL: address}})
	return model, &opened
}

// TestTheOKeyOpensTheAddressOfTheSelectedTask proves that the board gives the opener the address of the Task that the arrow keys chose.
func TestTheOKeyOpensTheAddressOfTheSelectedTask(t *testing.T) {
	model, opened := openBoard(t, "https://github.com/owner/project/issues/7", nil)

	pressed(model, keyO)

	if want := []string{"https://github.com/owner/project/issues/7"}; !slices.Equal(*opened, want) {
		t.Fatalf("opened = %q, want %q", *opened, want)
	}
}

// TestTheOKeyOpensTheFilePathOfAMarkdownTask proves that an absolute path is an address that the board accepts.
func TestTheOKeyOpensTheFilePathOfAMarkdownTask(t *testing.T) {
	model, opened := openBoard(t, "/home/me/project/.tasks/a.md", nil)

	pressed(model, keyO)

	if want := []string{"/home/me/project/.tasks/a.md"}; !slices.Equal(*opened, want) {
		t.Fatalf("opened = %q, want %q", *opened, want)
	}
}

// TestTheOKeyRefusesAnAddressThatStartsWithAHyphen proves that the opener cannot take an address for one of its options.
func TestTheOKeyRefusesAnAddressThatStartsWithAHyphen(t *testing.T) {
	model, opened := openBoard(t, "--help", nil)

	model = pressed(model, keyO)

	if len(*opened) != 0 {
		t.Fatalf("opened = %q, want nothing", *opened)
	}
	testproject.AssertContains(t, shown(model), "Cannot open the Task a: the address starts with a hyphen: --help")
}

// TestTheOKeyRefusesAnAddressThatIsNotHTTPS proves that the board gives the opener no other kind of URL.
func TestTheOKeyRefusesAnAddressThatIsNotHTTPS(t *testing.T) {
	for _, address := range []string{"http://example.com/issues/7", "file:///etc/passwd", "ssh://host/path", "https:///no-host", "issues/7"} {
		model, opened := openBoard(t, address, nil)

		model = pressed(model, keyO)

		if len(*opened) != 0 {
			t.Errorf("%q: opened = %q, want nothing", address, *opened)
		}
		testproject.AssertContains(t, shown(model), "the address is not an https address or an absolute path: "+address)
	}
}

// TestTheOKeyRefusesATaskWithNoAddress proves that the board says why nothing opens.
func TestTheOKeyRefusesATaskWithNoAddress(t *testing.T) {
	model, opened := openBoard(t, "", nil)

	model = pressed(model, keyO)

	if len(*opened) != 0 {
		t.Fatalf("opened = %q, want nothing", *opened)
	}
	testproject.AssertContains(t, shown(model), "Cannot open the Task a: the Task has no address")
}

// TestTheNoticeGivesTheErrorAndTheAddressWhenTheOpenerFails proves that a person with no desktop can still copy the address.
func TestTheNoticeGivesTheErrorAndTheAddressWhenTheOpenerFails(t *testing.T) {
	model, _ := openBoard(t, "https://github.com/owner/project/issues/7", errors.New("no display"))

	model = pressed(model, keyO)

	testproject.AssertContains(t, shown(model), "Cannot open https://github.com/owner/project/issues/7: no display")
}

// TestTheNoticeShowsTheAddressWhenTheOpenerSucceeds proves that the address shows even when a desktop opens it.
func TestTheNoticeShowsTheAddressWhenTheOpenerSucceeds(t *testing.T) {
	model, _ := openBoard(t, "https://github.com/owner/project/issues/7", nil)

	model = pressed(model, keyO)

	testproject.AssertContains(t, shown(model), "Opened https://github.com/owner/project/issues/7")
}

// TestTheOKeyDoesNothingWhileThePersonChoosesAnOutcome proves that o is not a way past the Outcome choice.
func TestTheOKeyDoesNothingWhileThePersonChoosesAnOutcome(t *testing.T) {
	var opened []string
	actions := mergeSteps()
	actions.Open = func(address string) error {
		opened = append(opened, address)
		return nil
	}
	model := fedWith(t, actions,
		event.Event{Time: noon, Kind: event.TaskFound, Task: task.Task{ID: "a", State: task.InProgress, URL: "https://example.com/a"}},
		event.Event{Time: noon, Kind: event.RunFound, Run: run.Run{ID: "a/merge-1", TaskID: "a", Step: "merge", Worker: "human", State: run.Waiting}},
	)

	pressed(model, keyR, keyO)

	if len(opened) != 0 {
		t.Fatalf("opened = %q, want nothing", opened)
	}
}
