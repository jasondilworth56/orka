// Package tui draws the board of Tasks and their open Runs from the loop's Events.
// It never asks the loop or the Source directly.
package tui

import (
	"fmt"
	"io"
	"maps"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/jasondilworth56/orka/internal/event"
	"github.com/jasondilworth56/orka/internal/printer"
	"github.com/jasondilworth56/orka/internal/run"
	"github.com/jasondilworth56/orka/internal/safetext"
	"github.com/jasondilworth56/orka/internal/task"
)

// recentLines is how many of the last Events the board shows under the columns.
const recentLines = 5

// maxLinkNumber is the largest number that a Run link gets, because a number key is one digit.
const maxLinkNumber = 9

// columns are the Task States in the order that the board shows them.
var columns = []task.State{task.Ready, task.InProgress, task.Done, task.NotDone}

// Run shows the board until the events channel closes. On Ctrl-C it calls stop and goes on drawing while orka stops.
// When the person confirms a drain, it calls startDrain.
func Run(events <-chan event.Event, stop, startDrain func(), actions Actions, output io.Writer) error {
	program := tea.NewProgram(New(events, stop, startDrain, actions), tea.WithOutput(output), tea.WithoutSignalHandler())
	_, err := program.Run()
	return err
}

// eventMsg carries one Event from the loop into Update.
type eventMsg event.Event

// closedMsg says that the loop closed its Events.
type closedMsg struct{}

// reportedMsg says how the report on a human Run ended.
type reportedMsg struct {
	runID   string
	outcome run.Outcome
	err     error
}

// openedMsg says how the system opener ended.
type openedMsg struct {
	address string
	err     error
}

// Actions is what the board needs to act for a person.
type Actions struct {
	// HumanStep reports whether a Step has a Human Worker. It comes from the Project Settings, not from the Run Record.
	HumanStep func(step string) bool
	// StepOutcomes gives the Outcomes of a Step, from the Project Settings.
	StepOutcomes func(step string) []run.Outcome
	// Report ends a human Run with an Outcome, as orka report does.
	Report func(runID string, outcome run.Outcome) error
	// Open gives an address of a Task or a Run link to the system opener, such as a browser. The board checks the address first.
	Open func(address string) error
}

// keyHelp is one line of the help view: the keys that press handles, how the view names them, and what they do.
type keyHelp struct {
	// keys are the strings that tea.KeyPressMsg.String() gives for these keys.
	keys  []string
	label string
	does  string
}

// boardKeys are the keys of the board, in the order of the help view. Add each new key that press handles.
var boardKeys = []keyHelp{
	{keys: []string{"up", "down", "left", "right"}, label: "↑/↓/←/→", does: "chooses a Task, or scrolls the detail view"},
	{keys: []string{"enter"}, label: "Enter", does: "shows the detail of the chosen Task"},
	{keys: []string{"r"}, label: "r", does: "ends a waiting human Run of the chosen Task: then press its number, if asked"},
	{keys: []string{"o"}, label: "o", does: "opens the chosen Task in its Source"},
	{keys: []string{"1", "2", "3", "4", "5", "6", "7", "8", "9"}, label: "1–9", does: "chooses the Run or the Outcome that the board shows after r, or opens the Run link with that number in the detail view"},
	{keys: []string{"d"}, label: "d d", does: "drains orka: it starts no new Runs"},
	{keys: []string{"s"}, label: "s", does: "shows the User Settings, or closes them"},
	{keys: []string{"esc"}, label: "Esc", does: "cancels the choice of a Run or an Outcome, closes this view or the User Settings, or goes back from the detail view"},
	{keys: []string{"?"}, label: "?", does: "shows this view, or closes it"},
	{keys: []string{"ctrl+c"}, label: "Ctrl-C", does: "stops orka: press it again to kill the Runs"},
}

// Board is the Bubble Tea model of the board.
type Board struct {
	events     <-chan event.Event
	stop       func()
	startDrain func()
	actions    Actions
	tasks      map[string]task.Task
	// runs holds each Run that an Event named, also the ended Runs, so the detail view can show the history of a Task.
	runs map[string]run.Run
	// waits holds the Waiting Label reason of each Task that has one, from the WaitingChanged Events.
	waits    map[string]task.Wait
	recent   []string
	stopping bool
	// draining is true once the loop says that a drain started.
	draining bool
	// confirmingDrain is true after the first d, until the next key.
	confirmingDrain bool
	// selected is the ID of the Task that the arrow keys move and the r key acts on. If it is empty or not on the board, the first Task on the board is selected.
	selected string
	// askingRuns holds the waiting human Runs of the selected Task while the person picks one of them.
	askingRuns []run.Run
	// chosen is the Run that the Outcome choice ends, while choosing is true.
	chosen   run.Run
	choosing bool
	// showingHelp is true while the help view of the keys takes the place of the columns.
	showingHelp bool
	// showingDetail is true while the detail view of the selected Task takes the place of the columns.
	// The selection cannot move while it shows.
	showingDetail bool
	// detailTop is the first line of the detail view that shows.
	detailTop int
	notice    string
	// routing is the Message of the last Routing Event, such as "on".
	routing         string
	showingSettings bool
	width           int
	height          int
}

// New gives a Board that reads events, calls stop when the person presses Ctrl-C, calls startDrain when the person
// confirms a drain, and lets the person end human Runs.
func New(events <-chan event.Event, stop, startDrain func(), actions Actions) Board {
	return Board{events: events, stop: stop, startDrain: startDrain, actions: actions, tasks: map[string]task.Task{}, runs: map[string]run.Run{}, waits: map[string]task.Wait{}, width: 100, height: 30}
}

// Init starts the wait for the first Event.
func (board Board) Init() tea.Cmd {
	return board.nextEvent
}

// nextEvent waits for the next Event, or for the channel to close.
func (board Board) nextEvent() tea.Msg {
	received, open := <-board.events
	if !open {
		return closedMsg{}
	}
	return eventMsg(received)
}

// Update applies one message to the board.
func (board Board) Update(message tea.Msg) (tea.Model, tea.Cmd) {
	switch typed := message.(type) {
	case eventMsg:
		board = board.apply(event.Event(typed))
		return board, board.nextEvent
	case closedMsg:
		return board, tea.Quit
	case tea.WindowSizeMsg:
		board.width, board.height = typed.Width, typed.Height
	case tea.KeyPressMsg:
		return board.press(typed.String())
	case reportedMsg:
		board.notice = reportNotice(typed)
	case openedMsg:
		board.notice = openedNotice(typed)
	}
	return board, nil
}

// press applies one key. While the help view shows, only Ctrl-C, Esc and ? do something.
// While the person picks a Run or an Outcome, only Ctrl-C, Esc and the number keys do something.
func (board Board) press(key string) (Board, tea.Cmd) {
	if key == "ctrl+c" {
		board.stopping = true
		board.stop()
		return board, nil
	}
	if board.showingHelp {
		board.showingHelp = key != "?" && key != "esc"
		return board, nil
	}
	if len(board.askingRuns) > 0 {
		board.chosen, board.choosing = choiceForKey(board.askingRuns, key)
		board.askingRuns = nil
		return board, nil
	}
	if board.choosing {
		board.choosing = false
		outcome, chosen := choiceForKey(board.actions.StepOutcomes(board.chosen.Step), key)
		if !chosen {
			return board, nil
		}
		board.notice = "Ending the Run " + safetext.Escape(board.chosen.ID) + "…"
		return board, board.reportCmd(board.chosen.ID, outcome)
	}
	if board.confirmingDrain {
		board.confirmingDrain = false
		if key == "d" {
			board.startDrain()
		}
		return board, nil
	}
	if board.showingSettings {
		if key == "s" || key == "esc" {
			board.showingSettings = false
		}
		return board, nil
	}
	if board.showingDetail {
		return board.pressInDetail(key)
	}
	switch key {
	case "up", "down":
		board.selected = board.moveInColumn(keyStep(key))
	case "left", "right":
		board.selected = board.moveAcrossColumns(keyStep(key))
	case "r":
		board = board.startEnding()
	case "o":
		return board.openSelected()
	case "enter":
		if current, found := board.selectedTask(); found {
			board.selected, board.showingDetail, board.detailTop = current.ID, true, 0
		}
	case "d":
		board.confirmingDrain = !board.draining
	case "s":
		board.showingSettings = true
	case "?":
		board.showingHelp = true
	}
	return board, nil
}

// pressInDetail applies one key in the detail view. Keys that the view does not name do nothing.
func (board Board) pressInDetail(key string) (Board, tea.Cmd) {
	switch key {
	case "esc":
		board.showingDetail, board.detailTop = false, 0
	case "up", "down":
		last := board.lastDetailTop()
		board.detailTop = min(max(min(board.detailTop, last)+keyStep(key), 0), last)
	case "r":
		board = board.startEnding()
	case "o":
		return board.openSelected()
	case "1", "2", "3", "4", "5", "6", "7", "8", "9":
		return board.openRunLink(key)
	}
	return board, nil
}

// openRunLink gives the Run link with the number key to the system opener.
// A number with no link does nothing. The notice shows the link, so a person can copy it.
func (board Board) openRunLink(key string) (Board, tea.Cmd) {
	current, found := board.selectedTask()
	if !found {
		return board, nil
	}
	link, chosen := choiceForKey(board.detailLinks(current.ID), key)
	if !chosen {
		return board, nil
	}
	board.notice = "Opening " + oneLine(link) + "…"
	return board, board.openCmd(link)
}

// isHTTPSLink says whether an address is an https address with a host, the only kind of link that the board opens.
func isHTTPSLink(address string) bool {
	parsed, err := url.Parse(address)
	return err == nil && parsed.Scheme == "https" && parsed.Host != ""
}

// keyStep gives 1 for a key that moves forward, down or right, and -1 for one that moves back.
func keyStep(key string) int {
	if key == "down" || key == "right" {
		return 1
	}
	return -1
}

// startEnding starts the r key for the selected Task. With one waiting human Run it asks for the Outcome, and with
// more it asks which Run first. With none it does nothing.
func (board Board) startEnding() Board {
	current, found := board.selectedTask()
	if !found {
		return board
	}
	waits := board.humanWaitsOf(current.ID)
	switch len(waits) {
	case 0:
	case 1:
		board.chosen, board.choosing = waits[0], true
	default:
		board.askingRuns = waits
	}
	return board
}

// openSelected gives the address of the selected Task to the system opener, if the address is safe to give.
// The notice shows the address, so a person on a machine with no desktop can copy it.
func (board Board) openSelected() (Board, tea.Cmd) {
	current, found := board.selectedTask()
	if !found {
		return board, nil
	}
	if reason := refusalOf(current.URL); reason != "" {
		board.notice = "Cannot open the Task " + safetext.Escape(current.ID) + ": " + reason + ": " + oneLine(current.URL)
		return board, nil
	}
	board.notice = "Opening " + oneLine(current.URL) + "…"
	return board, board.openCmd(current.URL)
}

// refusalOf says why the board does not give an address to the opener, or gives an empty text for an address that is safe.
// An address that starts with a hyphen could pass for an option of the opener, and a URL that is not https could reach a program other than a browser.
func refusalOf(address string) string {
	if address == "" {
		return "the Task has no address"
	}
	if strings.HasPrefix(address, "-") {
		return "the address starts with a hyphen"
	}
	if filepath.IsAbs(address) {
		return ""
	}
	if !isHTTPSLink(address) {
		return "the address is not an https address or an absolute path"
	}
	return ""
}

// openCmd calls the opener away from Update, because it can take a while to start a program.
func (board Board) openCmd(address string) tea.Cmd {
	open := board.actions.Open
	return func() tea.Msg {
		return openedMsg{address: address, err: open(address)}
	}
}

// openedNotice gives the line that tells the person how the opener ended, with the address in both cases.
func openedNotice(opened openedMsg) string {
	if opened.err != nil {
		return "Cannot open " + oneLine(opened.address) + ": " + oneLine(opened.err.Error())
	}
	return "Opened " + oneLine(opened.address)
}

// reportCmd ends the Run away from Update, because a Source such as GitHub can take a while to answer.
func (board Board) reportCmd(runID string, outcome run.Outcome) tea.Cmd {
	report := board.actions.Report
	return func() tea.Msg {
		return reportedMsg{runID: runID, outcome: outcome, err: report(runID, outcome)}
	}
}

// reportNotice gives the line that tells the person how their report ended.
func reportNotice(reported reportedMsg) string {
	if reported.err != nil {
		return "Cannot end the Run " + safetext.Escape(reported.runID) + ": " + oneLine(reported.err.Error())
	}
	return "Run " + safetext.Escape(reported.runID) + " ended with the outcome " + string(reported.outcome)
}

// choiceForKey gives the item that a number key chooses: 1 for the first of items, and so on.
func choiceForKey[Item any](items []Item, key string) (Item, bool) {
	for index, item := range items {
		if key == strconv.Itoa(index+1) {
			return item, true
		}
	}
	var none Item
	return none, false
}

// humanWaitsOf gives the open human Runs of a Task that wait for a person, in order of their IDs.
func (board Board) humanWaitsOf(taskID string) []run.Run {
	var waits []run.Run
	for _, open := range board.openRunsOf(taskID) {
		if open.State == run.Waiting && board.actions.HumanStep(open.Step) {
			waits = append(waits, open)
		}
	}
	return waits
}

// selectedTask gives the Task that the arrow keys move from. With no selection on the board, it is the first Task on the board.
func (board Board) selectedTask() (task.Task, bool) {
	if current, listed := board.tasks[board.selected]; listed {
		return current, true
	}
	for _, state := range columns {
		if ids := board.taskIDsIn(state); len(ids) > 0 {
			return board.tasks[ids[0]], true
		}
	}
	return task.Task{}, false
}

// selectedID gives the ID of the selected Task, or an empty text when no Task is on the board.
func (board Board) selectedID() string {
	current, found := board.selectedTask()
	if !found {
		return ""
	}
	return current.ID
}

// moveInColumn gives the ID of the Task that is step places away in the column of the selected Task, and stops at the ends.
func (board Board) moveInColumn(step int) string {
	current, found := board.selectedTask()
	if !found {
		return ""
	}
	ids := board.taskIDsIn(current.State)
	index := slices.Index(ids, current.ID)
	return ids[min(max(index+step, 0), len(ids)-1)]
}

// moveAcrossColumns gives the ID of the Task in the next column with Tasks, in the direction of step.
// It keeps the row of the selected Task, and stays on the selected Task when no column lies that way.
func (board Board) moveAcrossColumns(step int) string {
	current, found := board.selectedTask()
	if !found {
		return ""
	}
	row := slices.Index(board.taskIDsIn(current.State), current.ID)
	for next := slices.Index(columns, current.State) + step; next >= 0 && next < len(columns); next += step {
		if ids := board.taskIDsIn(columns[next]); len(ids) > 0 {
			return ids[min(row, len(ids)-1)]
		}
	}
	return current.ID
}

// nearestInColumn gives the Task that takes the place of the Task with the ID id in the column ids: the one after it, or else the one before it.
func nearestInColumn(ids []string, id string) string {
	index := slices.Index(ids, id)
	switch {
	case index+1 < len(ids):
		return ids[index+1]
	case index > 0:
		return ids[index-1]
	}
	return ""
}

// apply changes the Tasks and Runs that an Event names, and adds its line to the recent lines.
// A RunKnown Event adds no line, so the history of the project does not fill the recent lines at start.
// A WaitingChanged Event adds no line either, because the problem that caused it already has one.
func (board Board) apply(received event.Event) Board {
	board.tasks = maps.Clone(board.tasks)
	board.runs = maps.Clone(board.runs)
	board.waits = maps.Clone(board.waits)
	switch received.Kind {
	case event.TaskFound, event.TaskChanged:
		board.tasks[received.Task.ID] = received.Task
	case event.WaitingChanged:
		if received.Message == "" {
			delete(board.waits, received.Task.ID)
		} else {
			board.waits[received.Task.ID] = task.Wait(received.Message)
		}
	case event.TaskGone:
		if gone, listed := board.tasks[received.Task.ID]; listed && board.selected == gone.ID {
			board.selected = nearestInColumn(board.taskIDsIn(gone.State), gone.ID)
			if board.showingDetail {
				board.showingDetail, board.detailTop = false, 0
				board.notice = "The Task " + safetext.Escape(gone.ID) + " left the board"
			}
		}
		delete(board.tasks, received.Task.ID)
		delete(board.waits, received.Task.ID)
		maps.DeleteFunc(board.runs, func(_ string, known run.Run) bool { return known.TaskID == received.Task.ID })
	case event.DrainStarted:
		board.draining = true
	case event.Routing:
		board.routing = received.Message
	case event.RunFound, event.RunKnown, event.RunStarted, event.RunContinued, event.RunEnded, event.StepSkipped,
		event.QuestionAsked, event.QuestionAnswered:
		board.runs[received.Run.ID] = received.Run
	}
	if received.Kind == event.RunKnown || received.Kind == event.WaitingChanged {
		return board
	}
	board.recent = append(board.recent, printer.Line(received))
	if len(board.recent) > recentLines {
		board.recent = board.recent[len(board.recent)-recentLines:]
	}
	return board
}

var (
	titleStyle   = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("5"))
	headingStyle = lipgloss.NewStyle().Bold(true).Underline(true)
	faintStyle   = lipgloss.NewStyle().Faint(true)
	warnStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("3"))
	stateColours = map[task.State]string{task.Ready: "4", task.InProgress: "3", task.Done: "2", task.NotDone: "1"}
	runColours   = map[run.State]string{run.Queued: "8", run.Running: "4", run.Waiting: "3"}
)

// View draws the heading, a column for each Task State, the recent Events and the key help.
func (board Board) View() tea.View {
	columnWidth := max(board.width/len(columns)-1, 12)
	footer := board.footer()
	columnHeight := board.bodyHeight()

	drawn := make([]string, 0, len(columns))
	for _, state := range columns {
		drawn = append(drawn, board.column(state, columnWidth, columnHeight))
	}
	heading := titleStyle.Render("orka") + faintStyle.Render(fmt.Sprintf("  %d Tasks, %d open Runs", len(board.tasks), board.openRunCount()))
	if board.draining {
		heading += warnStyle.Render(fmt.Sprintf("  draining: %d agent and program Runs still open", board.openWorkRuns()))
	}
	body := lipgloss.JoinHorizontal(lipgloss.Top, drawn...)
	if board.showingSettings {
		body = board.settingsMenu()
	}
	if board.showingHelp {
		body = helpView()
	}
	if board.showingDetail {
		body = board.detailView()
	}
	view := tea.NewView(heading + "\n\n" + body + "\n" + footer)
	view.AltScreen = true
	view.WindowTitle = "orka"
	return view
}

// settingsMenu draws the User Settings, which for now is only Routing.
func (board Board) settingsMenu() string {
	return headingStyle.Render("User Settings") + "\n\n" + "Routing: " + board.routingState()
}

// routingState gives the Routing state from the start-up Event, or says that orka does not know it yet.
func (board Board) routingState() string {
	if board.routing == "" {
		return "not known yet"
	}
	return board.routing
}

// bodyHeight gives the lines between the heading and the footer.
func (board Board) bodyHeight() int {
	return max(board.height-2-lipgloss.Height(board.footer()), 3)
}

// lastDetailTop gives the largest detailTop: the one that shows the last line of the detail view, under a "+N above" line.
func (board Board) lastDetailTop() int {
	current, found := board.selectedTask()
	if !found {
		return 0
	}
	lineCount, height := len(board.detailLines(current)), board.bodyHeight()
	if lineCount <= height {
		return 0
	}
	return lineCount - height + 1
}

// detailView draws the lines of the detail view from detailTop, with "+N above" and "+N more" lines as the columns have.
// It clamps detailTop again, because a resize can make the view shorter.
func (board Board) detailView() string {
	current, found := board.selectedTask()
	if !found {
		return ""
	}
	lines, height := board.detailLines(current), board.bodyHeight()
	if len(lines) <= height {
		return strings.Join(lines, "\n")
	}
	top := min(board.detailTop, board.lastDetailTop())
	var shownLines []string
	if top > 0 {
		shownLines = append(shownLines, faintStyle.Render(fmt.Sprintf("+%d above", top)))
	}
	end := min(top+height-len(shownLines), len(lines))
	if end < len(lines) {
		end--
	}
	shownLines = append(shownLines, lines[top:end]...)
	if end < len(lines) {
		shownLines = append(shownLines, faintStyle.Render(fmt.Sprintf("+%d more", len(lines)-end)))
	}
	return strings.Join(shownLines, "\n")
}

// detailLines gives the lines of the detail view of a Task: the Task, then each of its Runs, newest first.
func (board Board) detailLines(shown task.Task) []string {
	width := max(board.width, 12)
	wrapped := func(indent, text string) []string {
		var lines []string
		for _, part := range strings.Split(text, "\n") {
			lines = append(lines, strings.Split(ansi.Wrap(indent+safetext.Escape(part), width, ""), "\n")...)
		}
		return lines
	}

	lines := []string{ansi.Truncate(lipgloss.NewStyle().Bold(true).Render(safetext.Escape(shown.ID))+" "+safetext.Escape(shown.Title), width, "…")}
	priority := string(shown.Priority)
	if priority == "" {
		priority = "none"
	}
	lines = append(lines, wrapped("", "State: "+shown.State.String()+" · Priority: "+priority)...)
	if shown.NotDoneReason != "" {
		lines = append(lines, wrapped("", "Not done: "+shown.NotDoneReason)...)
	}
	address := shown.URL
	if address == "" {
		address = "none"
	}
	lines = append(lines, wrapped("", "Address: "+address)...)
	lines = append(lines, "")

	history := board.runHistory(shown.ID)
	if len(history) == 0 {
		return append(lines, faintStyle.Render("No Runs yet"))
	}
	lines = append(lines, headingStyle.Render(fmt.Sprintf("Runs (%d)", len(history))))
	linkNumber := 0
	for _, known := range history {
		result := known.State.String()
		if known.Outcome != "" {
			result += ": " + string(known.Outcome)
		}
		lines = append(lines, wrapped("", known.ID+"  "+known.Step+" by "+known.Worker+" · "+result)...)
		if known.Failure != "" {
			lines = append(lines, wrapped("  ", "Failure: "+known.Failure)...)
		}
		if known.Summary != "" {
			lines = append(lines, "  Summary:")
			lines = append(lines, wrapped("    ", known.Summary)...)
		}
		for _, link := range known.Links {
			if isHTTPSLink(link) {
				linkNumber++
			}
			lines = append(lines, wrapped("  ", linkLine(linkNumber, link))...)
		}
		for _, asked := range known.Questions {
			lines = append(lines, wrapped("  ", "? "+asked.Text)...)
			if len(asked.Options) > 0 {
				lines = append(lines, wrapped("    ", "Options: "+strings.Join(asked.Options, " | "))...)
			}
			if asked.Answered.IsZero() {
				lines = append(lines, faintStyle.Render("    no answer yet"))
			} else {
				lines = append(lines, wrapped("    ", "Answer: "+asked.Answer)...)
			}
		}
	}
	return lines
}

// linkLine gives the line of a Run link with its number key. Only https links have a number, and links past the ninth have none, because no key reaches them.
func linkLine(number int, link string) string {
	switch {
	case !isHTTPSLink(link):
		return "Link: " + link + " (not https: the board does not open it)"
	case number > maxLinkNumber:
		return "Link: " + link
	}
	return "Link " + strconv.Itoa(number) + ": " + link
}

// helpView lists each key of the board with what it does.
func helpView() string {
	labelWidth := 0
	for _, entry := range boardKeys {
		labelWidth = max(labelWidth, lipgloss.Width(entry.label))
	}
	lines := []string{headingStyle.Render("Keys")}
	for _, entry := range boardKeys {
		lines = append(lines, "  "+entry.label+strings.Repeat(" ", labelWidth-lipgloss.Width(entry.label))+"  "+entry.does)
	}
	return strings.Join(lines, "\n")
}

// column draws the Tasks in one Task State. It scrolls so that the selected Task is shown, and says how many Tasks are above or below.
func (board Board) column(state task.State, width, height int) string {
	ids := board.taskIDsIn(state)
	heading := headingStyle.Foreground(lipgloss.Color(stateColours[state])).Render(fmt.Sprintf("%s (%d)", state, len(ids)))
	lines := []string{heading}
	selectedID := board.selectedID()
	cards := make([][]string, len(ids))
	for index, id := range ids {
		cards[index] = board.card(board.tasks[id], width-2, id == selectedID)
	}
	if len(ids) > 0 {
		start, end := visibleCards(cards, max(slices.Index(ids, selectedID), 0), height-1)
		if start > 0 {
			lines = append(lines, faintStyle.Render(fmt.Sprintf("+%d above", start)))
		}
		for _, card := range cards[start:end] {
			lines = append(lines, card...)
		}
		if end < len(ids) {
			lines = append(lines, faintStyle.Render(fmt.Sprintf("+%d more", len(ids)-end)))
		}
	}
	return lipgloss.NewStyle().Width(width).PaddingRight(1).Render(strings.Join(lines, "\n"))
}

// visibleCards gives the range of cards that fits in the budget of lines, with the selected card always in it.
// It keeps room for the "+N above" and "+N more" lines when the cards do not all fit.
func visibleCards(cards [][]string, selected, budget int) (start, end int) {
	markers := 0
	for {
		start, end = fitAround(cards, selected, budget-markers)
		needed := 0
		if start > 0 {
			needed++
		}
		if end < len(cards) {
			needed++
		}
		if needed <= markers {
			return start, end
		}
		markers = needed
	}
}

// fitAround gives the range of cards around the selected one that fits in the budget of lines, widening one card at a time.
func fitAround(cards [][]string, selected, budget int) (start, end int) {
	start, end = selected, selected+1
	used := len(cards[selected])
	for {
		widened := false
		if start > 0 && used+len(cards[start-1]) <= budget {
			start--
			used += len(cards[start])
			widened = true
		}
		if end < len(cards) && used+len(cards[end]) <= budget {
			used += len(cards[end])
			end++
			widened = true
		}
		if !widened {
			return start, end
		}
	}
}

// card gives the lines for one Task: its ID and title, its Not Done Reason, and each open Run with any open Question.
// A selected Task has a pointer in place of its bar.
func (board Board) card(shown task.Task, width int, selected bool) []string {
	marker := lipgloss.NewStyle().Foreground(lipgloss.Color(stateColours[shown.State])).Render("▌")
	if selected {
		marker = warnStyle.Render("▶")
	}
	line := func(text string) string { return marker + ansi.Truncate(text, width, "…") }

	lines := []string{line(lipgloss.NewStyle().Bold(true).Render(safetext.Escape(shown.ID)) + " " + safetext.Escape(shown.Title))}
	if shown.NotDoneReason != "" {
		lines = append(lines, line(faintStyle.Render(safetext.Escape(shown.NotDoneReason))))
	}
	if waits := board.waits[shown.ID]; waits != task.NoWait {
		lines = append(lines, line(warnStyle.Render("waits: "+safetext.Escape(string(waits)))))
	}
	for _, open := range board.openRunsOf(shown.ID) {
		dot := lipgloss.NewStyle().Foreground(lipgloss.Color(runColours[open.State])).Render("●")
		name := strings.TrimPrefix(open.ID, open.TaskID+"/")
		lines = append(lines, line(fmt.Sprintf(" %s %s %s", dot, safetext.Escape(name), faintStyle.Render(safetext.Escape(open.Worker)+" · "+open.State.String()))))
		if open.HasOpenQuestion() {
			asked := open.Questions[len(open.Questions)-1].Text
			lines = append(lines, line(warnStyle.Render("   ? "+oneLine(asked))))
		}
	}
	return append(lines, "")
}

// footer gives the recent Events and the key help.
func (board Board) footer() string {
	lines := []string{faintStyle.Render(strings.Repeat("─", board.width))}
	for _, recent := range board.recent {
		lines = append(lines, faintStyle.Render(ansi.Truncate(recent, board.width, "…")))
	}
	if board.notice != "" {
		lines = append(lines, ansi.Truncate(board.notice, board.width, "…"))
	}
	return strings.Join(append(lines, warnStyle.Render(board.help())), "\n")
}

// openWorkRuns counts the open Runs of agents and programs. A human Run goes on without orka, so it does not count.
func (board Board) openWorkRuns() int {
	count := 0
	for _, open := range board.runs {
		if !open.State.Ended() && !board.actions.HumanStep(open.Step) {
			count++
		}
	}
	return count
}

// openRunCount counts the Runs that have not ended.
func (board Board) openRunCount() int {
	count := 0
	for _, known := range board.runs {
		if !known.State.Ended() {
			count++
		}
	}
	return count
}

// help gives the keys that the person can use now.
func (board Board) help() string {
	switch {
	case len(board.askingRuns) > 0:
		return "End which Run: " + numberedChoices(runIDs(board.askingRuns)) + " · Esc cancels"
	case board.choosing:
		outcomes := board.actions.StepOutcomes(board.chosen.Step)
		outcomeNames := make([]string, 0, len(outcomes))
		for _, outcome := range outcomes {
			outcomeNames = append(outcomeNames, string(outcome))
		}
		return "End the Run " + safetext.Escape(board.chosen.ID) + " with the outcome: " + numberedChoices(outcomeNames) + " · Esc cancels"
	case board.stopping:
		return "Stopping: orka waits for its Runs to stop. Press Ctrl-C again to kill them."
	case board.showingHelp:
		return "Esc or ? closes the keys · Ctrl-C stops orka"
	case board.showingSettings:
		return "Esc closes the settings · Ctrl-C stops orka"
	case board.showingDetail:
		return "↑/↓ scrolls · r ends its waiting human Run · o opens it in its Source · 1–9 opens a Run link · Esc goes back · Ctrl-C stops orka"
	case board.confirmingDrain:
		return "Press d again to drain orka · any other key cancels"
	case board.draining:
		return "Draining: orka starts no new Runs · s settings · Ctrl-C stops orka · ? keys"
	}
	return "↑/↓/←/→ chooses a Task · r ends its waiting human Run · o opens it in its Source · s settings · d drains · Ctrl-C stops orka · ? keys"
}

// numberedChoices gives the choices with their number keys, such as "1 done · 2 failed".
func numberedChoices(choices []string) string {
	numbered := make([]string, 0, len(choices))
	for index, choice := range choices {
		numbered = append(numbered, fmt.Sprintf("%d %s", index+1, safetext.Escape(choice)))
	}
	return strings.Join(numbered, " · ")
}

// runIDs gives the IDs of Runs, to show them as choices.
func runIDs(runs []run.Run) []string {
	ids := make([]string, 0, len(runs))
	for _, each := range runs {
		ids = append(ids, each.ID)
	}
	return ids
}

// taskIDsIn gives the IDs of the Tasks in a Task State, in the loop's order.
func (board Board) taskIDsIn(state task.State) []string {
	var ids []string
	for id, listed := range board.tasks {
		if listed.State == state {
			ids = append(ids, id)
		}
	}
	slices.SortFunc(ids, task.CompareIDs)
	return ids
}

// openRunsOf gives the open Runs of a Task, in order of their IDs.
func (board Board) openRunsOf(taskID string) []run.Run {
	var runs []run.Run
	for _, open := range board.runs {
		if open.TaskID == taskID && !open.State.Ended() {
			runs = append(runs, open)
		}
	}
	slices.SortFunc(runs, func(first, second run.Run) int { return strings.Compare(first.ID, second.ID) })
	return runs
}

// detailLinks gives the https links of the Runs of a Task, in the order that the detail view numbers them.
// A Worker writes the links, so the board opens no other kind: a path or another scheme could start a program.
func (board Board) detailLinks(taskID string) []string {
	var links []string
	for _, known := range board.runHistory(taskID) {
		for _, link := range known.Links {
			if isHTTPSLink(link) {
				links = append(links, link)
			}
		}
	}
	return links
}

// runHistory gives every Run of a Task that the board knows, newest first: by Started, and then by ID.
func (board Board) runHistory(taskID string) []run.Run {
	var runs []run.Run
	for _, known := range board.runs {
		if known.TaskID == taskID {
			runs = append(runs, known)
		}
	}
	slices.SortFunc(runs, func(first, second run.Run) int {
		if order := second.Started.Compare(first.Started); order != 0 {
			return order
		}
		return strings.Compare(second.ID, first.ID)
	})
	return runs
}

// oneLine escapes each line of a text and joins them, so a Question with many lines stays on one line.
func oneLine(text string) string {
	parts := strings.Split(text, "\n")
	for index, part := range parts {
		parts[index] = safetext.Escape(part)
	}
	return strings.Join(parts, " ")
}
