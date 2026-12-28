package loop_test

import (
	"strconv"
	"testing"
	"time"

	"github.com/jasondilworth56/orka/internal/event"
	"github.com/jasondilworth56/orka/internal/loop"
	"github.com/jasondilworth56/orka/internal/run"
	"github.com/jasondilworth56/orka/internal/settings"
	"github.com/jasondilworth56/orka/internal/task"
	"github.com/jasondilworth56/orka/internal/testproject"
)

// withHumanStep gives settings with one merge Step that a Human Worker does.
func withHumanStep() settings.Settings {
	return settings.Settings{
		Interval: testInterval,
		Workers:  map[string]settings.Worker{"human": {Kind: "human"}},
		Steps:    []settings.Step{{Name: "merge", Worker: "human"}},
	}
}

// TestAHumanRunWaitsWithNoProcessUntilAPersonEndsIt proves that orka starts nothing for a Human Worker and does not fail its Run.
func TestAHumanRunWaitsWithNoProcessUntilAPersonEndsIt(t *testing.T) {
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\n---\n"})
	markdownSource, events, _ := runningWith(t, project, withHumanStep())

	started := waitFor(t, events, event.RunStarted, anyEvent)
	if started.Run.State != run.Waiting {
		t.Fatalf("started = %+v", started.Run)
	}
	for _, received := range collectFor(events, 10*testInterval) {
		if received.Kind == event.RunEnded {
			t.Fatalf("the human Run ended with no person: %+v", received.Run)
		}
	}
	err := markdownSource.UpdateRun(started.Run.ID, func(changed *run.Run) error {
		changed.State, changed.Outcome, changed.Ended = run.Done, run.OutcomeDone, time.Now()
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, events, event.TaskChanged, taskIs("fix", task.Done))
}

// TestAHumanRunFromAnEarlierCopyStillWaitsAfterARestart proves that a human Run goes on while orka is stopped.
func TestAHumanRunFromAnEarlierCopyStillWaitsAfterARestart(t *testing.T) {
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\nstate: in progress\n---\n"})
	testproject.WriteRunRecord(t, project, "fix", "merge-1.md", "---\nversion: 1\nworker: human\nstate: waiting\nstarted: 2026-12-28T10:00:00Z\n---\n")
	markdownSource, events, _ := runningWith(t, project, withHumanStep())

	waitFor(t, events, event.RunFound, anyEvent)
	for _, received := range collectFor(events, 10*testInterval) {
		if received.Kind == event.RunEnded || received.Kind == event.RunStarted {
			t.Fatalf("the restart changed the human Run: %s %+v", received.Kind, received.Run)
		}
	}
	runs, _, err := markdownSource.ListRuns()
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != 1 || runs[0].State != run.Waiting {
		t.Fatalf("runs = %+v", runs)
	}
}

// TestMoreHumanRunsWaitThanTheMaximumOfRuns proves that the maximum, which is for processes, does not hold back human Runs.
func TestMoreHumanRunsWaitThanTheMaximumOfRuns(t *testing.T) {
	files := map[string]string{}
	for index := range loop.MaxOpenRuns + 2 {
		files["t"+strconv.Itoa(index)+".md"] = "---\n---\n"
	}
	project := testproject.WithTasks(t, files)
	_, events, _ := runningWith(t, project, withHumanStep())

	for range loop.MaxOpenRuns + 2 {
		waitFor(t, events, event.RunStarted, anyEvent)
	}
}
