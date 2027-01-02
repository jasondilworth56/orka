package loop_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jasondilworth56/orka/internal/event"
	"github.com/jasondilworth56/orka/internal/harness"
	"github.com/jasondilworth56/orka/internal/loop"
	"github.com/jasondilworth56/orka/internal/markdown"
	"github.com/jasondilworth56/orka/internal/prompt"
	"github.com/jasondilworth56/orka/internal/run"
	"github.com/jasondilworth56/orka/internal/settings"
	"github.com/jasondilworth56/orka/internal/task"
	"github.com/jasondilworth56/orka/internal/testproject"
	"github.com/jasondilworth56/orka/internal/worker"
)

// withAgent gives settings with one build Step that a Claude Code agent does, with or without a person.
func withAgent(person bool) settings.Settings {
	return settings.Settings{
		Interval: testInterval,
		Workers:  map[string]settings.Worker{"claude": {Kind: "agent", Harness: "claude-code", Person: &person}},
		Steps:    []settings.Step{{Name: "build", Kind: "build", Worker: "claude"}},
	}
}

// runningAgents makes the project a git repo and starts the loop with an agent Step whose fake claude runs script.
// It returns the Source and the Events.
func runningAgents(t *testing.T, project string, loaded settings.Settings, script string) (*markdown.Source, <-chan event.Event) {
	t.Helper()
	testproject.GitRepo(t, project)
	return runningAgentsInRepo(t, project, loaded, script)
}

// runningAgentsInRepo starts the loop as runningAgents does, in a project that is a git repo already.
func runningAgentsInRepo(t *testing.T, project string, loaded settings.Settings, script string) (*markdown.Source, <-chan event.Event) {
	t.Helper()
	return runningLoop(t, agentConfig(t, project, loaded, script))
}

// agentConfig gives the loop Config for a project with an agent Step whose fake claude runs script. Routing is off.
func agentConfig(t *testing.T, project string, loaded settings.Settings, script string) loop.Config {
	t.Helper()
	prompts, problems := prompt.Load(project, loaded.AgentKinds())
	if len(problems) != 0 {
		t.Fatal(problems)
	}
	return loop.Config{Settings: loaded, ProjectFolder: project, Prompts: prompts, Programs: map[string]string{harness.ClaudeCode: testproject.FakeClaude(t, script)}, Orka: "orka", BaseBranch: "main"}
}

// runningLoop starts the loop with config on the Markdown Source of its project, and gives the Source and the Events.
func runningLoop(t *testing.T, config loop.Config) (*markdown.Source, <-chan event.Event) {
	t.Helper()
	markdownSource, err := markdown.Open(config.ProjectFolder)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	events := make(chan event.Event)
	go loop.Run(ctx, markdownSource, config, events)
	t.Cleanup(func() {
		cancel()
		for range events {
		}
	})
	return markdownSource, events
}

// reportDone does what orka report does for a Run.
func reportDone(t *testing.T, markdownSource *markdown.Source, id string) {
	t.Helper()
	if err := markdownSource.UpdateRun(id, func(changed *run.Run) error {
		changed.State, changed.Outcome, changed.Ended = run.Done, run.OutcomeDone, time.Now()
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// TestAnAgentRunEndsInDoneAndItsTabCloses proves the path of a Task through a real agent Step.
func TestAnAgentRunEndsInDoneAndItsTabCloses(t *testing.T) {
	testproject.FakeRex(t)
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\n---\nThe body.\n"})
	markdownSource, events := runningAgents(t, project, withAgent(true), "sleep 30")

	started := waitFor(t, events, event.RunStarted, anyEvent)
	if tabs, err := worker.FindTabs(project); err != nil || tabs[started.Run.ID] == "" {
		t.Fatalf("tabs = %v, %v", tabs, err)
	}
	reportDone(t, markdownSource, started.Run.ID)
	waitFor(t, events, event.TaskChanged, taskIs("fix", task.Done))

	if tabs, err := worker.FindTabs(project); err != nil || len(tabs) != 0 {
		t.Fatalf("the tab is still open: %v, %v", tabs, err)
	}
}

// TestARunStartsWhenRexCannotNameItsTab proves that a failed rename sends an Event and does not stop the Run.
func TestARunStartsWhenRexCannotNameItsTab(t *testing.T) {
	state := testproject.FakeRex(t)
	if err := os.WriteFile(filepath.Join(state, "rename-fails"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\n---\n"})
	_, events := runningAgents(t, project, withAgent(true), "sleep 30")

	notNamed := waitFor(t, events, event.TabNotNamed, anyEvent)
	started := waitFor(t, events, event.RunStarted, anyEvent)

	if notNamed.Ref != started.Run.ID || started.Run.State != run.Running {
		t.Fatalf("notNamed = %+v, started = %+v", notNamed, started.Run)
	}
	if tabs, err := worker.FindTabs(project); err != nil || tabs[started.Run.ID] == "" {
		t.Fatalf("tabs = %v, %v", tabs, err)
	}
}

// TestTheMaximumOfOneAgentRunKeepsASecondRunQueued proves that the loop waits for a free place before it starts an agent Run.
func TestTheMaximumOfOneAgentRunKeepsASecondRunQueued(t *testing.T) {
	testproject.FakeRex(t)
	project := testproject.WithTasks(t, map[string]string{"a.md": "---\n---\n", "b.md": "---\n---\n"})
	loaded, maximum := withAgent(true), 1
	loaded.MaxAgentRuns = &maximum
	markdownSource, events := runningAgents(t, project, loaded, "sleep 30")

	first := waitFor(t, events, event.RunStarted, anyEvent)
	for _, received := range collectFor(events, 20*testInterval) {
		if received.Kind == event.RunStarted {
			t.Fatalf("a second agent Run started: %+v", received.Run)
		}
	}
	reportDone(t, markdownSource, first.Run.ID)

	if second := waitFor(t, events, event.RunStarted, anyEvent); second.Run.TaskID != "b" {
		t.Fatalf("second = %+v", second.Run)
	}
}

// TestTheSettingsCanLetTwoAgentRunsBeOpenAtATime proves that the loop reads the maximum of agent Runs from the settings.
func TestTheSettingsCanLetTwoAgentRunsBeOpenAtATime(t *testing.T) {
	testproject.FakeRex(t)
	project := testproject.WithTasks(t, map[string]string{"a.md": "---\n---\n", "b.md": "---\n---\n", "c.md": "---\n---\n"})
	loaded, maximum := withAgent(true), 2
	loaded.MaxAgentRuns = &maximum
	_, events := runningAgents(t, project, loaded, "sleep 30")

	first := waitFor(t, events, event.RunStarted, anyEvent)
	second := waitFor(t, events, event.RunStarted, anyEvent)
	for _, received := range collectFor(events, 20*testInterval) {
		if received.Kind == event.RunStarted {
			t.Fatalf("a third agent Run started: %+v", received.Run)
		}
	}
	if first.Run.TaskID != "a" || second.Run.TaskID != "b" {
		t.Fatalf("first = %+v, second = %+v", first.Run, second.Run)
	}
}

// TestWithNoMaximumInTheSettingsTwoAgentRunsAreOpenAndAThirdStaysQueued proves the default maximum of agent Runs in the loop.
func TestWithNoMaximumInTheSettingsTwoAgentRunsAreOpenAndAThirdStaysQueued(t *testing.T) {
	testproject.FakeRex(t)
	project := testproject.WithTasks(t, map[string]string{"a.md": "---\n---\n", "b.md": "---\n---\n", "c.md": "---\n---\n"})
	_, events := runningAgents(t, project, withAgent(true), "sleep 30")

	waitFor(t, events, event.RunStarted, anyEvent)
	waitFor(t, events, event.RunStarted, anyEvent)

	for _, received := range collectFor(events, 20*testInterval) {
		if received.Kind == event.RunStarted {
			t.Fatalf("a third agent Run started: %+v", received.Run)
		}
	}
}

// TestAStartedTaskGetsAFreePlaceBeforeAReadyTask proves that started work comes before new work, whatever the Task IDs.
func TestAStartedTaskGetsAFreePlaceBeforeAReadyTask(t *testing.T) {
	testproject.FakeRex(t)
	project := testproject.WithTasks(t, map[string]string{"a.md": "---\n---\n", "b.md": "---\nstate: in progress\n---\n"})
	testproject.WriteRunRecord(t, project, "b", "design-1.md", "---\nversion: 1\nworker: claude\nstate: done\noutcome: done\nstarted: 2026-12-28T10:00:00Z\n---\n")
	loaded := withAgent(true)
	loaded.Steps = []settings.Step{
		{Name: "design", Kind: "build", Worker: "claude"},
		{Name: "build", Kind: "build", Worker: "claude", Needs: []string{"design"}},
	}
	_, events := runningAgents(t, project, loaded, "sleep 30")

	if started := waitFor(t, events, event.RunStarted, anyEvent); started.Run.ID != "b/build-1" {
		t.Fatalf("started = %+v", started.Run)
	}
}

// TestAStartedTaskStillComesBeforeAReadyTaskWithHighPriority proves that Priority does not pass started work.
func TestAStartedTaskStillComesBeforeAReadyTaskWithHighPriority(t *testing.T) {
	testproject.FakeRex(t)
	project := testproject.WithTasks(t, map[string]string{"a.md": "---\npriority: high\n---\n", "b.md": "---\nstate: in progress\n---\n"})
	testproject.WriteRunRecord(t, project, "b", "design-1.md", "---\nversion: 1\nworker: claude\nstate: done\noutcome: done\nstarted: 2026-12-28T10:00:00Z\n---\n")
	loaded := withAgent(true)
	loaded.Steps = []settings.Step{
		{Name: "design", Kind: "build", Worker: "claude"},
		{Name: "build", Kind: "build", Worker: "claude", Needs: []string{"design"}},
	}
	_, events := runningAgents(t, project, loaded, "sleep 30")

	if started := waitFor(t, events, event.RunStarted, anyEvent); started.Run.ID != "b/build-1" {
		t.Fatalf("started = %+v", started.Run)
	}
}

// TestAQuestionAskedAndAnsweredBetweenTwoPassesStillShows proves finding 16.
func TestAQuestionAskedAndAnsweredBetweenTwoPassesStillShows(t *testing.T) {
	testproject.FakeRex(t)
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\n---\n"})
	markdownSource, events := runningAgents(t, project, withAgent(true), "sleep 30")
	started := waitFor(t, events, event.RunStarted, anyEvent)

	if err := markdownSource.UpdateRun(started.Run.ID, func(changed *run.Run) error {
		changed.Questions = []run.Question{{Text: "Which?", Options: []string{"a", "b"}, Asked: time.Now(), Answer: "a", Answered: time.Now()}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	asked := waitFor(t, events, event.QuestionAsked, anyEvent)
	answered := waitFor(t, events, event.QuestionAnswered, anyEvent)
	if asked.Question.Text != "Which?" || answered.Question.Answer != "a" {
		t.Fatalf("asked = %+v, answered = %+v", asked.Question, answered.Question)
	}
}

// TestAnAgentThatExitsWithNoReportFailsWithWhatItsTabShowed proves that the agent's last words stay in a private local file, not in the Run Record.
func TestAnAgentThatExitsWithNoReportFailsWithWhatItsTabShowed(t *testing.T) {
	testproject.FakeRex(t)
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\n---\n"})
	_, events := runningAgents(t, project, withAgent(false), "echo Do you trust the files in this folder?; exit 1")

	ended := waitFor(t, events, event.RunEnded, anyEvent)

	if ended.Run.State != run.Failed || ended.Run.Failure != "the agent exited with code 1 and gave no report. The last lines of the tab are in .orka/logs/fix/build-1.tab.log" {
		t.Fatalf("ended = %+v", ended.Run)
	}
	capturePath := filepath.Join(project, ".orka", "logs", "fix", "build-1.tab.log")
	captured, err := os.ReadFile(capturePath)
	info, statErr := os.Stat(capturePath)
	if err != nil || !strings.Contains(string(captured), "Do you trust the files in this folder?") || statErr != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("captured = %q, %v, %v", captured, err, info)
	}
	if tabs, _ := worker.FindTabs(project); len(tabs) != 0 {
		t.Fatalf("the tab is still open: %v", tabs)
	}
}

// TestAnAgentWithNoPersonIsStoppedAfterTheMaximumTime proves that an agent that waits on a prompt nobody sees cannot hold the place for ever.
func TestAnAgentWithNoPersonIsStoppedAfterTheMaximumTime(t *testing.T) {
	testproject.FakeRex(t)
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\n---\n"})
	markdownSource, events := runningAgents(t, project, withAgent(false), "sleep 30")
	started := waitFor(t, events, event.RunStarted, anyEvent)

	if err := markdownSource.UpdateRun(started.Run.ID, func(changed *run.Run) error {
		changed.Started = time.Now().Add(-loop.MaxAloneTime - time.Minute)
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	ended := waitFor(t, events, event.RunEnded, anyEvent)
	if !strings.HasPrefix(ended.Run.Failure, "the agent worked alone for 2h0m0s and gave no report") {
		t.Fatalf("ended = %+v", ended.Run)
	}
}

// TestAnAFKTaskOnAWorkerWithAPersonIsStoppedAfterTheMaximumTime proves that the alone-time limit follows the Task Mode.
func TestAnAFKTaskOnAWorkerWithAPersonIsStoppedAfterTheMaximumTime(t *testing.T) {
	testproject.FakeRex(t)
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\nmode: afk\n---\n"})
	markdownSource, events := runningAgents(t, project, withAgent(true), "sleep 30")
	started := waitFor(t, events, event.RunStarted, anyEvent)

	if err := markdownSource.UpdateRun(started.Run.ID, func(changed *run.Run) error {
		changed.Started = time.Now().Add(-loop.MaxAloneTime - time.Minute)
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	ended := waitFor(t, events, event.RunEnded, anyEvent)
	if !strings.HasPrefix(ended.Run.Failure, "the agent worked alone for 2h0m0s and gave no report") {
		t.Fatalf("ended = %+v", ended.Run)
	}
}

// TestAnAgentThatWritesAPersonInItsRunRecordIsStillStoppedAfterTheMaximumTime proves that the alone-time limit does not trust the Run Record.
func TestAnAgentThatWritesAPersonInItsRunRecordIsStillStoppedAfterTheMaximumTime(t *testing.T) {
	testproject.FakeRex(t)
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\n---\n"})
	markdownSource, events := runningAgents(t, project, withAgent(false), "sleep 30")
	started := waitFor(t, events, event.RunStarted, anyEvent)

	if err := markdownSource.UpdateRun(started.Run.ID, func(changed *run.Run) error {
		changed.Person = true
		changed.Started = time.Now().Add(-loop.MaxAloneTime - time.Minute)
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	ended := waitFor(t, events, event.RunEnded, anyEvent)
	if !strings.HasPrefix(ended.Run.Failure, "the agent worked alone for 2h0m0s and gave no report") {
		t.Fatalf("ended = %+v", ended.Run)
	}
}

// TestTheTabOfAnEarlierCopyIsClosedAndAWaitingRunWithNoWorktreeFails proves that a restart cannot continue an agent Run whose Worktree is gone.
func TestTheTabOfAnEarlierCopyIsClosedAndAWaitingRunWithNoWorktreeFails(t *testing.T) {
	testproject.FakeRex(t)
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\nstate: in progress\n---\n"})
	testproject.WriteRunRecord(t, project, "fix", "build-1.md", "---\nversion: 1\nworker: claude\nstate: waiting\nstarted: 2026-12-28T10:00:00Z\n"+
		"questions:\n  - text: Which?\n    asked: 2026-12-28T10:01:00Z\n---\n")
	earlier := worker.Agent{ProjectFolder: project, Folder: project, Harness: harness.ClaudeCode, Program: testproject.FakeClaude(t, "sleep 30"), Orka: "orka"}
	if _, err := earlier.Start("fix/build-1", "x", make(chan worker.Exit, 1)); err != nil {
		t.Fatal(err)
	}
	_, events := runningAgents(t, project, withAgent(true), "sleep 30")

	ended := waitFor(t, events, event.RunEnded, anyEvent)

	if ended.Run.Failure != "the Worktree of the Run is gone, so orka cannot start a new session" {
		t.Fatalf("ended = %+v", ended.Run)
	}
	if tabs, _ := worker.FindTabs(project); len(tabs) != 0 {
		t.Fatalf("the earlier tab is still open: %v", tabs)
	}
}

// TestCtrlCDeletesThePromptOfAnOpenAgentRun proves that the Task text does not stay in .orka/run-prompts after a stop.
func TestCtrlCDeletesThePromptOfAnOpenAgentRun(t *testing.T) {
	testproject.FakeRex(t)
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\n---\n"})
	markdownSource, err := markdown.Open(project)
	if err != nil {
		t.Fatal(err)
	}
	prompts, _ := prompt.Load(project, []string{"build"})
	testproject.GitRepo(t, project)
	ctx, cancel := context.WithCancel(context.Background())
	events := make(chan event.Event)
	go loop.Run(ctx, markdownSource, loop.Config{Settings: withAgent(true), ProjectFolder: project, Prompts: prompts, Programs: map[string]string{harness.ClaudeCode: testproject.FakeClaude(t, "sleep 30")}, Orka: "orka", BaseBranch: "main"}, events)
	waitFor(t, events, event.RunStarted, anyEvent)

	cancel()
	for range events {
	}

	if _, err := os.Stat(filepath.Join(project, ".orka", "run-prompts", "fix", "build-1.md")); !os.IsNotExist(err) {
		t.Fatalf("the prompt file is still there: %v", err)
	}
}

// TestAnEndedRunWithAnOpenQuestionDoesNotShowItAgainAtStart proves that old Questions do not print at each start.
func TestAnEndedRunWithAnOpenQuestionDoesNotShowItAgainAtStart(t *testing.T) {
	testproject.FakeRex(t)
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\nstate: not done\nreason: failed\n---\n"})
	testproject.WriteRunRecord(t, project, "fix", "build-1.md", "---\nversion: 1\nworker: claude\nstate: failed\nfailure: x\nstarted: 2026-12-28T10:00:00Z\n"+
		"questions:\n  - text: Which?\n    asked: 2026-12-28T10:01:00Z\n---\n")
	_, events := runningAgents(t, project, withAgent(true), "sleep 30")

	for _, received := range collectFor(events, 20*testInterval) {
		if received.Kind == event.QuestionAsked {
			t.Fatalf("an old Question showed again: %+v", received)
		}
	}
}

// TestNoRunStartsUntilTheEarlierCopysTabsAreFound proves that orka cannot take its own new tab for an old one.
func TestNoRunStartsUntilTheEarlierCopysTabsAreFound(t *testing.T) {
	state := testproject.FakeRex(t)
	down := filepath.Join(state, "down")
	if err := os.WriteFile(down, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\n---\n"})
	_, events := runningAgents(t, project, withAgent(true), "sleep 30")

	for _, received := range collectFor(events, 20*testInterval) {
		if received.Kind == event.RunStarted {
			t.Fatalf("a Run started before the earlier copy's tabs were found: %+v", received.Run)
		}
	}
	if err := os.Remove(down); err != nil {
		t.Fatal(err)
	}
	waitFor(t, events, event.RunStarted, anyEvent)
}

// TestTheFirstPassSendsRunFoundForEachOpenRun proves that a screen learns the Runs that orka cannot end yet at start.
func TestTheFirstPassSendsRunFoundForEachOpenRun(t *testing.T) {
	state := testproject.FakeRex(t)
	if err := os.WriteFile(filepath.Join(state, "down"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\nstate: in progress\n---\n", "old.md": "---\nstate: done\n---\n"})
	testproject.WriteRunRecord(t, project, "fix", "build-1.md", "---\nversion: 1\nworker: claude\nstate: running\nstarted: 2026-12-28T10:00:00Z\n---\n")
	testproject.WriteRunRecord(t, project, "old", "build-1.md", "---\nversion: 1\nworker: claude\nstate: done\noutcome: done\nstarted: 2026-12-28T10:00:00Z\n---\n")
	_, events := runningAgents(t, project, withAgent(true), "sleep 30")

	var found []string
	for _, received := range collectFor(events, 20*testInterval) {
		if received.Kind == event.RunFound {
			found = append(found, received.Run.ID)
		}
	}

	if len(found) != 1 || found[0] != "fix/build-1" {
		t.Fatalf("found = %v", found)
	}
}

// TestTheFirstPassSendsRunKnownOnceForEachEndedRun proves that a screen learns the history of a Task at start, and only at start.
func TestTheFirstPassSendsRunKnownOnceForEachEndedRun(t *testing.T) {
	state := testproject.FakeRex(t)
	if err := os.WriteFile(filepath.Join(state, "down"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	project := testproject.WithTasks(t, map[string]string{"old.md": "---\nstate: done\n---\n"})
	testproject.WriteRunRecord(t, project, "old", "build-1.md", "---\nversion: 1\nworker: claude\nstate: done\noutcome: done\n"+
		"started: 2026-12-28T10:00:00Z\nlinks:\n  - https://example.com/pull/7\n"+
		"questions:\n  - text: Which?\n    asked: 2026-12-28T10:01:00Z\n    answer: This one\n    answered: 2026-12-28T10:02:00Z\n---\n")
	_, events := runningAgents(t, project, withAgent(true), "sleep 30")

	var known []event.Event
	for _, received := range collectFor(events, 20*testInterval) {
		if received.Kind == event.RunKnown {
			known = append(known, received)
		}
	}

	if len(known) != 1 || known[0].Run.ID != "old/build-1" || len(known[0].Run.Links) != 1 || len(known[0].Run.Questions) != 1 {
		t.Fatalf("known = %+v", known)
	}
}

// TestAFailureThatCannotBeWrittenIsWrittenLater proves that a Run does not stay open for ever when one write fails.
func TestAFailureThatCannotBeWrittenIsWrittenLater(t *testing.T) {
	testproject.FakeRex(t)
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\n---\n"})
	_, events := runningAgents(t, project, withAgent(true), `while [ ! -f "$ORKA_PROJECT/go" ]; do sleep 0.01; done; exit 3`)
	waitFor(t, events, event.RunStarted, anyEvent)
	// Another local user holds the lock on the runs folder, so the first write of Failed gives up.
	folder, err := os.Open(filepath.Join(project, ".tasks", ".runs", "fix"))
	if err != nil {
		t.Fatal(err)
	}
	defer folder.Close()
	if err := syscall.Flock(int(folder.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, "go"), nil, 0o600); err != nil {
		t.Fatal(err)
	}

	// The write gives up only after the 10 s lock wait, which is the whole limit of waitFor.
	found := false
	for second := 0; second < 30 && !found; second++ {
		for _, received := range collectFor(events, time.Second) {
			found = found || received.Kind == event.SourceNotWritten
		}
	}
	if !found {
		t.Fatal("no source not written Event within thirty seconds")
	}
	if err := syscall.Flock(int(folder.Fd()), syscall.LOCK_UN); err != nil {
		t.Fatal(err)
	}

	if ended := waitFor(t, events, event.RunEnded, anyEvent); ended.Run.State != run.Failed {
		t.Fatalf("ended = %+v", ended.Run)
	}
}

// TestAnAgentRunStartsInItsOwnWorktreeOfItsRunBranch proves that the agent works on its Run Branch, not in the project folder.
func TestAnAgentRunStartsInItsOwnWorktreeOfItsRunBranch(t *testing.T) {
	testproject.FakeRex(t)
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\n---\n"})
	_, events := runningAgents(t, project, withAgent(true), `{ pwd -P; git branch --show-current; } > "$ORKA_PROJECT/where.tmp"; mv "$ORKA_PROJECT/where.tmp" "$ORKA_PROJECT/where.seen"; sleep 30`)
	waitFor(t, events, event.RunStarted, anyEvent)

	seen := waitForContent(t, filepath.Join(project, "where.seen"))

	resolved, err := filepath.EvalSymlinks(project)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(resolved, ".orka", "worktrees", "fix", "build-1") + "\norka-runs/fix/build-1\n"; seen != want {
		t.Fatalf("where.seen = %q, want %q", seen, want)
	}
}

// TestTheWorktreeIsRemovedWhenTheRunEnds proves that an ended Run leaves no folder behind.
func TestTheWorktreeIsRemovedWhenTheRunEnds(t *testing.T) {
	testproject.FakeRex(t)
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\n---\n"})
	markdownSource, events := runningAgents(t, project, withAgent(true), "sleep 30")
	started := waitFor(t, events, event.RunStarted, anyEvent)
	folder := filepath.Join(project, ".orka", "worktrees", "fix", "build-1")
	if _, err := os.Stat(folder); err != nil {
		t.Fatal(err)
	}

	reportDone(t, markdownSource, started.Run.ID)
	waitFor(t, events, event.TaskChanged, taskIs("fix", task.Done))

	if _, err := os.Stat(folder); !os.IsNotExist(err) {
		t.Fatalf("the Worktree is still there: %v", err)
	}
}

// TestAWorktreeWithChangesThatAreNotCommittedIsKeptAndNamed proves that orka never deletes an agent's work.
func TestAWorktreeWithChangesThatAreNotCommittedIsKeptAndNamed(t *testing.T) {
	testproject.FakeRex(t)
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\n---\n"})
	markdownSource, events := runningAgents(t, project, withAgent(true), "echo work > work.txt; sleep 30")
	started := waitFor(t, events, event.RunStarted, anyEvent)
	work := filepath.Join(project, ".orka", "worktrees", "fix", "build-1", "work.txt")
	waitForContent(t, work)

	reportDone(t, markdownSource, started.Run.ID)
	kept := waitFor(t, events, event.WorktreeKept, anyEvent)

	if kept.Ref != ".orka/worktrees/fix/build-1" {
		t.Fatalf("kept = %+v", kept)
	}
	if _, err := os.Stat(work); err != nil {
		t.Fatal(err)
	}
}

// withTwoParallelSteps gives settings with build and docs, two agent Steps that need nothing, and room for both.
func withTwoParallelSteps() settings.Settings {
	loaded, maximum := withAgent(true), 2
	loaded.MaxAgentRuns = &maximum
	loaded.Steps = []settings.Step{{Name: "build", Kind: "build", Worker: "claude"}, {Name: "docs", Kind: "build", Worker: "claude"}}
	return loaded
}

// TestTwoAgentRunsOfOneTaskAreOpenAtTheSameTimeInTheirOwnWorktrees proves that parallel Steps of a Task do not take turns.
func TestTwoAgentRunsOfOneTaskAreOpenAtTheSameTimeInTheirOwnWorktrees(t *testing.T) {
	testproject.FakeRex(t)
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\n---\n"})
	script := `seen="$ORKA_PROJECT/$(basename "$PWD")"; { pwd -P; git branch --show-current; } > "$seen.tmp"; mv "$seen.tmp" "$seen.seen"; sleep 30`
	_, events := runningAgents(t, project, withTwoParallelSteps(), script)

	waitFor(t, events, event.RunStarted, anyEvent)
	waitFor(t, events, event.RunStarted, anyEvent)
	build := waitForContent(t, filepath.Join(project, "build-1.seen"))
	docs := waitForContent(t, filepath.Join(project, "docs-1.seen"))

	resolved, err := filepath.EvalSymlinks(project)
	if err != nil {
		t.Fatal(err)
	}
	worktrees := filepath.Join(resolved, ".orka", "worktrees", "fix")
	if want := filepath.Join(worktrees, "build-1") + "\norka-runs/fix/build-1\n"; build != want {
		t.Fatalf("build-1.seen = %q, want %q", build, want)
	}
	if want := filepath.Join(worktrees, "docs-1") + "\norka-runs/fix/docs-1\n"; docs != want {
		t.Fatalf("docs-1.seen = %q, want %q", docs, want)
	}
}

// TestTwoParallelAgentRunsOfOneTaskBothPutTheirCommitsOnTheTaskBranch proves that orka joins each parallel Run Branch.
func TestTwoParallelAgentRunsOfOneTaskBothPutTheirCommitsOnTheTaskBranch(t *testing.T) {
	testproject.FakeRex(t)
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\n---\n"})
	repoWithIdentity(t, project)
	script := `name="$(basename "$PWD")"; echo work > "$name.txt" && git add "$name.txt" && ` +
		`git -c user.name=orka -c user.email=orka@example.com -c commit.gpgsign=false commit --quiet --message "$name" && ` +
		`echo yes > "$ORKA_PROJECT/$name.committed"; sleep 30`
	markdownSource, events := runningAgentsInRepo(t, project, withTwoParallelSteps(), script)
	first := waitFor(t, events, event.RunStarted, anyEvent)
	second := waitFor(t, events, event.RunStarted, anyEvent)
	waitForContent(t, filepath.Join(project, "build-1.committed"))
	waitForContent(t, filepath.Join(project, "docs-1.committed"))

	reportDone(t, markdownSource, first.Run.ID)
	reportDone(t, markdownSource, second.Run.ID)
	waitFor(t, events, event.TaskChanged, taskIs("fix", task.Done))

	if log := gitOutput(project, "log", "--format=%s", "main..orka/fix"); log != "docs-1\nbuild-1" {
		t.Fatalf("the commits on the Task Branch are %q", log)
	}
}

// TestTheMaximumOfAgentRunsAlsoCountsTheRunsOfOneTask proves that one Task with many parallel Steps cannot pass the maximum.
func TestTheMaximumOfAgentRunsAlsoCountsTheRunsOfOneTask(t *testing.T) {
	testproject.FakeRex(t)
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\n---\n"})
	loaded := withTwoParallelSteps()
	loaded.Steps = append(loaded.Steps, settings.Step{Name: "tests", Kind: "build", Worker: "claude"})
	markdownSource, events := runningAgents(t, project, loaded, "sleep 30")

	first := waitFor(t, events, event.RunStarted, anyEvent)
	waitFor(t, events, event.RunStarted, anyEvent)
	for _, received := range collectFor(events, 20*testInterval) {
		if received.Kind == event.RunStarted {
			t.Fatalf("a third agent Run of the Task started: %+v", received.Run)
		}
	}
	reportDone(t, markdownSource, first.Run.ID)

	if third := waitFor(t, events, event.RunStarted, anyEvent); third.Run.ID != "fix/tests-1" {
		t.Fatalf("third = %+v", third.Run)
	}
}

// commitScript is a fake claude that commits work.txt on its Run Branch, then writes the file committed in the project.
const commitScript = `echo work > work.txt && git add work.txt && ` +
	`git -c user.name=orka -c user.email=orka@example.com -c commit.gpgsign=false commit --quiet --message work && ` +
	`echo yes > "$ORKA_PROJECT/committed"; sleep 30`

// gitOutput runs git in the project and gives its output with no space at the ends, or "" if git fails.
func gitOutput(project string, args ...string) string {
	output, _ := exec.Command("git", append([]string{"-C", project}, args...)...).Output() //nolint:gosec // The test gives the arguments.
	return strings.TrimSpace(string(output))
}

// repoWithIdentity makes the project a git repo with a git identity, so orka can rebase in it.
func repoWithIdentity(t *testing.T, project string) {
	t.Helper()
	testproject.GitRepo(t, project)
	testproject.Git(t, project, "config", "user.name", "orka")
	testproject.Git(t, project, "config", "user.email", "orka@example.com")
	testproject.Git(t, project, "config", "commit.gpgsign", "false")
}

// TestADoneRunsCommitsAreOnTheTaskBranchBeforeTheNextStepStarts proves that each Step builds on the work of the Step before it.
func TestADoneRunsCommitsAreOnTheTaskBranchBeforeTheNextStepStarts(t *testing.T) {
	testproject.FakeRex(t)
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\n---\n"})
	loaded := withAgent(true)
	loaded.Steps = []settings.Step{
		{Name: "build", Kind: "build", Worker: "claude"},
		{Name: "docs", Kind: "build", Worker: "claude", Needs: []string{"build"}},
	}
	markdownSource, events := runningAgents(t, project, loaded, commitScript)
	started := waitFor(t, events, event.RunStarted, anyEvent)
	waitForContent(t, filepath.Join(project, "committed"))

	reportDone(t, markdownSource, started.Run.ID)
	waitFor(t, events, event.RunStarted, anyEvent)

	if gitOutput(project, "show", "orka/fix:work.txt") != "work" {
		t.Fatal("work.txt is not on the Task Branch")
	}
	if gitOutput(project, "branch", "--list", "orka-runs/fix/build-1") != "" {
		t.Fatal("the Run Branch of the joined Run is still there")
	}
}

// TestAFailedRunsCommitsStayOffTheTaskBranch proves that the half-done work of a failed Run does not join, and is not lost.
func TestAFailedRunsCommitsStayOffTheTaskBranch(t *testing.T) {
	testproject.FakeRex(t)
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\n---\n"})
	markdownSource, events := runningAgents(t, project, withAgent(true), commitScript)
	started := waitFor(t, events, event.RunStarted, anyEvent)
	waitForContent(t, filepath.Join(project, "committed"))

	if err := markdownSource.UpdateRun(started.Run.ID, func(changed *run.Run) error {
		changed.State, changed.Outcome, changed.Ended = run.Done, run.OutcomeFailed, time.Now()
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, events, event.TaskChanged, taskIs("fix", task.NotDone))

	if gitOutput(project, "show", "orka/fix:work.txt") != "" {
		t.Fatal("work.txt of the failed Run is on the Task Branch")
	}
	if gitOutput(project, "show", "orka-runs/fix/build-1:work.txt") != "work" {
		t.Fatal("the Run Branch of the failed Run is gone")
	}
}

// TestADoneRunThatAStoppedCopyDidNotJoinIsJoinedAtTheNextStart proves that git, not orka's memory, holds which joins are left.
func TestADoneRunThatAStoppedCopyDidNotJoinIsJoinedAtTheNextStart(t *testing.T) {
	testproject.FakeRex(t)
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\nstate: in progress\n---\n"})
	testproject.WriteRunRecord(t, project, "fix", "build-1.md", "---\nversion: 1\nworker: claude\nstate: done\noutcome: done\nstarted: 2026-12-28T10:00:00Z\n---\n")
	repoWithIdentity(t, project)
	testproject.Git(t, project, "branch", "orka/fix", "main")
	testproject.Git(t, project, "checkout", "--quiet", "-b", "orka-runs/fix/build-1")
	testproject.Git(t, project, "commit", "--quiet", "--allow-empty", "--message", "work")
	testproject.Git(t, project, "checkout", "--quiet", "main")
	_, events := runningAgentsInRepo(t, project, withAgent(true), "sleep 30")

	waitFor(t, events, event.TaskChanged, taskIs("fix", task.Done))

	if gitOutput(project, "log", "-1", "--format=%s", "orka/fix") != "work" {
		t.Fatal("the commit of the Run is not on the Task Branch")
	}
}

// TestATaskWhoseRunBranchDoesNotJoinDoesNotGoToDone proves that a Task cannot finish without the commits of its Runs.
func TestATaskWhoseRunBranchDoesNotJoinDoesNotGoToDone(t *testing.T) {
	testproject.FakeRex(t)
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\nstate: in progress\n---\n"})
	testproject.WriteRunRecord(t, project, "fix", "build-1.md", "---\nversion: 1\nworker: claude\nstate: done\noutcome: done\nstarted: 2026-12-28T10:00:00Z\n---\n")
	repoWithIdentity(t, project)
	testproject.Git(t, project, "checkout", "--quiet", "-b", "orka-runs/fix/build-1")
	commitSame(t, project, "run")
	testproject.Git(t, project, "checkout", "--quiet", "-b", "orka/fix", "main")
	commitSame(t, project, "task")
	testproject.Git(t, project, "checkout", "--quiet", "main")
	_, events := runningAgentsInRepo(t, project, withAgent(true), "sleep 30")

	failed := waitFor(t, events, event.JoinFailed, anyEvent)

	if failed.Ref != "fix/build-1" {
		t.Fatalf("failed = %+v", failed)
	}
	for _, received := range collectFor(events, 20*testInterval) {
		if received.Kind == event.TaskChanged && received.Task.State == task.Done {
			t.Fatal("the Task went to Done without the commits of its Run")
		}
	}
}

// taskWhoseRunBranchConflicts makes a Task whose Done design Run has commits that conflict with the Task Branch, so the join fails.
// It runs with withoutRebaseStep, where build needs design.
func taskWhoseRunBranchConflicts(t *testing.T) string {
	t.Helper()
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\nstate: in progress\n---\n"})
	testproject.WriteRunRecord(t, project, "fix", "design-1.md", "---\nversion: 1\nworker: claude\nstate: done\noutcome: done\nstarted: 2026-12-28T10:00:00Z\n---\n")
	repoWithIdentity(t, project)
	testproject.Git(t, project, "checkout", "--quiet", "-b", "orka-runs/fix/design-1")
	commitSame(t, project, "run")
	testproject.Git(t, project, "checkout", "--quiet", "-b", "orka/fix", "main")
	commitSame(t, project, "task")
	testproject.Git(t, project, "checkout", "--quiet", "main")
	return project
}

// joinRunBranchByHand puts the commits of the design Run on the Task Branch of fix, as a person does after a failed join.
func joinRunBranchByHand(t *testing.T, project string) {
	t.Helper()
	folder := filepath.Join(t.TempDir(), "fix")
	testproject.Git(t, project, "worktree", "add", "--quiet", folder, "orka/fix")
	testproject.Git(t, folder, "reset", "--quiet", "--hard", "orka-runs/fix/design-1")
	testproject.Git(t, project, "worktree", "remove", folder)
}

// TestARunBranchThatOrkaCannotJoinShowsTheReasonAsItsWaitingMark proves that a Task whose commits do not join says why.
func TestARunBranchThatOrkaCannotJoinShowsTheReasonAsItsWaitingMark(t *testing.T) {
	testproject.FakeRex(t)
	project := taskWhoseRunBranchConflicts(t)
	_, events := runningAgentsInRepo(t, project, withoutRebaseStep(), "sleep 30")

	waitFor(t, events, event.WaitingChanged, waitingIs("fix", "cannot join"))
}

// TestTheWaitingMarkGoesWhenTheJoinSucceedsAndTheNextStepStarts proves that a Task continues by itself once its commits join.
func TestTheWaitingMarkGoesWhenTheJoinSucceedsAndTheNextStepStarts(t *testing.T) {
	testproject.FakeRex(t)
	project := taskWhoseRunBranchConflicts(t)
	_, events := runningAgentsInRepo(t, project, withoutRebaseStep(), "sleep 30")
	waitFor(t, events, event.WaitingChanged, waitingIs("fix", "cannot join"))

	joinRunBranchByHand(t, project)

	waitFor(t, events, event.RunStarted, runIs("fix/build-1"))
	waitFor(t, events, event.WaitingChanged, waitingIs("fix", ""))
}

// TestTheWaitingMarkGoesWhenAPersonDeletesTheRunBranchThatOrkaCannotJoin proves that a mark does not outlive its Run Branch,
// so a Task continues after a person deals with the commits and deletes the branch, and orka never joins it.
func TestTheWaitingMarkGoesWhenAPersonDeletesTheRunBranchThatOrkaCannotJoin(t *testing.T) {
	testproject.FakeRex(t)
	project := taskWhoseRunBranchConflicts(t)
	_, events := runningAgentsInRepo(t, project, withoutRebaseStep(), "sleep 30")
	waitFor(t, events, event.WaitingChanged, waitingIs("fix", "cannot join"))

	// update-ref deletes the branch in one step, although orka's Worktree has it checked out.
	// git branch -D refuses that, and a Worktree removed first lets orka add it again and join.
	testproject.Git(t, project, "update-ref", "-d", "refs/heads/orka-runs/fix/design-1")

	waitFor(t, events, event.RunStarted, runIs("fix/build-1"))
	waitFor(t, events, event.WaitingChanged, waitingIs("fix", ""))
}

// commitSame commits same.txt with the content, so two branches that do it conflict.
func commitSame(t *testing.T, project, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(project, "same.txt"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	testproject.Git(t, project, "add", "same.txt")
	testproject.Git(t, project, "commit", "--quiet", "--message", content)
}

// waitForContent waits up to fifteen seconds until a file has content, and returns it.
func waitForContent(t *testing.T, path string) string {
	t.Helper()
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if content, err := os.ReadFile(path); err == nil && len(content) > 0 { //nolint:gosec // The test gives the path.
			return string(content)
		}
	}
	t.Fatalf("%s has no content after fifteen seconds", path)
	return ""
}

// TestARunIsToldHowToReadEarlierRunsOnlyWhenTheTaskHasThem proves that the loop gives the earlier-Runs text to the second Run of a Task, not the first.
func TestARunIsToldHowToReadEarlierRunsOnlyWhenTheTaskHasThem(t *testing.T) {
	testproject.FakeRex(t)
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\n---\n"})
	person := true
	loaded := settings.Settings{
		Interval: testInterval,
		Workers:  map[string]settings.Worker{"claude": {Kind: "agent", Harness: "claude-code", Person: &person}},
		Steps:    []settings.Step{{Name: "design", Kind: "design", Worker: "claude"}, {Name: "build", Kind: "build", Worker: "claude", Needs: []string{"design"}}},
	}
	prompts, problems := prompt.Load(project, []string{"design", "build"})
	if len(problems) != 0 {
		t.Fatal(problems)
	}
	testproject.GitRepo(t, project)
	markdownSource, events := runningLoop(t, loop.Config{Settings: loaded, ProjectFolder: project, Prompts: prompts, Programs: map[string]string{harness.ClaudeCode: testproject.FakeClaude(t, "sleep 30")}, Orka: "orka", BaseBranch: "main"})

	design := waitFor(t, events, event.RunStarted, anyEvent)
	designPrompt := readRunPrompt(t, project, design.Run.ID)
	reportDone(t, markdownSource, design.Run.ID)
	build := waitFor(t, events, event.RunStarted, anyEvent)
	buildPrompt := readRunPrompt(t, project, build.Run.ID)

	if strings.Contains(designPrompt, "Earlier Runs") {
		t.Fatalf("the first Run of the Task got text about earlier Runs:\n%s", designPrompt)
	}
	testproject.AssertContains(t, buildPrompt, "## Earlier Runs", "orka runs")
}

// readRunPrompt reads the prompt file that orka wrote for a Run.
func readRunPrompt(t *testing.T, project, runID string) string {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(project, ".orka", "run-prompts", runID+".md"))
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}

// taskWithRewritingRunBranch makes a Task fix whose Done build Run replaced the commit on the Task Branch with a new one on
// main, as the agent of Task 109 did when it split a commit. A rebase of that Run Branch conflicts. The Task Branch is on origin.
func taskWithRewritingRunBranch(t *testing.T) (project, origin string) {
	t.Helper()
	project = testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\nstate: in progress\n---\n"})
	testproject.WriteRunRecord(t, project, "fix", "build-1.md", "---\nversion: 1\nworker: claude\nstate: done\noutcome: done\nstarted: 2026-12-28T10:00:00Z\n---\n")
	repoWithIdentity(t, project)
	testproject.Git(t, project, "checkout", "--quiet", "-b", "orka/fix")
	commitSame(t, project, "first")
	testproject.Git(t, project, "branch", "orka-runs/fix/build-1", "orka/fix")
	testproject.Git(t, project, "checkout", "--quiet", "orka-runs/fix/build-1")
	testproject.Git(t, project, "reset", "--quiet", "--hard", "main")
	commitSame(t, project, "split")
	testproject.Git(t, project, "checkout", "--quiet", "main")
	origin = t.TempDir()
	testproject.Git(t, origin, "init", "--quiet", "--bare")
	testproject.Git(t, project, "remote", "add", "origin", origin)
	testproject.Git(t, project, "push", "--quiet", "origin", "main", "orka/fix")
	return project, origin
}

// TestARunBranchThatRewroteTheTaskBranchReplacesItOnOrigin proves the Task 109 case: orka accepts a split of commits on
// the Task Branch, and pushes the new Task Branch with a lease.
func TestARunBranchThatRewroteTheTaskBranchReplacesItOnOrigin(t *testing.T) {
	testproject.FakeRex(t)
	project, origin := taskWithRewritingRunBranch(t)
	runTip := gitOutput(project, "rev-parse", "orka-runs/fix/build-1")
	_, events := runningAgentsInRepo(t, project, withAgent(true), "sleep 30")

	waitFor(t, events, event.TaskChanged, taskIs("fix", task.Done))

	if gitOutput(project, "rev-parse", "orka/fix") != runTip || gitOutput(origin, "rev-parse", "orka/fix") != runTip {
		t.Fatal("the Task Branch is not at the tip of the Run Branch, here and on origin")
	}
}

// TestARunBranchThatRewroteTheTaskBranchAndLostALaterJoinWaitsAndNamesTheCommit proves that a person sees why the Task
// stops, and which commit the Run would drop.
func TestARunBranchThatRewroteTheTaskBranchAndLostALaterJoinWaitsAndNamesTheCommit(t *testing.T) {
	testproject.FakeRex(t)
	project, _ := taskWithRewritingRunBranch(t)
	testproject.Git(t, project, "checkout", "--quiet", "orka/fix")
	if err := os.WriteFile(filepath.Join(project, "docs.txt"), []byte("docs"), 0o600); err != nil {
		t.Fatal(err)
	}
	testproject.Git(t, project, "add", "docs.txt")
	testproject.Git(t, project, "commit", "--quiet", "--message", "docs")
	testproject.Git(t, project, "checkout", "--quiet", "main")
	laterJoin := gitOutput(project, "rev-parse", "orka/fix")
	_, events := runningAgentsInRepo(t, project, withAgent(true), "sleep 30")

	failed := waitFor(t, events, event.JoinFailed, anyEvent)
	waitFor(t, events, event.WaitingChanged, waitingIs("fix", "cannot join"))

	if !strings.Contains(failed.Message, "rewrote commits of the Task Branch") || !strings.Contains(failed.Message, laterJoin) {
		t.Fatalf("failed = %q", failed.Message)
	}
}
