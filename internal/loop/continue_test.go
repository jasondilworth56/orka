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
	"github.com/jasondilworth56/orka/internal/loop"
	"github.com/jasondilworth56/orka/internal/markdown"
	"github.com/jasondilworth56/orka/internal/run"
	"github.com/jasondilworth56/orka/internal/task"
	"github.com/jasondilworth56/orka/internal/testproject"
	"github.com/jasondilworth56/orka/internal/worker"
)

// stoppableLoop starts the loop with config on the Markdown Source of its project. The stop function cancels the loop
// and waits until it has stopped, so a second loop can start in the same project.
func stoppableLoop(t *testing.T, config loop.Config) (*markdown.Source, <-chan event.Event, func()) {
	t.Helper()
	markdownSource, err := markdown.Open(config.ProjectFolder)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	events := make(chan event.Event)
	go loop.Run(ctx, markdownSource, config, events)
	stopped := false
	stop := func() {
		stopped = true
		cancel()
		for range events {
		}
	}
	t.Cleanup(func() {
		if !stopped {
			stop()
		}
	})
	return markdownSource, events, stop
}

// askQuestion does what orka question ask does for a Run.
func askQuestion(t *testing.T, markdownSource *markdown.Source, id, text string, options ...string) {
	t.Helper()
	if err := markdownSource.UpdateRun(id, func(changed *run.Run) error {
		changed.State = run.Waiting
		changed.Questions = append(changed.Questions, run.Question{Text: text, Options: options, Asked: time.Now()})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// onlyRun gives the one Run in the Source.
func onlyRun(t *testing.T, markdownSource *markdown.Source) run.Run {
	t.Helper()
	runs, _, err := markdownSource.ListRuns()
	if err != nil || len(runs) != 1 {
		t.Fatalf("runs = %+v, %v", runs, err)
	}
	return runs[0]
}

// stoppedWhileWaiting starts an agent Run in a new git project, makes it ask a Question, and stops orka.
// It gives the project.
func stoppedWhileWaiting(t *testing.T) string {
	t.Helper()
	testproject.FakeRex(t)
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\n---\n"})
	testproject.GitRepo(t, project)
	markdownSource, events, stop := stoppableLoop(t, agentConfig(t, project, withAgent(true), "sleep 30"))
	started := waitFor(t, events, event.RunStarted, anyEvent)
	askQuestion(t, markdownSource, started.Run.ID, "Which store?", "file", "table")
	waitFor(t, events, event.QuestionAsked, anyEvent)
	stop()
	return project
}

// TestAWaitingAgentRunStaysOpenWithItsQuestionWhenOrkaStops proves that Ctrl-C does not lose a Run that waits for an answer.
func TestAWaitingAgentRunStaysOpenWithItsQuestionWhenOrkaStops(t *testing.T) {
	project := stoppedWhileWaiting(t)

	markdownSource, err := markdown.Open(project)
	if err != nil {
		t.Fatal(err)
	}
	stopped := onlyRun(t, markdownSource)
	if stopped.State != run.Waiting || !stopped.HasOpenQuestion() || stopped.Questions[0].Text != "Which store?" {
		t.Fatalf("run = %+v", stopped)
	}
	if tabs, _ := worker.FindTabs(project); len(tabs) != 0 {
		t.Fatalf("the tab is still open: %v", tabs)
	}
}

// TestARunningAgentRunFailsWhenOrkaStops proves that only a Waiting agent Run stays open after Ctrl-C.
func TestARunningAgentRunFailsWhenOrkaStops(t *testing.T) {
	testproject.FakeRex(t)
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\n---\n"})
	testproject.GitRepo(t, project)
	markdownSource, events, stop := stoppableLoop(t, agentConfig(t, project, withAgent(true), "sleep 30"))
	waitFor(t, events, event.RunStarted, anyEvent)

	stop()

	if stopped := onlyRun(t, markdownSource); stopped.State != run.Failed || stopped.Failure != "orka stopped while the Run was running" {
		t.Fatalf("run = %+v", stopped)
	}
}

// TestAStoppedRunningAgentRunLeavesItsTaskInProgressAtTheNextStart proves that Ctrl-C does not make the Task of a Running agent Run Not Done.
func TestAStoppedRunningAgentRunLeavesItsTaskInProgressAtTheNextStart(t *testing.T) {
	testproject.FakeRex(t)
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\n---\n"})
	testproject.GitRepo(t, project)
	_, events, stop := stoppableLoop(t, agentConfig(t, project, withAgent(true), "sleep 30"))
	waitFor(t, events, event.RunStarted, anyEvent)
	stop()

	markdownSource, events := runningAgentsInRepo(t, project, withAgent(true), "sleep 30")
	waitFor(t, events, event.RunStarted, anyEvent)

	tasks, _, err := markdownSource.ListTasks()
	if err != nil || len(tasks) != 1 || tasks[0].State != task.InProgress {
		t.Fatalf("tasks = %+v, %v", tasks, err)
	}
}

// TestAtTheNextStartAStoppedRunningAgentRunGetsANewRunOfItsStep proves that the Step starts again in a new Run.
func TestAtTheNextStartAStoppedRunningAgentRunGetsANewRunOfItsStep(t *testing.T) {
	testproject.FakeRex(t)
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\n---\n"})
	testproject.GitRepo(t, project)
	_, events, stop := stoppableLoop(t, agentConfig(t, project, withAgent(true), "sleep 30"))
	waitFor(t, events, event.RunStarted, anyEvent)
	stop()

	markdownSource, events := runningAgentsInRepo(t, project, withAgent(true), "sleep 30")
	started := waitFor(t, events, event.RunStarted, anyEvent)

	if started.Run.ID != "fix/build-2" || started.Run.State != run.Running {
		t.Fatalf("started = %+v", started.Run)
	}
	runs, _, err := markdownSource.ListRuns()
	if err != nil || len(runs) != 2 {
		t.Fatalf("runs = %+v, %v", runs, err)
	}
	for _, listed := range runs {
		if listed.ID == "fix/build-1" && (listed.State != run.Failed || listed.Failure != "orka stopped while the Run was running") {
			t.Fatalf("the stopped Run = %+v", listed)
		}
	}
}

// TestAnAgentRunThatFailsForAnotherReasonMakesItsTaskNotDone proves that a failure other than a stop by orka makes its Task Not Done.
func TestAnAgentRunThatFailsForAnotherReasonMakesItsTaskNotDone(t *testing.T) {
	testproject.FakeRex(t)
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\n---\n"})
	_, events := runningAgents(t, project, withAgent(false), "exit 1")

	changed := waitFor(t, events, event.TaskChanged, func(received event.Event) bool { return received.Task.State == task.NotDone })

	if changed.Task.NotDoneReason != "failed" {
		t.Fatalf("changed = %+v", changed.Task)
	}
}

// TestAWaitingProgramRunFailsWhenOrkaStopsAndSaysWhy proves that a Run with no prompt cannot wait for a new session.
func TestAWaitingProgramRunFailsWhenOrkaStopsAndSaysWhy(t *testing.T) {
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\n---\n"})
	markdownSource, events, stop := runningWith(t, project, withStep("sleep 30"))
	started := waitFor(t, events, event.RunStarted, anyEvent)
	askQuestion(t, markdownSource, started.Run.ID, "Which?")
	waitFor(t, events, event.QuestionAsked, anyEvent)

	stop()

	stopped := onlyRun(t, markdownSource)
	if stopped.State != run.Failed || stopped.Failure != "orka stopped while the Run waited for an answer, and only an agent Run can start again" {
		t.Fatalf("run = %+v", stopped)
	}
}

// TestAtTheNextStartAWaitingAgentRunGetsANewSessionWithTheSameRunIDAndItsQuestion proves that the agent goes on with the same Run.
func TestAtTheNextStartAWaitingAgentRunGetsANewSessionWithTheSameRunIDAndItsQuestion(t *testing.T) {
	project := stoppedWhileWaiting(t)

	_, events := runningAgentsInRepo(t, project, withAgent(true), "sleep 30")
	continued := waitFor(t, events, event.RunContinued, anyEvent)

	if continued.Run.ID != "fix/build-1" || continued.Run.State != run.Waiting {
		t.Fatalf("continued = %+v", continued.Run)
	}
	if tabs, err := worker.FindTabs(project); err != nil || tabs["fix/build-1"] == "" {
		t.Fatalf("tabs = %v, %v", tabs, err)
	}
	testproject.AssertContains(t, readRunPrompt(t, project, "fix/build-1"),
		"## This Run continues", "1. Which store?\n   Options: file, table\n   No answer yet.\n", "Run Branch orka-runs/fix/build-1")
	for _, received := range collectFor(events, 10*testInterval) {
		if received.Kind == event.RunStarted || received.Kind == event.RunEnded {
			t.Fatalf("the restart started or ended a Run: %s %+v", received.Kind, received.Run)
		}
	}
}

// TestAWaitingAgentRunFailsAtStartWhenAPersonClosedItsTask proves that a person can still fail such a Run on purpose.
func TestAWaitingAgentRunFailsAtStartWhenAPersonClosedItsTask(t *testing.T) {
	project := stoppedWhileWaiting(t)
	testproject.WriteTask(t, project, "fix.md", "---\ntitle: Fix\nstate: not done\nreason: punted\n---\n")

	_, events := runningAgentsInRepo(t, project, withAgent(true), "sleep 30")
	ended := waitFor(t, events, event.RunEnded, anyEvent)

	if ended.Run.State != run.Failed || ended.Run.Failure != "the Task is Not Done in the Source, so orka starts no new session" {
		t.Fatalf("ended = %+v", ended.Run)
	}
	if tabs, _ := worker.FindTabs(project); len(tabs) != 0 {
		t.Fatalf("a tab is open: %v", tabs)
	}
}

// TestTheRunFailsWhenTheTabOfItsNewSessionClosesAndGetsNoThirdSession proves that orka starts a new session only at start-up.
func TestTheRunFailsWhenTheTabOfItsNewSessionClosesAndGetsNoThirdSession(t *testing.T) {
	project := stoppedWhileWaiting(t)

	_, events := runningAgentsInRepo(t, project, withAgent(true), "exit 1")
	waitFor(t, events, event.RunContinued, anyEvent)
	ended := waitFor(t, events, event.RunEnded, anyEvent)
	waitFor(t, events, event.TaskChanged, taskIs("fix", task.NotDone))

	if ended.Run.ID != "fix/build-1" || !strings.HasPrefix(ended.Run.Failure, "the agent exited with code 1 and gave no report") {
		t.Fatalf("ended = %+v", ended.Run)
	}
	for _, received := range collectFor(events, 10*testInterval) {
		if received.Kind == event.RunContinued || received.Kind == event.RunStarted {
			t.Fatalf("orka opened another session: %s %+v", received.Kind, received.Run)
		}
	}
}

// TestAWaitingAgentRunWaitsForItsTaskFileToBeReadableAtStart proves that a Task file that orka cannot read does not fail the Run.
func TestAWaitingAgentRunWaitsForItsTaskFileToBeReadableAtStart(t *testing.T) {
	project := stoppedWhileWaiting(t)
	testproject.WriteTask(t, project, "fix.md", "---\ntitle: Fix\nbogus: [\n---\n")

	markdownSource, events := runningAgentsInRepo(t, project, withAgent(true), "sleep 30")
	waitFor(t, events, event.TaskNotRead, anyEvent)
	for _, received := range collectFor(events, 10*testInterval) {
		if received.Kind == event.RunEnded || received.Kind == event.RunContinued {
			t.Fatalf("orka acted on the Run before it could read its Task: %s %+v", received.Kind, received.Run)
		}
	}
	if waiting := onlyRun(t, markdownSource); waiting.State != run.Waiting {
		t.Fatalf("run = %+v", waiting)
	}
	testproject.WriteTask(t, project, "fix.md", "---\ntitle: Fix\nstate: in progress\n---\n")

	continued := waitFor(t, events, event.RunContinued, anyEvent)

	if continued.Run.ID != "fix/build-1" {
		t.Fatalf("continued = %+v", continued.Run)
	}
}

// TestAWaitingAgentRunFailsAtStartWhenItsTaskIsNotInTheSource proves that orka starts no session for a Task that is gone.
func TestAWaitingAgentRunFailsAtStartWhenItsTaskIsNotInTheSource(t *testing.T) {
	project := stoppedWhileWaiting(t)
	if err := os.Remove(filepath.Join(project, ".tasks", "fix.md")); err != nil {
		t.Fatal(err)
	}

	_, events := runningAgentsInRepo(t, project, withAgent(true), "sleep 30")
	ended := waitFor(t, events, event.RunEnded, anyEvent)

	if ended.Run.Failure != "the Task is not in the Source, so orka starts no new session" {
		t.Fatalf("ended = %+v", ended.Run)
	}
}

// TestAWaitingAgentRunFailsAtStartWhenRexCannotOpenTheTabOfItsNewSession proves that a failed start ends the Run and says why.
func TestAWaitingAgentRunFailsAtStartWhenRexCannotOpenTheTabOfItsNewSession(t *testing.T) {
	project := stoppedWhileWaiting(t)
	if err := os.WriteFile(filepath.Join(os.Getenv("FAKE_REX_DIR"), "run-fails"), nil, 0o600); err != nil {
		t.Fatal(err)
	}

	_, events := runningAgentsInRepo(t, project, withAgent(true), "sleep 30")
	ended := waitFor(t, events, event.RunEnded, anyEvent)

	if !strings.HasPrefix(ended.Run.Failure, "orka could not start a new session: cannot open a Rex tab") {
		t.Fatalf("ended = %+v", ended.Run)
	}
}

// TestAWaitingProgramRunThatAnEarlierCopyLeftFailsAndSaysWhy proves that a crash gives a Waiting program Run the same clear failure as Ctrl-C.
func TestAWaitingProgramRunThatAnEarlierCopyLeftFailsAndSaysWhy(t *testing.T) {
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\nstate: in progress\n---\n"})
	leftOver := exec.Command("sleep", "30")
	leftOver.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := leftOver.Start(); err != nil {
		t.Fatal(err)
	}
	go func() { _ = leftOver.Wait() }()
	testproject.WriteRunRecord(t, project, "fix", "build-1.md", "---\nversion: 1\nworker: script\nstate: waiting\nstarted: 2026-12-28T10:00:00Z\n"+
		"questions:\n  - text: Which?\n    asked: 2026-12-28T10:01:00Z\n---\n")
	if err := worker.SavePIDs(project, map[string]int{"fix/build-1": leftOver.Process.Pid}); err != nil {
		t.Fatal(err)
	}
	_, events, _ := runningWith(t, project, withStep("sleep 30"))

	ended := waitFor(t, events, event.RunEnded, anyEvent)

	if ended.Run.Failure != "orka stopped while the Run waited for an answer, and only an agent Run can start again" {
		t.Fatalf("ended = %+v", ended.Run)
	}
}
