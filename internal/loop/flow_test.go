package loop_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/jasondilworth56/orka/internal/event"
	"github.com/jasondilworth56/orka/internal/loop"
	"github.com/jasondilworth56/orka/internal/markdown"
	"github.com/jasondilworth56/orka/internal/run"
	"github.com/jasondilworth56/orka/internal/settings"
	"github.com/jasondilworth56/orka/internal/source"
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

// TestThePullRequestStepStartsWhenTheStepsThatItNeedsAreDone proves that the pull request opens only after the work.
func TestThePullRequestStepStartsWhenTheStepsThatItNeedsAreDone(t *testing.T) {
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\n---\n"})
	loaded := withTwoSteps()
	loaded.Steps = append(loaded.Steps, settings.Step{Name: "pull-request", Kind: "pull-request", Worker: "script", Needs: []string{"build", "check"}})
	markdownSource, events, _ := runningWith(t, project, loaded)

	build := waitFor(t, events, event.RunStarted, anyEvent)
	report(t, markdownSource, build.Run.ID, run.OutcomeDone)
	check := waitFor(t, events, event.RunStarted, anyEvent)
	report(t, markdownSource, check.Run.ID, run.OutcomeDone)
	pullRequest := waitFor(t, events, event.RunStarted, anyEvent)

	if build.Run.ID != "fix/build-1" || check.Run.ID != "fix/check-1" || pullRequest.Run.ID != "fix/pull-request-1" {
		t.Fatalf("Runs = %s, %s, %s", build.Run.ID, check.Run.ID, pullRequest.Run.ID)
	}
}

// withABranchAndAJoin gives settings where review and docs both need build, and ship needs review and docs.
func withABranchAndAJoin() settings.Settings {
	return settings.Settings{
		Interval: testInterval,
		Workers:  map[string]settings.Worker{"script": {Kind: "program", Command: "sleep 30"}},
		Steps: []settings.Step{
			{Name: "build", Worker: "script"},
			{Name: "review", Worker: "script", Needs: []string{"build"}},
			{Name: "docs", Worker: "script", Needs: []string{"build"}},
			{Name: "ship", Worker: "script", Needs: []string{"review", "docs"}},
		},
	}
}

// TestTwoStepsThatNeedTheSameStepStartAtTheSameTime proves that a branch starts each of its Steps as a separate Run.
func TestTwoStepsThatNeedTheSameStepStartAtTheSameTime(t *testing.T) {
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\n---\n"})
	markdownSource, events, _ := runningWith(t, project, withABranchAndAJoin())
	build := waitFor(t, events, event.RunStarted, anyEvent)

	report(t, markdownSource, build.Run.ID, run.OutcomeDone)
	first := waitFor(t, events, event.RunStarted, anyEvent)
	second := waitFor(t, events, event.RunStarted, anyEvent)

	if first.Run.ID != "fix/review-1" || second.Run.ID != "fix/docs-1" {
		t.Fatalf("first = %s, second = %s", first.Run.ID, second.Run.ID)
	}
}

// TestAJoinStartsOnlyWhenEveryStepThatItNeedsIsDone proves that a Step that needs two Steps waits for the second one.
func TestAJoinStartsOnlyWhenEveryStepThatItNeedsIsDone(t *testing.T) {
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\n---\n"})
	markdownSource, events, _ := runningWith(t, project, withABranchAndAJoin())
	build := waitFor(t, events, event.RunStarted, anyEvent)
	report(t, markdownSource, build.Run.ID, run.OutcomeDone)
	review := waitFor(t, events, event.RunStarted, anyEvent)
	docs := waitFor(t, events, event.RunStarted, anyEvent)

	report(t, markdownSource, review.Run.ID, run.OutcomeDone)
	for _, received := range collectFor(events, 10*testInterval) {
		if received.Kind == event.RunStarted {
			t.Fatalf("a Run started before docs was Done: %+v", received.Run)
		}
	}
	report(t, markdownSource, docs.Run.ID, run.OutcomeDone)
	ship := waitFor(t, events, event.RunStarted, anyEvent)

	if ship.Run.ID != "fix/ship-1" {
		t.Fatalf("the join started %s", ship.Run.ID)
	}
}

// TestAFailedBranchMakesTheTaskNotDoneWhenTheOtherBranchEnds proves that orka waits for the open Run, then starts no join.
func TestAFailedBranchMakesTheTaskNotDoneWhenTheOtherBranchEnds(t *testing.T) {
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\n---\n"})
	markdownSource, events, _ := runningWith(t, project, withABranchAndAJoin())
	build := waitFor(t, events, event.RunStarted, anyEvent)
	report(t, markdownSource, build.Run.ID, run.OutcomeDone)
	review := waitFor(t, events, event.RunStarted, anyEvent)
	docs := waitFor(t, events, event.RunStarted, anyEvent)

	report(t, markdownSource, review.Run.ID, run.OutcomeFailed)
	for _, received := range collectFor(events, 10*testInterval) {
		if received.Kind == event.TaskChanged {
			t.Fatalf("the Task moved while docs still ran: %+v", received.Task)
		}
	}
	report(t, markdownSource, docs.Run.ID, run.OutcomeDone)

	waitFor(t, events, event.TaskChanged, taskIs("fix", task.NotDone))
	for _, received := range collectFor(events, 10*testInterval) {
		if received.Kind == event.RunStarted {
			t.Fatalf("a Run started after the failure: %+v", received.Run)
		}
	}
}

// TestAStepThatNeedsNothingAndFailedBeforeRunsAgainWhenTheTaskIsReadyAgain proves that the Runs before the latest Run of
// the first Step do not count, also for a second Step that needs nothing.
func TestAStepThatNeedsNothingAndFailedBeforeRunsAgainWhenTheTaskIsReadyAgain(t *testing.T) {
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\n---\n"})
	testproject.WriteRunRecord(t, project, "fix", "build-1.md",
		"---\nversion: 1\nworker: script\nstate: done\noutcome: done\nstarted: 2026-12-28T10:00:00Z\nended: 2026-12-28T10:01:00Z\n---\n")
	testproject.WriteRunRecord(t, project, "fix", "lint-1.md",
		"---\nversion: 1\nworker: script\nstate: done\noutcome: failed\nstarted: 2026-12-28T10:00:00Z\nended: 2026-12-28T10:01:00Z\n---\n")
	loaded := settings.Settings{
		Interval: testInterval,
		Workers:  map[string]settings.Worker{"script": {Kind: "program", Command: "sleep 30"}},
		Steps:    []settings.Step{{Name: "build", Worker: "script"}, {Name: "lint", Worker: "script"}},
	}
	_, events, _ := runningWith(t, project, loaded)

	first := waitFor(t, events, event.RunStarted, anyEvent)
	second := waitFor(t, events, event.RunStarted, anyEvent)

	if first.Run.ID != "fix/build-2" || second.Run.ID != "fix/lint-2" {
		t.Fatalf("first = %s, second = %s", first.Run.ID, second.Run.ID)
	}
}

// withTriage gives settings where build needs a triage Step. Each Worker sleeps until a report.
func withTriage() settings.Settings {
	return settings.Settings{
		Interval: testInterval,
		Workers:  map[string]settings.Worker{"script": {Kind: "program", Command: "sleep 30"}},
		Steps: []settings.Step{
			{Name: "build", Worker: "script", Needs: []string{"triage"}},
			{Name: "triage", Kind: "triage", Worker: "script"},
		},
	}
}

// notDoneBecause matches the TaskChanged Event that makes the Task Not Done with the reason.
func notDoneBecause(id, reason string) func(event.Event) bool {
	return func(received event.Event) bool {
		return received.Task.ID == id && received.Task.State == task.NotDone && received.Task.NotDoneReason == reason
	}
}

// TestANewTaskStartsWithItsTriageRun proves that triage comes first, wherever it is in the settings.
func TestANewTaskStartsWithItsTriageRun(t *testing.T) {
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\n---\n"})
	_, events, _ := runningWith(t, project, withTriage())

	first := waitFor(t, events, event.RunStarted, anyEvent)

	if first.Run.ID != "fix/triage-1" {
		t.Fatalf("the first Run is %s", first.Run.ID)
	}
}

// TestTheStepsThatNeedTriageStartWhenTriageIsDone proves that the Outcome done lets the Task go on.
func TestTheStepsThatNeedTriageStartWhenTriageIsDone(t *testing.T) {
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\n---\n"})
	markdownSource, events, _ := runningWith(t, project, withTriage())
	triage := waitFor(t, events, event.RunStarted, anyEvent)

	report(t, markdownSource, triage.Run.ID, run.OutcomeDone)
	build := waitFor(t, events, event.RunStarted, anyEvent)

	if build.Run.ID != "fix/build-1" {
		t.Fatalf("after triage, %s started", build.Run.ID)
	}
}

// TestATriageThatSplitsTheTaskMakesItNotDoneWithTheReasonSplit proves that a split Task goes no further.
func TestATriageThatSplitsTheTaskMakesItNotDoneWithTheReasonSplit(t *testing.T) {
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\n---\n"})
	markdownSource, events, _ := runningWith(t, project, withTriage())
	triage := waitFor(t, events, event.RunStarted, anyEvent)

	report(t, markdownSource, triage.Run.ID, run.OutcomeSplit)

	waitFor(t, events, event.TaskChanged, notDoneBecause("fix", "split"))
	for _, received := range collectFor(events, 10*testInterval) {
		if received.Kind == event.RunStarted {
			t.Fatalf("a Run started after the split: %+v", received.Run)
		}
	}
}

// TestATriageThatPuntsTheTaskMakesItNotDoneWithTheReasonPunted proves that a punted Task goes no further.
func TestATriageThatPuntsTheTaskMakesItNotDoneWithTheReasonPunted(t *testing.T) {
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\n---\n"})
	markdownSource, events, _ := runningWith(t, project, withTriage())
	triage := waitFor(t, events, event.RunStarted, anyEvent)

	report(t, markdownSource, triage.Run.ID, run.OutcomePunted)

	waitFor(t, events, event.TaskChanged, notDoneBecause("fix", "punted"))
}

// withBuildOutcomes gives withTwoSteps where build lists its own Outcomes: approved goes on and rejected stops.
func withBuildOutcomes() settings.Settings {
	loaded := withTwoSteps()
	loaded.Steps[1].Outcomes = settings.StepOutcomes{{Name: "approved", Rule: settings.RuleNext}, {Name: "rejected", Rule: settings.RuleStop}}
	return loaded
}

// TestAnOutcomeWithTheRuleNextStartsTheStepsThatNeedItsStep proves that the loop follows the rule and not the name done.
func TestAnOutcomeWithTheRuleNextStartsTheStepsThatNeedItsStep(t *testing.T) {
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\n---\n"})
	markdownSource, events, _ := runningWith(t, project, withBuildOutcomes())
	build := waitFor(t, events, event.RunStarted, anyEvent)

	report(t, markdownSource, build.Run.ID, "approved")
	check := waitFor(t, events, event.RunStarted, anyEvent)

	if check.Run.ID != "fix/check-1" {
		t.Fatalf("after approved, %s started", check.Run.ID)
	}
}

// TestAnOutcomeWithTheRuleStopMakesTheTaskNotDoneWithTheOutcomeAsItsReason proves that any stop Outcome is a Not Done Reason.
func TestAnOutcomeWithTheRuleStopMakesTheTaskNotDoneWithTheOutcomeAsItsReason(t *testing.T) {
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\n---\n"})
	markdownSource, events, _ := runningWith(t, project, withBuildOutcomes())
	build := waitFor(t, events, event.RunStarted, anyEvent)

	report(t, markdownSource, build.Run.ID, "rejected")

	waitFor(t, events, event.TaskChanged, notDoneBecause("fix", "rejected"))
	for _, received := range collectFor(events, 10*testInterval) {
		if received.Kind == event.RunStarted {
			t.Fatalf("a Run started after rejected: %+v", received.Run)
		}
	}
}

// untilReported is a Worker command that ends when its Run is Done. A loop makes more Runs than MaxOpenRuns, so a
// Worker that sleeps on after its report would fill every place.
const untilReported = `until grep -q '^state: done' ".tasks/.runs/$ORKA_RUN.md"; do sleep 0.02; done`

// withABackToRule gives settings where review and docs need build, and changes-needed on review goes back to build.
func withABackToRule() settings.Settings {
	loaded := withABranchAndAJoin()
	loaded.Workers["script"] = settings.Worker{Kind: "program", Command: untilReported}
	loaded.Steps[1].Outcomes = settings.StepOutcomes{
		{Name: "done", Rule: settings.RuleNext},
		{Name: "changes-needed", Rule: settings.RuleBack, BackTo: "build"},
	}
	return loaded
}

// runIs matches an Event of the Run with the ID.
func runIs(id string) func(event.Event) bool {
	return func(received event.Event) bool { return received.Run.ID == id }
}

// TestAReviewThatEndsWithChangesNeededStartsANewBuildRun proves that a back to Outcome runs its target Step again.
func TestAReviewThatEndsWithChangesNeededStartsANewBuildRun(t *testing.T) {
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\n---\n"})
	markdownSource, events, _ := runningWith(t, project, withABackToRule())
	report(t, markdownSource, waitFor(t, events, event.RunStarted, runIs("fix/build-1")).Run.ID, run.OutcomeDone)
	review := waitFor(t, events, event.RunStarted, runIs("fix/review-1"))
	report(t, markdownSource, waitFor(t, events, event.RunStarted, runIs("fix/docs-1")).Run.ID, run.OutcomeDone)

	report(t, markdownSource, review.Run.ID, "changes-needed")

	waitFor(t, events, event.RunStarted, runIs("fix/build-2"))
}

// TestEachStepAfterTheTargetRunsAgainWhenTheNewRunOfTheTargetIsDone proves that results on the old work do not count.
func TestEachStepAfterTheTargetRunsAgainWhenTheNewRunOfTheTargetIsDone(t *testing.T) {
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\n---\n"})
	markdownSource, events, _ := runningWith(t, project, withABackToRule())
	report(t, markdownSource, waitFor(t, events, event.RunStarted, runIs("fix/build-1")).Run.ID, run.OutcomeDone)
	review := waitFor(t, events, event.RunStarted, runIs("fix/review-1"))
	report(t, markdownSource, waitFor(t, events, event.RunStarted, runIs("fix/docs-1")).Run.ID, run.OutcomeDone)
	report(t, markdownSource, review.Run.ID, "changes-needed")

	report(t, markdownSource, waitFor(t, events, event.RunStarted, runIs("fix/build-2")).Run.ID, run.OutcomeDone)

	waitFor(t, events, event.RunStarted, runIs("fix/review-2"))
	waitFor(t, events, event.RunStarted, runIs("fix/docs-2"))
}

// TestAnOpenRunOfAStepAfterTheTargetIsStoppedAndFailed proves that orka stops a Run whose result would not count.
func TestAnOpenRunOfAStepAfterTheTargetIsStoppedAndFailed(t *testing.T) {
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\n---\n"})
	markdownSource, events, _ := runningWith(t, project, withABackToRule())
	report(t, markdownSource, waitFor(t, events, event.RunStarted, runIs("fix/build-1")).Run.ID, run.OutcomeDone)
	review := waitFor(t, events, event.RunStarted, runIs("fix/review-1"))
	waitFor(t, events, event.RunStarted, runIs("fix/docs-1"))

	report(t, markdownSource, review.Run.ID, "changes-needed")

	stopped := waitFor(t, events, event.RunEnded, runIs("fix/docs-1"))
	if stopped.Run.State != run.Failed || stopped.Run.Failure != "orka stopped the Run: Run fix/review-1 sent the Task back to build" {
		t.Fatalf("docs-1 = %+v", stopped.Run)
	}
}

// withAStepBesideTheTarget gives settings where build and docs need plan, review needs build, and changes-needed on
// review goes back to build.
func withAStepBesideTheTarget() settings.Settings {
	return settings.Settings{
		Interval: testInterval,
		Workers:  map[string]settings.Worker{"script": {Kind: "program", Command: untilReported}},
		Steps: []settings.Step{
			{Name: "plan", Worker: "script"},
			{Name: "build", Worker: "script", Needs: []string{"plan"}},
			{Name: "docs", Worker: "script", Needs: []string{"plan"}},
			{Name: "review", Worker: "script", Needs: []string{"build"}, Outcomes: settings.StepOutcomes{
				{Name: "done", Rule: settings.RuleNext},
				{Name: "changes-needed", Rule: settings.RuleBack, BackTo: "build"},
			}},
		},
	}
}

// TestAStepThatDoesNotNeedTheTargetKeepsItsOpenRunAndDoesNotRunAgain proves that a back to rule touches only the Steps after its target.
func TestAStepThatDoesNotNeedTheTargetKeepsItsOpenRunAndDoesNotRunAgain(t *testing.T) {
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\n---\n"})
	markdownSource, events, _ := runningWith(t, project, withAStepBesideTheTarget())
	report(t, markdownSource, waitFor(t, events, event.RunStarted, runIs("fix/plan-1")).Run.ID, run.OutcomeDone)
	report(t, markdownSource, waitFor(t, events, event.RunStarted, runIs("fix/build-1")).Run.ID, run.OutcomeDone)
	review := waitFor(t, events, event.RunStarted, runIs("fix/review-1"))

	report(t, markdownSource, review.Run.ID, "changes-needed")
	report(t, markdownSource, waitFor(t, events, event.RunStarted, runIs("fix/build-2")).Run.ID, run.OutcomeDone)
	waitFor(t, events, event.RunStarted, runIs("fix/review-2"))

	for _, received := range collectFor(events, 10*testInterval) {
		if received.Run.Step == "docs" && (received.Kind == event.RunEnded || received.Kind == event.RunStarted) {
			t.Fatalf("docs changed: %s %+v", received.Kind, received.Run)
		}
	}
}

// TestATaskStaysInProgressAfterABackToOutcome proves that the Run that sends the Task back gives no Not Done Reason.
func TestATaskStaysInProgressAfterABackToOutcome(t *testing.T) {
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\n---\n"})
	markdownSource, events, _ := runningWith(t, project, withABackToRule())
	report(t, markdownSource, waitFor(t, events, event.RunStarted, runIs("fix/build-1")).Run.ID, run.OutcomeDone)
	review := waitFor(t, events, event.RunStarted, runIs("fix/review-1"))
	report(t, markdownSource, waitFor(t, events, event.RunStarted, runIs("fix/docs-1")).Run.ID, run.OutcomeDone)

	report(t, markdownSource, review.Run.ID, "changes-needed")

	for _, received := range collectFor(events, 10*testInterval) {
		if received.Kind == event.TaskChanged && received.Task.State != task.InProgress {
			t.Fatalf("the Task moved after changes-needed: %+v", received.Task)
		}
	}
}

// sourceThatReportsDuringARead is a Markdown Source that runs a report once, during the next read of the Runs, as a slow
// GitHub read lets an agent report while a pass reads.
type sourceThatReportsDuringARead struct {
	*markdown.Source
	mutex  sync.Mutex
	report func()
}

// ListRuns runs the report that waits, if there is one, and then reads the Runs.
func (slow *sourceThatReportsDuringARead) ListRuns() ([]run.Run, []source.TaskError, error) {
	slow.mutex.Lock()
	waiting := slow.report
	slow.report = nil
	slow.mutex.Unlock()
	if waiting != nil {
		waiting()
	}
	return slow.Source.ListRuns()
}

// TestAStepStartsOnceWhenTheStepThatItNeedsEndsDuringAPass proves that a Run never starts before the Run that it needs ended.
func TestAStepStartsOnceWhenTheStepThatItNeedsEndsDuringAPass(t *testing.T) {
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\n---\n"})
	markdownSource, err := markdown.Open(project)
	if err != nil {
		t.Fatal(err)
	}
	slow := &sourceThatReportsDuringARead{Source: markdownSource}
	ctx, cancel := context.WithCancel(context.Background())
	events := make(chan event.Event)
	go loop.Run(ctx, slow, loop.Config{Settings: withTwoSteps(), ProjectFolder: project}, events)
	t.Cleanup(func() {
		cancel()
		for range events {
		}
	})
	first := waitFor(t, events, event.RunStarted, anyEvent)

	slow.mutex.Lock()
	slow.report = func() { report(t, markdownSource, first.Run.ID, run.OutcomeDone) }
	slow.mutex.Unlock()
	second := waitFor(t, events, event.RunStarted, anyEvent)

	for _, received := range collectFor(events, 20*testInterval) {
		if received.Kind == event.RunStarted {
			t.Fatalf("after %s, a second Run of the Step started: %s", second.Run.ID, received.Run.ID)
		}
	}
}

// withABackToRuleAtMaximum gives withABackToRule with the back to rule allowing max rounds, and an unblock Step.
func withABackToRuleAtMaximum(max int) settings.Settings {
	loaded := withABackToRule()
	loaded.Steps[1].Outcomes[1].Max = max
	loaded.Steps = append(loaded.Steps, settings.Step{Name: "unblock", Kind: "unblock", Worker: "script"})
	return loaded
}

// secondChangesNeeded runs two rounds of build, review and docs, and ends each round's review with changes needed.
// The review Run starts before the docs Run in each pass, so the helper waits for them in that order.
func secondChangesNeeded(t *testing.T, markdownSource *markdown.Source, events <-chan event.Event) {
	t.Helper()
	report(t, markdownSource, waitFor(t, events, event.RunStarted, runIs("fix/build-1")).Run.ID, run.OutcomeDone)
	reviewOne := waitFor(t, events, event.RunStarted, runIs("fix/review-1"))
	report(t, markdownSource, waitFor(t, events, event.RunStarted, runIs("fix/docs-1")).Run.ID, run.OutcomeDone)
	report(t, markdownSource, reviewOne.Run.ID, "changes-needed")
	report(t, markdownSource, waitFor(t, events, event.RunStarted, runIs("fix/build-2")).Run.ID, run.OutcomeDone)
	reviewTwo := waitFor(t, events, event.RunStarted, runIs("fix/review-2"))
	report(t, markdownSource, waitFor(t, events, event.RunStarted, runIs("fix/docs-2")).Run.ID, run.OutcomeDone)
	report(t, markdownSource, reviewTwo.Run.ID, "changes-needed")
}

// TestABackToRuleStartsItsTargetAgainWhileItIsUnderItsMaximum proves that a send within the maximum still starts the target.
func TestABackToRuleStartsItsTargetAgainWhileItIsUnderItsMaximum(t *testing.T) {
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\n---\n"})
	markdownSource, events, _ := runningWith(t, project, withABackToRuleAtMaximum(2))

	secondChangesNeeded(t, markdownSource, events)

	waitFor(t, events, event.RunStarted, runIs("fix/build-3"))
}

// TestTheLoopStartsNoBuildRunPastItsMaximum proves that a back to rule at its maximum starts no Run of its target.
func TestTheLoopStartsNoBuildRunPastItsMaximum(t *testing.T) {
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\n---\n"})
	markdownSource, events, _ := runningWith(t, project, withABackToRuleAtMaximum(1))

	secondChangesNeeded(t, markdownSource, events)

	for _, received := range collectFor(events, 10*testInterval) {
		if received.Kind == event.RunStarted && received.Run.Step == "build" {
			t.Fatalf("a build Run started past the maximum: %s", received.Run.ID)
		}
	}
}

// TestAtItsMaximumTheUnblockStepStarts proves that the loop at its maximum starts an unblock Run.
func TestAtItsMaximumTheUnblockStepStarts(t *testing.T) {
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\n---\n"})
	markdownSource, events, _ := runningWith(t, project, withABackToRuleAtMaximum(1))

	secondChangesNeeded(t, markdownSource, events)

	waitFor(t, events, event.RunStarted, runIs("fix/unblock-1"))
}

// TestTheTaskStaysInProgressAfterTheUnblockRunEnds proves that an unblock Run does not finish a Task that is at its maximum.
func TestTheTaskStaysInProgressAfterTheUnblockRunEnds(t *testing.T) {
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\n---\n"})
	markdownSource, events, _ := runningWith(t, project, withABackToRuleAtMaximum(1))
	secondChangesNeeded(t, markdownSource, events)
	report(t, markdownSource, waitFor(t, events, event.RunStarted, runIs("fix/unblock-1")).Run.ID, run.OutcomeDone)

	for _, received := range collectFor(events, 10*testInterval) {
		if received.Kind == event.TaskChanged && received.Task.State != task.InProgress {
			t.Fatalf("the Task moved while it waits for an unblock Run: %+v", received.Task)
		}
	}
}

// TestTheUnblockStepDoesNotStartWhileTheLoopIsUnderItsMaximum proves that only a loop at its maximum starts an unblock Run.
func TestTheUnblockStepDoesNotStartWhileTheLoopIsUnderItsMaximum(t *testing.T) {
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\n---\n"})
	markdownSource, events, _ := runningWith(t, project, withABackToRuleAtMaximum(2))

	secondChangesNeeded(t, markdownSource, events)

	for _, received := range collectFor(events, 10*testInterval) {
		if received.Kind == event.RunStarted && received.Run.Step == "unblock" {
			t.Fatalf("an unblock Run started under the maximum: %s", received.Run.ID)
		}
	}
}

// TestAtItsMaximumAHumanUnblockRunWaitsForAPerson proves that the Task waits on an unblock Run that a person does.
func TestAtItsMaximumAHumanUnblockRunWaitsForAPerson(t *testing.T) {
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\n---\n"})
	loaded := withABackToRuleAtMaximum(1)
	loaded.Workers["human"] = settings.Worker{Kind: "human"}
	loaded.Steps[len(loaded.Steps)-1].Worker = "human"
	markdownSource, events, _ := runningWith(t, project, loaded)

	secondChangesNeeded(t, markdownSource, events)

	if unblock := waitFor(t, events, event.RunStarted, runIs("fix/unblock-1")); unblock.Run.State != run.Waiting {
		t.Fatalf("the unblock Run is %s, want waiting", unblock.Run.State)
	}
}

// doneRunRecord is a Run Record of a Run that ended Done with the Outcome, from the start time to the end time.
func doneRunRecord(outcome, started, ended string) string {
	return "---\nversion: 1\nworker: script\nstate: done\noutcome: " + outcome + "\nstarted: 2026-12-28T" + started + "Z\nended: 2026-12-28T" + ended + "Z\n---\n"
}

// unblockRunRecords gives the Run Records of a Task that sent build back past its maximum, and whose unblock Run has the given record.
func unblockRunRecords(unblock string) map[string]string {
	return map[string]string{
		"build-1.md":   doneRunRecord("done", "10:00:00", "10:01:00"),
		"review-1.md":  doneRunRecord("changes-needed", "10:02:00", "10:03:00"),
		"docs-1.md":    doneRunRecord("done", "10:02:00", "10:03:00"),
		"build-2.md":   doneRunRecord("done", "10:04:00", "10:05:00"),
		"review-2.md":  doneRunRecord("changes-needed", "10:06:00", "10:07:00"),
		"docs-2.md":    doneRunRecord("done", "10:06:00", "10:07:00"),
		"unblock-1.md": unblock,
	}
}

// TestAStoppedUnblockRunGetsANewUnblockRun proves that a stop of orka during the unblock Run does not leave the Task
// In Progress with no Run.
func TestAStoppedUnblockRunGetsANewUnblockRun(t *testing.T) {
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\nstate: in progress\n---\n"})
	for name, content := range unblockRunRecords("---\nversion: 3\nworker: script\nstate: failed\norka_stopped: true\nfailure: orka stopped while the Run was running\n" +
		"started: 2026-12-28T10:08:00Z\nended: 2026-12-28T10:09:00Z\n---\n") {
		testproject.WriteRunRecord(t, project, "fix", name, content)
	}
	_, events, _ := runningWith(t, project, withABackToRuleAtMaximum(1))

	waitFor(t, events, event.RunStarted, runIs("fix/unblock-2"))
}

// TestAfterAPersonReopensATaskWithAFailedUnblockRunTheNextRoundStartsItsReviewAgain proves that a send past the maximum
// from before the reopen does not hold the Task, once the Task runs build again.
func TestAfterAPersonReopensATaskWithAFailedUnblockRunTheNextRoundStartsItsReviewAgain(t *testing.T) {
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\nstate: ready\n---\n"})
	for name, content := range unblockRunRecords("---\nversion: 1\nworker: script\nstate: failed\nstarted: 2026-12-28T10:08:00Z\nended: 2026-12-28T10:09:00Z\n---\n") {
		testproject.WriteRunRecord(t, project, "fix", name, content)
	}
	markdownSource, events, _ := runningWith(t, project, withABackToRuleAtMaximum(1))

	report(t, markdownSource, waitFor(t, events, event.RunStarted, runIs("fix/build-3")).Run.ID, run.OutcomeDone)

	waitFor(t, events, event.RunStarted, runIs("fix/review-3"))
}

// withTwoReviewersAtMaximum gives settings where review and security both need build and both send the Task back to it.
// Review allows one round, and security allows two.
func withTwoReviewersAtMaximum() settings.Settings {
	loaded := withABackToRuleAtMaximum(1)
	loaded.Steps = []settings.Step{
		loaded.Steps[0],
		{Name: "review", Worker: "script", Needs: []string{"build"}, Outcomes: loaded.Steps[1].Outcomes},
		{Name: "security", Worker: "script", Needs: []string{"build"}, Outcomes: settings.StepOutcomes{
			{Name: "done", Rule: settings.RuleNext},
			{Name: "changes-needed", Rule: settings.RuleBack, BackTo: "build", Max: 2},
		}},
		loaded.Steps[4],
	}
	return loaded
}

// TestASendInsideItsMaximumStartsNoBuildRunWhileAnotherSendIsPastItsMaximum proves that two reviewers cannot start build
// next to the unblock Run (ADR 0022).
func TestASendInsideItsMaximumStartsNoBuildRunWhileAnotherSendIsPastItsMaximum(t *testing.T) {
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\n---\n"})
	markdownSource, events, _ := runningWith(t, project, withTwoReviewersAtMaximum())
	report(t, markdownSource, waitFor(t, events, event.RunStarted, runIs("fix/build-1")).Run.ID, run.OutcomeDone)
	reviewOne := waitFor(t, events, event.RunStarted, runIs("fix/review-1"))
	securityOne := waitFor(t, events, event.RunStarted, runIs("fix/security-1"))
	report(t, markdownSource, securityOne.Run.ID, run.OutcomeDone)
	report(t, markdownSource, reviewOne.Run.ID, "changes-needed")
	report(t, markdownSource, waitFor(t, events, event.RunStarted, runIs("fix/build-2")).Run.ID, run.OutcomeDone)
	reviewTwo := waitFor(t, events, event.RunStarted, runIs("fix/review-2"))
	securityTwo := waitFor(t, events, event.RunStarted, runIs("fix/security-2"))
	report(t, markdownSource, reviewTwo.Run.ID, "changes-needed")
	waitFor(t, events, event.RunStarted, runIs("fix/unblock-1"))

	report(t, markdownSource, securityTwo.Run.ID, "changes-needed")

	for _, received := range collectFor(events, 10*testInterval) {
		if received.Kind == event.RunStarted && received.Run.Step == "build" {
			t.Fatalf("a build Run started next to the unblock Run: %s", received.Run.ID)
		}
	}
}
