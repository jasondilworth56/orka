package loop_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jasondilworth56/orka/internal/event"
	"github.com/jasondilworth56/orka/internal/loop"
	"github.com/jasondilworth56/orka/internal/markdown"
	"github.com/jasondilworth56/orka/internal/run"
	"github.com/jasondilworth56/orka/internal/settings"
	"github.com/jasondilworth56/orka/internal/task"
	"github.com/jasondilworth56/orka/internal/testproject"
	"github.com/jasondilworth56/orka/internal/worker"
)

// withStep gives settings with one build Step whose Worker runs command.
func withStep(command string) settings.Settings {
	return settings.Settings{
		Interval: testInterval,
		Workers:  map[string]settings.Worker{"script": {Kind: "program", Command: command}},
		Steps:    []settings.Step{{Name: "build", Worker: "script"}},
	}
}

// runningWith starts the loop with the settings on a real Markdown Source. It returns the Source, the Events and a stop function.
// The stop function cancels the loop and returns every Event that it sends while it stops.
func runningWith(t *testing.T, project string, loaded settings.Settings) (*markdown.Source, <-chan event.Event, func() []event.Event) {
	t.Helper()
	markdownSource, err := markdown.Open(project)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	events := make(chan event.Event)
	go loop.Run(ctx, markdownSource, loop.Config{Settings: loaded, ProjectFolder: project}, events)
	stopped := false
	stop := func() []event.Event {
		stopped = true
		cancel()
		var rest []event.Event
		for received := range events {
			rest = append(rest, received)
		}
		return rest
	}
	t.Cleanup(func() {
		if !stopped {
			stop()
		}
	})
	return markdownSource, events, stop
}

// waitFor returns the first Event of the Kind that match accepts, and fails the test if none comes within ten seconds.
func waitFor(t *testing.T, events <-chan event.Event, kind event.Kind, match func(event.Event) bool) event.Event {
	t.Helper()
	deadline := time.After(10 * time.Second)
	for {
		select {
		case received, open := <-events:
			if !open {
				t.Fatalf("the loop stopped before a %s Event", kind)
			}
			if received.Kind == kind && match(received) {
				return received
			}
		case <-deadline:
			t.Fatalf("no %s Event within ten seconds", kind)
		}
	}
}

// anyEvent accepts every Event.
func anyEvent(event.Event) bool { return true }

// collectFor returns every Event that comes within the duration.
func collectFor(events <-chan event.Event, duration time.Duration) []event.Event {
	var received []event.Event
	deadline := time.After(duration)
	for {
		select {
		case change, open := <-events:
			if !open {
				return received
			}
			received = append(received, change)
		case <-deadline:
			return received
		}
	}
}

// taskIs accepts a Task Event for the Task in the Task State.
func taskIs(id string, state task.State) func(event.Event) bool {
	return func(received event.Event) bool { return received.Task.ID == id && received.Task.State == state }
}

// readTaskFile returns the content of a Task file.
func readTaskFile(t *testing.T, project, id string) string {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(project, ".tasks", id+".md"))
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}

// TestAReadyTaskGoesToDoneWhenItsRunReportsDone proves the whole path of one Task through one Step.
func TestAReadyTaskGoesToDoneWhenItsRunReportsDone(t *testing.T) {
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\n---\nBody\n"})
	markdownSource, events, _ := runningWith(t, project, withStep("sleep 30"))

	started := waitFor(t, events, event.RunStarted, anyEvent)
	// This is what orka report does.
	if err := markdownSource.UpdateRun(started.Run.ID, func(changed *run.Run) error {
		changed.State, changed.Outcome, changed.Ended = run.Done, run.OutcomeDone, time.Now()
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	ended := waitFor(t, events, event.RunEnded, anyEvent)
	waitFor(t, events, event.TaskChanged, taskIs("fix", task.Done))

	if started.Run.ID != "fix/build-1" || ended.Run.Outcome != run.OutcomeDone {
		t.Fatalf("started = %+v, ended = %+v", started.Run, ended.Run)
	}
	if content := readTaskFile(t, project, "fix"); content != "---\ntitle: Fix\nstate: done\n---\nBody\n" {
		t.Fatalf("Task file = %q", content)
	}
}

// TestATaskIsInProgressWhileItsRunRuns proves the Task State that a person sees during a Run.
func TestATaskIsInProgressWhileItsRunRuns(t *testing.T) {
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\n---\n"})
	_, events, _ := runningWith(t, project, withStep("sleep 30"))

	waitFor(t, events, event.TaskChanged, taskIs("fix", task.InProgress))

	if content := readTaskFile(t, project, "fix"); !strings.Contains(content, "state: in progress") {
		t.Fatalf("Task file = %q", content)
	}
}

// TestARunWhoseProcessExitsWithNoReportFailsAndItsTaskIsNotDone proves the rule of ADR 0009.
func TestARunWhoseProcessExitsWithNoReportFailsAndItsTaskIsNotDone(t *testing.T) {
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\n---\n"})
	_, events, _ := runningWith(t, project, withStep("exit 1"))

	ended := waitFor(t, events, event.RunEnded, anyEvent)
	changed := waitFor(t, events, event.TaskChanged, taskIs("fix", task.NotDone))

	if ended.Run.State != run.Failed || ended.Run.Failure != "the process exited with code 1 and gave no report" || changed.Task.NotDoneReason != "failed" {
		t.Fatalf("ended = %+v, changed = %+v", ended.Run, changed.Task)
	}
}

// TestARunThatReportsFailedIsDoneAndItsTaskIsNotDone proves the difference between an Outcome and a broken Worker.
func TestARunThatReportsFailedIsDoneAndItsTaskIsNotDone(t *testing.T) {
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\n---\n"})
	markdownSource, events, _ := runningWith(t, project, withStep("sleep 30"))
	started := waitFor(t, events, event.RunStarted, anyEvent)

	if err := markdownSource.UpdateRun(started.Run.ID, func(changed *run.Run) error {
		changed.State, changed.Outcome, changed.Ended = run.Done, run.OutcomeFailed, time.Now()
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	changed := waitFor(t, events, event.TaskChanged, taskIs("fix", task.NotDone))
	runs, _, err := markdownSource.ListRuns()
	if err != nil || runs[0].State != run.Done || changed.Task.NotDoneReason != "failed" {
		t.Fatalf("runs = %+v, %v, changed = %+v", runs, err, changed.Task)
	}
}

// TestAReportBeforeTheExitIsNotOverwrittenWithFailed proves that the loop does not write Failed over a report.
func TestAReportBeforeTheExitIsNotOverwrittenWithFailed(t *testing.T) {
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\n---\n"})
	// With a long interval, only the exit can make the pass that settles the Task.
	waitsForGo := withStep(`while [ ! -f "$ORKA_PROJECT/go" ]; do sleep 0.01; done`)
	waitsForGo.Interval = time.Hour
	markdownSource, events, _ := runningWith(t, project, waitsForGo)
	started := waitFor(t, events, event.RunStarted, anyEvent)

	if err := markdownSource.UpdateRun(started.Run.ID, func(changed *run.Run) error {
		changed.State, changed.Outcome, changed.Ended = run.Done, run.OutcomeDone, time.Now()
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, "go"), nil, 0o600); err != nil {
		t.Fatal(err)
	}

	waitFor(t, events, event.TaskChanged, taskIs("fix", task.Done))
}

// TestStoppingTheLoopStopsTheProcessAndFailsTheRun proves that a Ctrl-C leaves no Run Running.
func TestStoppingTheLoopStopsTheProcessAndFailsTheRun(t *testing.T) {
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\n---\n"})
	markdownSource, events, stop := runningWith(t, project, withStep("sleep 30"))
	waitFor(t, events, event.RunStarted, anyEvent)
	pid := savedPID(t, project, "fix/build-1")

	rest := stop()

	runs, _, err := markdownSource.ListRuns()
	if err != nil || len(runs) != 1 || runs[0].State != run.Failed || runs[0].Failure != "orka stopped while the Run was running" {
		t.Fatalf("runs = %+v, %v", runs, err)
	}
	if len(rest) == 0 || rest[len(rest)-1].Kind != event.RunEnded {
		t.Fatalf("Events while stopping = %+v", rest)
	}
	if syscall.Kill(-pid, 0) == nil {
		t.Fatal("the process group is still alive")
	}
}

// TestARunWithNoProcessFromAnEarlierCopyGetsANewRunOfItsStepAndItsTaskStaysInProgress proves that a crash before the
// start costs no Not Done, and does not send the Task back to its first Step.
func TestARunWithNoProcessFromAnEarlierCopyGetsANewRunOfItsStepAndItsTaskStaysInProgress(t *testing.T) {
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\nstate: in progress\n---\n"})
	testproject.WriteRunRecord(t, project, "fix", "build-1.md", "---\nversion: 1\nworker: script\nstate: running\nstarted: 2026-12-28T10:00:00Z\n---\n")
	_, events, _ := runningWith(t, project, withStep("sleep 30"))

	ended := waitFor(t, events, event.RunEnded, anyEvent)
	started := waitFor(t, events, event.RunStarted, anyEvent)

	if ended.Run.Failure != "orka stopped before the process started" || !ended.Run.OrkaStopped || started.Run.ID != "fix/build-2" {
		t.Fatalf("ended = %+v, started = %+v", ended.Run, started.Run)
	}
	for _, received := range collectFor(events, 10*testInterval) {
		if received.Kind == event.TaskChanged && received.Task.State != task.InProgress {
			t.Fatalf("the Task moved to %s", received.Task.State)
		}
	}
}

// TestARunningProcessFromAnEarlierCopyIsEndedAndItsStepStartsAgain proves that a restart does not leave the old Worker
// working, and gives the Step of the stopped Run a new Run.
func TestARunningProcessFromAnEarlierCopyIsEndedAndItsStepStartsAgain(t *testing.T) {
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\nstate: in progress\n---\n"})
	leftOver := exec.Command("sleep", "30")
	leftOver.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := leftOver.Start(); err != nil {
		t.Fatal(err)
	}
	exited := make(chan struct{})
	go func() {
		_ = leftOver.Wait()
		close(exited)
	}()
	testproject.WriteRunRecord(t, project, "fix", "build-1.md", "---\nversion: 1\nworker: script\nstate: running\nstarted: 2026-12-28T10:00:00Z\n---\n")
	if err := worker.SavePIDs(project, map[string]int{"fix/build-1": leftOver.Process.Pid}); err != nil {
		t.Fatal(err)
	}
	_, events, _ := runningWith(t, project, withStep("sleep 30"))

	ended := waitFor(t, events, event.RunEnded, anyEvent)
	started := waitFor(t, events, event.RunStarted, anyEvent)

	select {
	case <-exited:
	case <-time.After(10 * time.Second):
		t.Fatal("the process of the earlier copy is still alive")
	}
	if ended.Run.Failure != "orka stopped while the Run was running" || !ended.Run.OrkaStopped || started.Run.ID != "fix/build-2" {
		t.Fatalf("ended = %+v, started = %+v", ended.Run, started.Run)
	}
}

// TestARunThatEndedWhileOrkaWasStoppedIsSettledAtTheNextStart proves that the first pass settles a Run that ended while no loop ran.
func TestARunThatEndedWhileOrkaWasStoppedIsSettledAtTheNextStart(t *testing.T) {
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\nstate: in progress\n---\n"})
	testproject.WriteRunRecord(t, project, "fix", "build-1.md", "---\nversion: 1\nworker: script\nstate: done\noutcome: done\nstarted: 2026-12-28T10:00:00Z\n---\n")
	_, events, _ := runningWith(t, project, withStep("sleep 30"))

	waitFor(t, events, event.TaskChanged, taskIs("fix", task.Done))
}

// TestNoMoreThanTheMaximumOfRunsStartAtOnce proves that many Ready Tasks do not start a process each.
func TestNoMoreThanTheMaximumOfRunsStartAtOnce(t *testing.T) {
	files := map[string]string{}
	for index := range loop.MaxOpenRuns + 2 {
		files["t"+strconv.Itoa(index)+".md"] = "---\n---\n"
	}
	project := testproject.WithTasks(t, files)
	_, events, _ := runningWith(t, project, withStep("sleep 30"))
	for range loop.MaxOpenRuns {
		waitFor(t, events, event.RunStarted, anyEvent)
	}

	for _, received := range collectFor(events, 20*testInterval) {
		if received.Kind == event.RunStarted {
			t.Fatalf("a Run started beyond the maximum: %+v", received.Run)
		}
	}
}

// TestATaskWithARunRecordThatCannotBeReadGetsNoNewRun proves that orka does not start a second Run when it cannot be sure.
func TestATaskWithARunRecordThatCannotBeReadGetsNoNewRun(t *testing.T) {
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\n---\n"})
	testproject.WriteRunRecord(t, project, "fix", "build-1.md", "---\nversion: 2\n---\n")
	_, events, _ := runningWith(t, project, withStep("sleep 30"))

	waitFor(t, events, event.RunRecordNotRead, anyEvent)

	for _, received := range collectFor(events, 20*testInterval) {
		if received.Kind == event.RunStarted {
			t.Fatalf("a Run started: %+v", received.Run)
		}
	}
}

// TestAnInProgressTaskWithNoRunIsReportedOnce proves that a Task that nothing will move is not silent.
func TestAnInProgressTaskWithNoRunIsReportedOnce(t *testing.T) {
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\nstate: in progress\n---\n"})
	_, events, _ := runningWith(t, project, withStep("sleep 30"))

	noRun := waitFor(t, events, event.TaskHasNoRun, anyEvent)

	if noRun.Ref != "fix" {
		t.Fatalf("Event = %+v", noRun)
	}
	for _, received := range collectFor(events, 20*testInterval) {
		if received.Kind == event.TaskHasNoRun {
			t.Fatal("the Event came again")
		}
	}
}

// TestATaskThatOrkaCannotMoveGetsOneFailedRunNotOneEachPass proves that a failed start is not tried again until the Task changes.
func TestATaskThatOrkaCannotMoveGetsOneFailedRunNotOneEachPass(t *testing.T) {
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\nstate: >-\n  ready\n---\n"})
	_, events, _ := runningWith(t, project, withStep("sleep 30"))

	ended := waitFor(t, events, event.RunEnded, anyEvent)

	if !strings.HasPrefix(ended.Run.Failure, "orka could not start the Run: ") {
		t.Fatalf("ended = %+v", ended.Run)
	}
	for _, received := range collectFor(events, 20*testInterval) {
		if received.Kind == event.RunStarted || received.Kind == event.RunEnded {
			t.Fatalf("another Run: %+v", received)
		}
	}
}

// TestNoStepsMeansNoRuns proves that a project with no Steps only lists its Tasks.
func TestNoStepsMeansNoRuns(t *testing.T) {
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\n---\n"})
	_, events, stop := runningWith(t, project, settings.Settings{Interval: testInterval})
	waitFor(t, events, event.TaskFound, anyEvent)
	collectFor(events, 20*testInterval)

	stop()

	if _, err := os.Stat(filepath.Join(project, ".tasks", ".runs")); !os.IsNotExist(err) {
		t.Fatalf("a runs folder exists: %v", err)
	}
}

// savedPID returns the PID that the local PID file holds for the Run, and fails the test if it holds none.
func savedPID(t *testing.T, project, runID string) int {
	t.Helper()
	pids, err := worker.LoadPIDs(project)
	if err != nil || pids[runID] == 0 {
		t.Fatalf("pids = %v, %v", pids, err)
	}
	return pids[runID]
}

// TestAPidInAPushedRunRecordIsNeverSignalled proves that only the local PID file can make orka kill a process.
func TestAPidInAPushedRunRecordIsNeverSignalled(t *testing.T) {
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\nstate: in progress\n---\n"})
	victim := exec.Command("sleep", "30")
	victim.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := victim.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = victim.Process.Kill()
		_ = victim.Wait()
	})
	// A Running Run of this Task with no entry in the local PID file, as a teammate's commit could leave it.
	testproject.WriteRunRecord(t, project, "fix", "build-1.md", "---\nversion: 1\nworker: script\nstate: running\nstarted: 2026-12-28T10:00:00Z\n---\n")
	_, events, _ := runningWith(t, project, withStep("sleep 30"))

	ended := waitFor(t, events, event.RunEnded, anyEvent)

	if ended.Run.Failure != "orka stopped before the process started" || syscall.Kill(-victim.Process.Pid, 0) != nil {
		t.Fatalf("ended = %+v, victim alive = %v", ended.Run, syscall.Kill(-victim.Process.Pid, 0) == nil)
	}
}

// TestATaskWhoseStartFailedIsTriedAgainOnceItsFileIsFixed proves that the memory of a failed start ends when the file changes.
func TestATaskWhoseStartFailedIsTriedAgainOnceItsFileIsFixed(t *testing.T) {
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\nstate: >-\n  ready\n---\n"})
	_, events, _ := runningWith(t, project, withStep("sleep 30"))
	waitFor(t, events, event.RunEnded, anyEvent)

	testproject.WriteTask(t, project, "fix.md", "---\ntitle: Fix\nstate: ready\n---\n")

	if started := waitFor(t, events, event.RunStarted, anyEvent); started.Run.ID != "fix/build-2" {
		t.Fatalf("started = %+v", started.Run)
	}
}

// TestAProcessThatGoesOnAfterItsReportStillCountsTowardsTheMaximum proves that the maximum counts live processes, not only open Runs.
func TestAProcessThatGoesOnAfterItsReportStillCountsTowardsTheMaximum(t *testing.T) {
	files := map[string]string{}
	for index := range loop.MaxOpenRuns + 1 {
		files["t"+strconv.Itoa(index)+".md"] = "---\n---\n"
	}
	project := testproject.WithTasks(t, files)
	markdownSource, events, _ := runningWith(t, project, withStep("sleep 30"))
	for range loop.MaxOpenRuns {
		started := waitFor(t, events, event.RunStarted, anyEvent)
		if err := markdownSource.UpdateRun(started.Run.ID, func(changed *run.Run) error {
			changed.State, changed.Outcome, changed.Ended = run.Done, run.OutcomeDone, time.Now()
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}

	for _, received := range collectFor(events, 20*testInterval) {
		if received.Kind == event.RunStarted {
			t.Fatalf("a Run started while %d processes still run: %+v", loop.MaxOpenRuns, received.Run)
		}
	}
}

// TestIssueNumbersStartInNumberOrder proves that Task 5 starts before Task 10, as a person reads issue numbers.
func TestIssueNumbersStartInNumberOrder(t *testing.T) {
	project := testproject.WithTasks(t, map[string]string{"10.md": "---\n---\n", "5.md": "---\n---\n", "9.md": "---\n---\n"})
	_, events, _ := runningWith(t, project, withStep("sleep 30"))

	var order []string
	for range 3 {
		order = append(order, waitFor(t, events, event.RunStarted, anyEvent).Run.TaskID)
	}

	if strings.Join(order, ",") != "5,9,10" {
		t.Fatalf("order = %v", order)
	}
}

// TestAHighPriorityTaskStartsBeforeALowerNumberWithNoPriority proves that Priority comes before the Task number.
func TestAHighPriorityTaskStartsBeforeALowerNumberWithNoPriority(t *testing.T) {
	project := testproject.WithTasks(t, map[string]string{"5.md": "---\n---\n", "9.md": "---\npriority: high\n---\n"})
	_, events, _ := runningWith(t, project, withStep("sleep 30"))

	if first := waitFor(t, events, event.RunStarted, anyEvent); first.Run.TaskID != "9" {
		t.Fatalf("first started Task = %s, want 9", first.Run.TaskID)
	}
}

// TestAnOpenRunWithNoWorkerIsFailed proves finding C4: a Run Record that no process of this copy holds cannot keep a place.
func TestAnOpenRunWithNoWorkerIsFailed(t *testing.T) {
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\nstate: done\n---\n"})
	_, events, _ := runningWith(t, project, withStep("sleep 30"))
	waitFor(t, events, event.TaskFound, anyEvent)

	testproject.WriteRunRecord(t, project, "fix", "build-1.md", "---\nversion: 1\nworker: script\nstate: running\nstarted: 2026-12-28T10:00:00Z\n---\n")

	if ended := waitFor(t, events, event.RunEnded, anyEvent); ended.Run.Failure != "orka has no process or tab for this Run" {
		t.Fatalf("ended = %+v", ended.Run)
	}
}
