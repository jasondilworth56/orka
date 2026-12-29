package loop_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jasondilworth56/orka/internal/event"
	"github.com/jasondilworth56/orka/internal/run"
	"github.com/jasondilworth56/orka/internal/settings"
	"github.com/jasondilworth56/orka/internal/task"
	"github.com/jasondilworth56/orka/internal/testproject"
)

const triageLabel = "orka:triage"

// label gives a pointer to the text, as a Step takes its label condition.
func label(text string) *string { return &text }

// withALabelledStep gives settings where the triage Step runs only for a Task with the triage label, and build needs it.
func withALabelledStep() settings.Settings {
	return settings.Settings{
		Interval: testInterval,
		Workers:  map[string]settings.Worker{"script": {Kind: "program", Command: "sleep 30"}},
		Steps: []settings.Step{
			{Name: "triage", Worker: "script", OnlyWithLabel: label(triageLabel)},
			{Name: "build", Worker: "script", Needs: []string{"triage"}},
		},
	}
}

// addLabelToTaskFile rewrites the Task file of fix so that its Task has the triage label.
func addLabelToTaskFile(t *testing.T, project string) {
	t.Helper()
	content := "---\ntitle: Fix\nlabels: [" + triageLabel + "]\n---\n"
	if err := os.WriteFile(filepath.Join(project, ".tasks", "fix.md"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestAStepWithALabelConditionRunsForATaskThatHasTheLabel proves that a Task with the label gets a real Run of the Step.
func TestAStepWithALabelConditionRunsForATaskThatHasTheLabel(t *testing.T) {
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\nlabels: [Orka:Triage]\n---\n"})
	_, events, _ := runningWith(t, project, withALabelledStep())

	started := waitFor(t, events, event.RunStarted, anyEvent)

	if started.Run.ID != "fix/triage-1" {
		t.Fatalf("first Run = %s, want fix/triage-1", started.Run.ID)
	}
}

// TestAStepSkippedForATaskWithoutTheLabelWritesASkippedRunAndTheNextStepStarts proves that the Steps that need a skipped Step start.
func TestAStepSkippedForATaskWithoutTheLabelWritesASkippedRunAndTheNextStepStarts(t *testing.T) {
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\n---\n"})
	_, events, _ := runningWith(t, project, withALabelledStep())

	skipped := waitFor(t, events, event.StepSkipped, anyEvent)
	started := waitFor(t, events, event.RunStarted, anyEvent)

	if skipped.Run.ID != "fix/triage-1" || skipped.Run.State != run.Done || skipped.Run.Outcome != run.OutcomeSkipped {
		t.Fatalf("skipped Run = %+v", skipped.Run)
	}
	if started.Run.ID != "fix/build-1" {
		t.Fatalf("first started Run = %s, want fix/build-1", started.Run.ID)
	}
}

// TestASkippedFirstStepMovesAReadyTaskToInProgress proves that the Task shows work, though the first Step ran no Worker.
func TestASkippedFirstStepMovesAReadyTaskToInProgress(t *testing.T) {
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\n---\n"})
	_, events, _ := runningWith(t, project, withALabelledStep())

	waitFor(t, events, event.TaskChanged, taskIs("fix", task.InProgress))
}

// TestATaskWhoseEveryStepIsSkippedIsDone proves that skipped Steps let a Task finish.
func TestATaskWhoseEveryStepIsSkippedIsDone(t *testing.T) {
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\n---\n"})
	loaded := withALabelledStep()
	loaded.Steps = loaded.Steps[:1]
	_, events, _ := runningWith(t, project, loaded)

	waitFor(t, events, event.TaskChanged, taskIs("fix", task.Done))
}

// TestASkippedStepDoesNotRunWhenAPersonAddsTheLabelLater proves that orka reads the label once, when the Step would start.
func TestASkippedStepDoesNotRunWhenAPersonAddsTheLabelLater(t *testing.T) {
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\n---\n"})
	_, events, _ := runningWith(t, project, withALabelledStep())
	waitFor(t, events, event.RunStarted, runIs("fix/build-1"))

	addLabelToTaskFile(t, project)

	for _, received := range collectFor(events, 20*testInterval) {
		if received.Kind == event.RunStarted && received.Run.Step == "triage" {
			t.Fatalf("the skipped Step started: %+v", received.Run)
		}
	}
}

// TestABackToRuleReadsTheLabelAgainForTheNewTimeThroughTheSteps proves that a skipped Step can run on a later time through the Steps.
func TestABackToRuleReadsTheLabelAgainForTheNewTimeThroughTheSteps(t *testing.T) {
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\n---\n"})
	loaded := withALabelledStep()
	loaded.Workers["script"] = settings.Worker{Kind: "program", Command: untilReported}
	loaded.Steps[1].Outcomes = settings.StepOutcomes{
		{Name: "done", Rule: settings.RuleNext},
		{Name: "changes-needed", Rule: settings.RuleBack, BackTo: "triage"},
	}
	markdownSource, events, _ := runningWith(t, project, loaded)
	build := waitFor(t, events, event.RunStarted, runIs("fix/build-1"))
	addLabelToTaskFile(t, project)

	report(t, markdownSource, build.Run.ID, "changes-needed")

	waitFor(t, events, event.RunStarted, runIs("fix/triage-2"))
}

// TestASkippedStepUsesNoPlaceOfTheAgentRunMaximum proves that a Task can skip a Step while every agent place is full.
func TestASkippedStepUsesNoPlaceOfTheAgentRunMaximum(t *testing.T) {
	testproject.FakeRex(t)
	project := testproject.WithTasks(t, map[string]string{
		"a.md": "---\nlabels: [go]\n---\n",
		"b.md": "---\n---\n",
	})
	loaded, maximum := withAgent(true), 1
	loaded.MaxAgentRuns = &maximum
	loaded.Steps[0].OnlyWithLabel = label("go")
	_, events := runningAgents(t, project, loaded, "sleep 30")
	waitFor(t, events, event.RunStarted, runIs("a/build-1"))

	waitFor(t, events, event.StepSkipped, runIs("b/build-1"))
}

// withANeedThatEndsInTheFuture gives a project with an In Progress Task whose build Run ended an hour after this clock,
// as clock skew between copies of orka or a hand edit can leave it, and settings where review needs build and a label.
func withANeedThatEndsInTheFuture(t *testing.T) (string, settings.Settings) {
	t.Helper()
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\nstate: in progress\n---\n"})
	started, ended := time.Now().UTC().Format(time.RFC3339), time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	testproject.WriteRunRecord(t, project, "fix", "build-1.md",
		"---\nversion: 1\nworker: script\nstate: done\noutcome: done\nstarted: "+started+"\nended: "+ended+"\n---\n")
	loaded := settings.Settings{
		Interval: testInterval,
		Workers:  map[string]settings.Worker{"script": {Kind: "program", Command: "sleep 30"}},
		Steps: []settings.Step{
			{Name: "build", Worker: "script"},
			{Name: "review", Worker: "script", Needs: []string{"build"}, OnlyWithLabel: label(triageLabel)},
		},
	}
	return project, loaded
}

// TestASkipAfterANeedThatEndsInTheFutureIsWrittenOnce proves that clock skew does not make orka skip a Step on each pass.
func TestASkipAfterANeedThatEndsInTheFutureIsWrittenOnce(t *testing.T) {
	project, loaded := withANeedThatEndsInTheFuture(t)
	_, events, _ := runningWith(t, project, loaded)

	skips := 0
	for _, received := range collectFor(events, 20*testInterval) {
		if received.Kind == event.StepSkipped {
			skips++
		}
	}

	if skips != 1 {
		t.Fatalf("orka skipped the review Step %d times, want 1", skips)
	}
	if _, err := os.Stat(filepath.Join(project, ".tasks", ".runs", "fix", "review-2.md")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a second skipped Run Record exists: %v", err)
	}
}

// TestASkipAfterANeedThatEndsInTheFutureLetsTheTaskGoOn proves that the skipped Run counts though its need ends later than this clock.
func TestASkipAfterANeedThatEndsInTheFutureLetsTheTaskGoOn(t *testing.T) {
	project, loaded := withANeedThatEndsInTheFuture(t)
	_, events, _ := runningWith(t, project, loaded)

	waitFor(t, events, event.TaskChanged, taskIs("fix", task.Done))
}

// TestAStepSkippedAfterANeedThatEndsInTheFutureGetsNoRealRun proves that orka does not start a Worker for a Step that the Task's labels skip.
func TestAStepSkippedAfterANeedThatEndsInTheFutureGetsNoRealRun(t *testing.T) {
	project, loaded := withANeedThatEndsInTheFuture(t)
	_, events, _ := runningWith(t, project, loaded)

	for _, received := range collectFor(events, 20*testInterval) {
		if received.Kind == event.RunStarted && received.Run.Step == "review" {
			t.Fatalf("the Step that the Task skips started: %+v", received.Run)
		}
	}
}

// TestASkipWritesNoRunRecordWhenTheTaskCannotMoveToInProgress proves that a Ready Task keeps no skipped Run that does not count.
func TestASkipWritesNoRunRecordWhenTheTaskCannotMoveToInProgress(t *testing.T) {
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\n---\n"})
	tasksFolder, runsFolder := filepath.Join(project, ".tasks"), filepath.Join(project, ".tasks", ".runs")
	if err := os.MkdirAll(runsFolder, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(tasksFolder, 0o500); err != nil { //nolint:gosec // The Task file cannot be written, but the folder stays readable.
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(tasksFolder, 0o750) }) //nolint:gosec // t.TempDir must remove the folder.
	_, events, _ := runningWith(t, project, withALabelledStep())

	waitFor(t, events, event.SourceNotWritten, anyEvent)

	if _, err := os.Stat(filepath.Join(runsFolder, "fix", "triage-1.md")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a skipped Run Record exists for a Task that stayed Ready: %v", err)
	}
}

// TestASkipIgnoresARunOfAnotherStepThatEndsInTheFuture proves that the Step after a skipped Step starts once when a Run of an unrelated Step ends later than this clock.
func TestASkipIgnoresARunOfAnotherStepThatEndsInTheFuture(t *testing.T) {
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\nstate: in progress\n---\n"})
	past, now, future := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339), time.Now().UTC().Format(time.RFC3339), time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	testproject.WriteRunRecord(t, project, "fix", "build-1.md",
		"---\nversion: 1\nworker: script\nstate: done\noutcome: done\nstarted: "+past+"\nended: "+now+"\n---\n")
	testproject.WriteRunRecord(t, project, "fix", "docs-1.md",
		"---\nversion: 1\nworker: script\nstate: done\noutcome: done\nstarted: "+now+"\nended: "+future+"\n---\n")
	loaded := settings.Settings{
		Interval: testInterval,
		Workers:  map[string]settings.Worker{"script": {Kind: "program", Command: "sleep 30"}},
		Steps: []settings.Step{
			{Name: "build", Worker: "script"},
			{Name: "docs", Worker: "script", Needs: []string{"build"}},
			{Name: "review", Worker: "script", Needs: []string{"build"}, OnlyWithLabel: label(triageLabel)},
			{Name: "pr", Worker: "script", Needs: []string{"review"}},
		},
	}
	_, events, _ := runningWith(t, project, loaded)

	starts := 0
	for _, received := range collectFor(events, 20*testInterval) {
		if received.Kind == event.RunStarted && received.Run.Step == "pr" {
			starts++
		}
	}

	if starts != 1 {
		t.Fatalf("orka started the pr Step %d times, want 1", starts)
	}
}
