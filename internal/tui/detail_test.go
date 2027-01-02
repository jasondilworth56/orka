package tui_test

import (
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

var keyEnter = tea.KeyPressMsg{Code: tea.KeyEnter}

// taskFound gives the Event for a Task that the loop found.
func taskFound(found task.Task) event.Event {
	return event.Event{Time: noon, Kind: event.TaskFound, Task: found}
}

// runKnown gives the Event for a Run that ended before orka started.
func runKnown(known run.Run) event.Event {
	return event.Event{Time: noon, Kind: event.RunKnown, Run: known}
}

// TestTheDetailViewShowsTheTask proves that Enter shows the title, Task State, Priority, Not Done Reason and address.
func TestTheDetailViewShowsTheTask(t *testing.T) {
	model := fed(t, taskFound(task.Task{ID: "fix", Title: "Fix the login", State: task.NotDone, Priority: task.High,
		NotDoneReason: "punted", URL: "https://example.com/issues/7"}))

	model = pressed(model, keyEnter)

	testproject.AssertContains(t, shown(model), "fix Fix the login", "State: Not Done · Priority: high", "Not done: punted",
		"Address: https://example.com/issues/7", "No Runs yet")
}

// TestTheDetailViewShowsARunThatEndedBeforeOrkaStarted proves that the board keeps the history that the first pass sends.
func TestTheDetailViewShowsARunThatEndedBeforeOrkaStarted(t *testing.T) {
	failed := run.Run{ID: "fix/build-1", TaskID: "fix", Step: "build", Worker: "claude", State: run.Failed, Outcome: run.OutcomeFailed,
		Failure: "the agent stopped", Summary: "Tried a cache.\nIt did not fit.", Links: []string{"https://example.com/pull/7"}, Started: noon}
	model := fed(t, taskFound(task.Task{ID: "fix", Title: "Fix", State: task.NotDone}), runKnown(failed))

	model = pressed(model, keyEnter)

	testproject.AssertContains(t, shown(model), "Runs (1)", "fix/build-1  build by claude · Failed: failed", "Failure: the agent stopped",
		"Summary:", "Tried a cache.", "It did not fit.", "Link 1: https://example.com/pull/7")
}

// TestTheLinksOfTheNewestRunTakeTheLowestNumbers proves that the numbers count down the view, from the newest Run.
func TestTheLinksOfTheNewestRunTakeTheLowestNumbers(t *testing.T) {
	model := fed(t, taskFound(task.Task{ID: "fix", State: task.Done}),
		runKnown(run.Run{ID: "fix/build-1", TaskID: "fix", Step: "build", State: run.Done, Links: []string{"https://example.com/a", "https://example.com/b"}, Started: noon}),
		runKnown(run.Run{ID: "fix/review-1", TaskID: "fix", Step: "review", State: run.Done, Links: []string{"https://example.com/c"}, Started: noon.Add(time.Hour)}),
	)

	testproject.AssertContains(t, shown(pressed(model, keyEnter)), "Link 1: https://example.com/c", "Link 2: https://example.com/a", "Link 3: https://example.com/b")
}

// TestTheDetailViewGivesNoNumberToALinkPastTheNinth proves that a tenth link has no number key.
func TestTheDetailViewGivesNoNumberToALinkPastTheNinth(t *testing.T) {
	var links []string
	for index := range 10 {
		links = append(links, "https://example.com/"+strconv.Itoa(index+1))
	}
	model := fed(t, taskFound(task.Task{ID: "fix", State: task.Done}),
		runKnown(run.Run{ID: "fix/build-1", TaskID: "fix", Step: "build", State: run.Done, Links: links, Started: noon}))

	board := shown(pressed(model, keyEnter))

	testproject.AssertContains(t, board, "Link 9: https://example.com/9", "Link: https://example.com/10")
	if strings.Contains(board, "Link 10:") {
		t.Fatalf("board:\n%s", board)
	}
}

// TestAQuestionInTheDetailViewShowsItsOptionsAndItsAnswer proves that a person sees what was asked and how it was answered.
func TestAQuestionInTheDetailViewShowsItsOptionsAndItsAnswer(t *testing.T) {
	answered := run.Run{ID: "fix/build-1", TaskID: "fix", Step: "build", Worker: "claude", State: run.Done, Outcome: run.OutcomeDone,
		Questions: []run.Question{{Text: "Which port?", Options: []string{"80", "443"}, Asked: noon, Answer: "443", Answered: noon}}}
	model := fed(t, taskFound(task.Task{ID: "fix", State: task.Done}), runKnown(answered))

	model = pressed(model, keyEnter)

	testproject.AssertContains(t, shown(model), "? Which port?", "Options: 80 | 443", "Answer: 443")
}

// TestAQuestionWithNoAnswerSaysSoInTheDetailView proves that an open Question does not look answered.
func TestAQuestionWithNoAnswerSaysSoInTheDetailView(t *testing.T) {
	waiting := run.Run{ID: "fix/build-1", TaskID: "fix", Step: "build", Worker: "claude", State: run.Waiting,
		Questions: []run.Question{{Text: "Which port?", Asked: noon}}}
	model := fed(t, taskFound(task.Task{ID: "fix", State: task.InProgress}), event.Event{Time: noon, Kind: event.RunFound, Run: waiting})

	model = pressed(model, keyEnter)

	testproject.AssertContains(t, shown(model), "? Which port?", "no answer yet")
}

// TestTextFromTheSourceIsEscapedInTheDetailView proves that every Task and Run field in the view goes through safetext.
func TestTextFromTheSourceIsEscapedInTheDetailView(t *testing.T) {
	known := run.Run{ID: "fix/build-1", TaskID: "fix", Step: "build", Worker: "w\x1b]52;c;d2s=\a", State: run.Failed,
		Failure: "f\x1b[2J", Summary: "s\u202e", Links: []string{"l\a"},
		Questions: []run.Question{{Text: "q\x1b]52;c;cQ==\a", Options: []string{"o\x1b[31m"}, Asked: noon, Answer: "a\x1b[1m", Answered: noon}}}
	model := fed(t,
		taskFound(task.Task{ID: "fix", Title: "t\x1b]52;c;dA==\a", State: task.NotDone, NotDoneReason: "r\x1b[2J", URL: "/u\a"}),
		runKnown(known))

	model = pressed(model, keyEnter)

	content := model.View().Content
	if strings.Contains(content, "\x1b]52") || strings.Contains(content, "\a") || strings.Contains(content, "\u202e") ||
		strings.Contains(content, "\x1b[2J") {
		t.Fatalf("raw control text reached the detail view: %q", content)
	}
	testproject.AssertContains(t, ansi.Strip(content), `t\x1b]52;c;dA==\x07`, `r\x1b[2J`, `/u\x07`, `w\x1b]52;c;d2s=\x07`, `f\x1b[2J`,
		`s\u202e`, `l\x07`, `q\x1b]52;c;cQ==\x07`, `o\x1b[31m`, `a\x1b[1m`)
}

// TestTheDetailViewShowsTheRunsNewestFirst proves that the latest Run is at the top of the history.
func TestTheDetailViewShowsTheRunsNewestFirst(t *testing.T) {
	model := fed(t, taskFound(task.Task{ID: "fix", State: task.Done}),
		runKnown(run.Run{ID: "fix/review-1", TaskID: "fix", Step: "review", State: run.Done, Started: noon.Add(time.Hour)}),
		runKnown(run.Run{ID: "fix/design-1", TaskID: "fix", Step: "design", State: run.Done, Started: noon}),
	)

	board := shown(pressed(model, keyEnter))

	design, review := strings.Index(board, "fix/design-1"), strings.Index(board, "fix/review-1")
	if review < 0 || design < review {
		t.Fatalf("board:\n%s", board)
	}
}

// TestEscapeGoesBackFromTheDetailViewToTheBoard proves that the columns come back.
func TestEscapeGoesBackFromTheDetailViewToTheBoard(t *testing.T) {
	model := fed(t, taskFound(task.Task{ID: "fix", State: task.Ready}))

	board := shown(pressed(model, keyEnter, keyEsc))

	if strings.Contains(board, "Address:") || !strings.Contains(board, "Ready (1)") {
		t.Fatalf("board:\n%s", board)
	}
}

// TestTheOKeyInTheDetailViewOpensTheShownTask proves that o works from the detail view.
func TestTheOKeyInTheDetailViewOpensTheShownTask(t *testing.T) {
	model, opened := openBoard(t, "https://example.com/issues/7", nil)

	pressed(model, keyEnter, keyO)

	if want := []string{"https://example.com/issues/7"}; !slices.Equal(*opened, want) {
		t.Fatalf("opened = %q, want %q", *opened, want)
	}
}

// linkedBoard gives a Board with one Task and the Runs, and the list of addresses that the board gives to the opener.
func linkedBoard(t *testing.T, runs ...run.Run) (tea.Model, *[]string) {
	t.Helper()
	var opened []string
	actions := nobody
	actions.Open = func(given string) error {
		opened = append(opened, given)
		return nil
	}
	events := []event.Event{taskFound(task.Task{ID: "fix", Title: "Fix", State: task.Done})}
	for _, each := range runs {
		events = append(events, runKnown(each))
	}
	return fedWith(t, actions, events...), &opened
}

// TestTheNumberKeyInTheDetailViewOpensTheRunLink proves that 1 opens the first link of the Runs.
func TestTheNumberKeyInTheDetailViewOpensTheRunLink(t *testing.T) {
	model, opened := linkedBoard(t, run.Run{ID: "fix/build-1", TaskID: "fix", Step: "build", State: run.Done,
		Links: []string{"https://example.com/pull/7"}, Started: noon})

	pressed(model, keyEnter, keyOne)

	if want := []string{"https://example.com/pull/7"}; !slices.Equal(*opened, want) {
		t.Fatalf("opened = %q, want %q", *opened, want)
	}
}

// TestTheNumberKeyOpensTheLinkWithThatNumber proves that 2 opens the second link, even when it belongs to an earlier Run.
func TestTheNumberKeyOpensTheLinkWithThatNumber(t *testing.T) {
	model, opened := linkedBoard(t,
		run.Run{ID: "fix/build-1", TaskID: "fix", Step: "build", State: run.Done, Links: []string{"https://example.com/a"}, Started: noon},
		run.Run{ID: "fix/review-1", TaskID: "fix", Step: "review", State: run.Done, Links: []string{"https://example.com/b"}, Started: noon.Add(time.Hour)},
	)

	pressed(model, keyEnter, keyTwo)

	if want := []string{"https://example.com/a"}; !slices.Equal(*opened, want) {
		t.Fatalf("opened = %q, want %q", *opened, want)
	}
}

// TestTheNineKeyOpensTheNinthLinkWhenATaskHasTen proves that 9 still opens the ninth link when a tenth link has no number.
func TestTheNineKeyOpensTheNinthLinkWhenATaskHasTen(t *testing.T) {
	var links []string
	for index := range 10 {
		links = append(links, "https://example.com/"+strconv.Itoa(index+1))
	}
	model, opened := linkedBoard(t, run.Run{ID: "fix/build-1", TaskID: "fix", Step: "build", State: run.Done, Links: links, Started: noon})

	pressed(model, keyEnter, keyNine)

	if want := []string{"https://example.com/9"}; !slices.Equal(*opened, want) {
		t.Fatalf("opened = %q, want %q", *opened, want)
	}
}

// TestALinkThatIsNotHTTPSShowsWithNoNumberAndNeverReachesTheOpener proves that a Worker cannot make the board open a path or another scheme.
func TestALinkThatIsNotHTTPSShowsWithNoNumberAndNeverReachesTheOpener(t *testing.T) {
	unsafe := []string{"http://example.com/pull/7", "file:///etc/passwd", "/usr/bin/true", "-x", "javascript:alert(1)", "https:///no-host"}
	model, opened := linkedBoard(t, run.Run{ID: "fix/build-1", TaskID: "fix", Step: "build", State: run.Done,
		Links: append(slices.Clone(unsafe), "https://example.com/pull/8"), Started: noon})

	model = pressed(model, keyEnter, keyTwo, keyOne)

	board := shown(model)
	for _, link := range unsafe {
		testproject.AssertContains(t, board, "Link: "+link+" (not https: the board does not open it)")
	}
	testproject.AssertContains(t, board, "Link 1: https://example.com/pull/8")
	if want := []string{"https://example.com/pull/8"}; !slices.Equal(*opened, want) {
		t.Fatalf("opened = %q, want %q", *opened, want)
	}
}

// TestANumberWithNoRunLinkInTheDetailViewDoesNothing proves that a number key with no link to choose opens nothing.
func TestANumberWithNoRunLinkInTheDetailViewDoesNothing(t *testing.T) {
	model, opened := linkedBoard(t, run.Run{ID: "fix/build-1", TaskID: "fix", Step: "build", State: run.Done, Started: noon})

	board := shown(pressed(model, keyEnter, keyOne))

	if len(*opened) != 0 || strings.Contains(board, "Opening") {
		t.Fatalf("opened = %q, board:\n%s", *opened, board)
	}
}

// TestTheNumberKeysChooseTheOutcomeNotARunLink proves that while the person picks an Outcome, a number ends the Run and opens nothing.
func TestTheNumberKeysChooseTheOutcomeNotARunLink(t *testing.T) {
	var reports []report
	var opened []string
	actions := mergeReporter(&reports)
	actions.Open = func(given string) error {
		opened = append(opened, given)
		return nil
	}
	model := fedWith(t, actions,
		taskFound(task.Task{ID: "b", State: task.InProgress}),
		event.Event{Time: noon, Kind: event.RunFound, Run: run.Run{ID: "b/merge-1", TaskID: "b", Step: "merge", Worker: "human", State: run.Waiting,
			Links: []string{"https://example.com/pull/7"}}},
	)

	pressed(model, keyEnter, keyR, keyOne)

	if want := []report{{"b/merge-1", run.OutcomeDone}}; !slices.Equal(reports, want) || len(opened) != 0 {
		t.Fatalf("reports = %v, opened = %q", reports, opened)
	}
}

// TestTheRKeyInTheDetailViewEndsTheWaitingHumanRun proves that r works from the detail view.
func TestTheRKeyInTheDetailViewEndsTheWaitingHumanRun(t *testing.T) {
	model, reports := humanBoard(t, nil)

	pressed(model, keyDown, keyEnter, keyR, keyOne)

	if want := []report{{"b/merge-1", run.OutcomeDone}}; !slices.Equal(*reports, want) {
		t.Fatalf("reports = %+v, want %+v", *reports, want)
	}
}

// TestTheDetailViewClosesWhenItsTaskLeavesTheBoard proves that the view does not show another Task in its place.
func TestTheDetailViewClosesWhenItsTaskLeavesTheBoard(t *testing.T) {
	queue := make(chan event.Event, 3)
	queue <- taskFound(task.Task{ID: "a", State: task.Ready})
	queue <- taskFound(task.Task{ID: "b", State: task.Ready})
	var model tea.Model = tui.New(queue, func() {}, func() {}, nobody)
	model, _ = model.Update(tea.WindowSizeMsg{Width: 160, Height: 40})
	next := model.Init()
	model, next = model.Update(next())
	model, next = model.Update(next())
	model = pressed(model, keyEnter)

	queue <- event.Event{Time: noon, Kind: event.TaskGone, Task: task.Task{ID: "a", State: task.Ready}}
	model, _ = model.Update(next())

	board := shown(model)
	if strings.Contains(board, "Address:") || !strings.Contains(board, "The Task a left the board") {
		t.Fatalf("board:\n%s", board)
	}
}

// TestTheArrowKeysScrollALongDetailViewAndStopAtTheEnds proves that a person can read each line of a long history.
func TestTheArrowKeysScrollALongDetailViewAndStopAtTheEnds(t *testing.T) {
	events := []event.Event{taskFound(task.Task{ID: "fix", State: task.Done})}
	for index := range 40 {
		events = append(events, runKnown(run.Run{ID: run.ID("fix", "build", index+1), TaskID: "fix", Step: "build", State: run.Done,
			Started: noon.Add(time.Duration(index) * time.Minute)}))
	}
	model := pressed(fed(t, events...), keyEnter)
	testproject.AssertContains(t, shown(model), "fix/build-40 ", "more")

	for range 60 {
		model = pressed(model, keyDown)
	}
	bottom := shown(model)
	testproject.AssertContains(t, bottom, "fix/build-1 ", "above")
	if strings.Contains(bottom, "more") {
		t.Fatalf("the bottom of the view says that more lines follow:\n%s", bottom)
	}

	for range 60 {
		model = pressed(model, keyUp)
	}
	testproject.AssertContains(t, shown(model), "fix/build-40 ")
	if strings.Contains(shown(model), "above") {
		t.Fatalf("the top of the view says that lines are above:\n%s", shown(model))
	}
}
