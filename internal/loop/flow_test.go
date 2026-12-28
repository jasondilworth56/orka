package loop_test

import (
	"testing"
	"time"

	"github.com/jasondilworth56/orka/internal/event"
	"github.com/jasondilworth56/orka/internal/markdown"
	"github.com/jasondilworth56/orka/internal/run"
	"github.com/jasondilworth56/orka/internal/settings"
	"github.com/jasondilworth56/orka/internal/task"
	"github.com/jasondilworth56/orka/internal/testproject"
)

// withTwoSteps gives settings with a build Step and a check Step that needs it. Each Worker sleeps until a report.
func withTwoSteps() settings.Settings {
	return settings.Settings{
		Interval: testInterval,
		Workers:  map[string]settings.Worker{"script": {Kind: "program", Command: "sleep 30"}},
		Steps: []settings.Step{
			{Name: "check", Worker: "script", Needs: []string{"build"}},
			{Name: "build", Worker: "script"},
		},
	}
}

// report ends the Run with the Outcome, as orka report does.
func report(t *testing.T, markdownSource *markdown.Source, id string, outcome run.Outcome) {
	t.Helper()
	if err := markdownSource.UpdateRun(id, func(changed *run.Run) error {
		changed.State, changed.Outcome, changed.Ended = run.Done, outcome, time.Now()
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// TestATaskGoesThroughTwoStepsInTheOrderOfTheirNeeds proves that a Step starts only when the Step that it needs is Done.
func TestATaskGoesThroughTwoStepsInTheOrderOfTheirNeeds(t *testing.T) {
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\n---\n"})
	markdownSource, events, _ := runningWith(t, project, withTwoSteps())

	first := waitFor(t, events, event.RunStarted, anyEvent)
	report(t, markdownSource, first.Run.ID, run.OutcomeDone)
	second := waitFor(t, events, event.RunStarted, anyEvent)
	report(t, markdownSource, second.Run.ID, run.OutcomeDone)
	waitFor(t, events, event.TaskChanged, taskIs("fix", task.Done))

	if first.Run.ID != "fix/build-1" || second.Run.ID != "fix/check-1" {
		t.Fatalf("first = %s, second = %s", first.Run.ID, second.Run.ID)
	}
}

// TestATaskStaysInProgressBetweenTwoSteps proves that the end of the first Step does not end the Task.
func TestATaskStaysInProgressBetweenTwoSteps(t *testing.T) {
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\n---\n"})
	markdownSource, events, _ := runningWith(t, project, withTwoSteps())
	first := waitFor(t, events, event.RunStarted, anyEvent)

	report(t, markdownSource, first.Run.ID, run.OutcomeDone)

	for _, received := range collectFor(events, 10*testInterval) {
		if received.Kind == event.TaskChanged && received.Task.State != task.InProgress {
			t.Fatalf("the Task moved between the Steps: %+v", received.Task)
		}
	}
}

// TestAFailedFirstStepStartsNoSecondStep proves that a Step whose need failed never starts, and the Task is Not Done.
func TestAFailedFirstStepStartsNoSecondStep(t *testing.T) {
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\n---\n"})
	markdownSource, events, _ := runningWith(t, project, withTwoSteps())
	first := waitFor(t, events, event.RunStarted, anyEvent)

	report(t, markdownSource, first.Run.ID, run.OutcomeFailed)

	waitFor(t, events, event.TaskChanged, taskIs("fix", task.NotDone))
	for _, received := range collectFor(events, 10*testInterval) {
		if received.Kind == event.RunStarted {
			t.Fatalf("a Run started after the failure: %+v", received.Run)
		}
	}
}

// TestAReadyTaskThatRanBeforeGoesThroughEveryStepAgain proves that the Runs of an earlier time through the Steps do not count.
func TestAReadyTaskThatRanBeforeGoesThroughEveryStepAgain(t *testing.T) {
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\n---\n"})
	testproject.WriteRunRecord(t, project, "fix", "build-1.md",
		"---\nversion: 1\nworker: script\nstate: done\noutcome: done\nstarted: 2026-12-28T10:00:00Z\nended: 2026-12-28T10:01:00Z\n---\n")
	testproject.WriteRunRecord(t, project, "fix", "check-1.md",
		"---\nversion: 1\nworker: script\nstate: done\noutcome: done\nstarted: 2026-12-28T10:02:00Z\nended: 2026-12-28T10:03:00Z\n---\n")
	markdownSource, events, _ := runningWith(t, project, withTwoSteps())

	first := waitFor(t, events, event.RunStarted, anyEvent)
	report(t, markdownSource, first.Run.ID, run.OutcomeDone)
	second := waitFor(t, events, event.RunStarted, anyEvent)

	if first.Run.ID != "fix/build-2" || second.Run.ID != "fix/check-2" {
		t.Fatalf("first = %s, second = %s", first.Run.ID, second.Run.ID)
	}
}
