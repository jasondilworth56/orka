package loop

import (
	"time"

	"github.com/jasondilworth56/orka/internal/prompt"
	"github.com/jasondilworth56/orka/internal/run"
	"github.com/jasondilworth56/orka/internal/settings"
	"github.com/jasondilworth56/orka/internal/task"
)

// stepsToStart gives the Steps that a Task starts now: the first Step for a Ready Task, or each Step of an In Progress
// Task whose needs are Done and that has no Run yet. A Task with a stopped Step or an open rebase Run starts nothing.
func (loop *looper) stepsToStart(candidate task.Task, runs []run.Run) []settings.Step {
	if loop.hasOpenRebaseRun(runs) {
		return nil
	}
	switch candidate.State {
	case task.Ready:
		if hasOpenRun(runs) {
			return nil
		}
		if first, found := loop.config.Settings.FirstStep(); found {
			return []settings.Step{first}
		}
	case task.InProgress:
		progress := readFlow(loop.config.Settings, runs)
		if progress.notDoneReason(loop.config.Settings.Steps) == "" {
			return progress.startable(loop.config.Settings.Steps)
		}
	}
	return nil
}

// flow is where each Step of one Task is, from the Runs of this time through the Steps.
type flow struct {
	// counted holds the ID of the Run that counts for each Step: an open Run, or an ended one whose Outcome decides the Step.
	counted map[string]string
	done    map[string]bool
	// stopped holds the Not Done Reason of each Step whose Run that counts ended and does not go on.
	stopped map[string]string
}

// readFlow finds the Run that counts for each Step. That is the latest Run of the Step, if it started after the Runs of
// its needs ended, not before the latest Run of the first Step, and not before a Run sent the Task back to the Step.
// Older Runs belong to an earlier time through the Steps.
func readFlow(loaded settings.Settings, runs []run.Run) flow {
	latest := map[string]run.Run{}
	backAt := map[string]time.Time{}
	for _, candidate := range runs {
		if known, seen := latest[candidate.Step]; !seen || isLater(candidate, known) {
			latest[candidate.Step] = candidate
		}
		if target, isBack := loaded.BackToTarget(candidate.Step, candidate.Outcome); isBack && candidate.State == run.Done && candidate.Ended.After(backAt[target]) {
			backAt[target] = candidate.Ended
		}
	}
	first, _ := loaded.FirstStep()
	since := latest[first.Name].Started
	needsOf := make(map[string][]string, len(loaded.Steps))
	for _, step := range loaded.Steps {
		needsOf[step.Name] = step.Needs
	}

	progress := flow{counted: map[string]string{}, done: map[string]bool{}, stopped: map[string]string{}}
	checked := map[string]bool{}
	// The settings check refuses a loop of needs, so this recursion ends.
	var check func(name string)
	check = func(name string) {
		if checked[name] {
			return
		}
		checked[name] = true
		stepRun, ran := latest[name]
		counts := ran && !stepRun.Started.Before(since) && !stepRun.Started.Before(backAt[name])
		for _, need := range needsOf[name] {
			check(need)
			counts = counts && progress.done[need] && !stepRun.Started.Before(latest[need].Ended)
		}
		if counts {
			progress.counted[name] = stepRun.ID
		}
		progress.done[name] = counts && goesOn(loaded, stepRun)
		if counts && stepRun.State.Ended() && !progress.done[name] {
			progress.stopped[name] = stopReason(stepRun)
		}
	}
	for _, step := range loaded.Steps {
		check(step.Name)
	}
	return progress
}

// startable gives each Step with no Run that counts and whose needs are all Done, in the order of the settings.
// The rebase Step is not one of them, because only a conflict starts it.
func (progress flow) startable(steps []settings.Step) []settings.Step {
	var found []settings.Step
	for _, step := range steps {
		if step.Kind != prompt.Rebase && progress.counted[step.Name] == "" && progress.allDone(step.Needs) {
			found = append(found, step)
		}
	}
	return found
}

// allDone reports whether each named Step is Done.
func (progress flow) allDone(names []string) bool {
	for _, name := range names {
		if !progress.done[name] {
			return false
		}
	}
	return true
}

// notDoneReason gives the Not Done Reason of the first stopped Step in the order of the settings, or "" if no Step stopped.
func (progress flow) notDoneReason(steps []settings.Step) string {
	for _, step := range steps {
		if reason := progress.stopped[step.Name]; reason != "" {
			return reason
		}
	}
	return ""
}

// stopReason gives the Not Done Reason that an ended Run gives its Task: the Outcome of a Done Run, or else failed.
func stopReason(ended run.Run) string {
	if ended.State == run.Done && ended.Outcome != "" {
		return string(ended.Outcome)
	}
	return "failed"
}

// goesOn reports whether the Run is Done with an Outcome whose rule lets the Steps that need its Step start.
func goesOn(loaded settings.Settings, checked run.Run) bool {
	return checked.State == run.Done && loaded.OutcomeRule(checked.Step, checked.Outcome) == settings.RuleNext
}
