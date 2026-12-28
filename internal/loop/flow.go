package loop

import (
	"github.com/jasondilworth56/orka/internal/run"
	"github.com/jasondilworth56/orka/internal/settings"
	"github.com/jasondilworth56/orka/internal/task"
)

// stepsToStart gives the Steps that a Task starts now: the first Step for a Ready Task, or each Step of an In Progress
// Task whose needs are Done and that has no Run yet. A Task with a failed Step starts nothing.
func (loop *looper) stepsToStart(candidate task.Task, runs []run.Run) []settings.Step {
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
		if !progress.anyFailed() {
			return progress.startable(loop.config.Settings.Steps)
		}
	}
	return nil
}

// flow is where each Step of one Task is, from the Runs of this time through the Steps.
type flow struct {
	// ran holds each Step with a Run that counts: an open Run, or an ended one whose Outcome decides the Step.
	ran    map[string]bool
	done   map[string]bool
	failed map[string]bool
}

// readFlow finds the Run that counts for each Step. That is the latest Run of the Step, if it started after the Runs of
// its needs ended and not before the latest Run of the first Step. Older Runs belong to an earlier time through the Steps.
func readFlow(loaded settings.Settings, runs []run.Run) flow {
	latest := map[string]run.Run{}
	for _, candidate := range runs {
		if known, seen := latest[candidate.Step]; !seen || isLater(candidate, known) {
			latest[candidate.Step] = candidate
		}
	}
	first, _ := loaded.FirstStep()
	since := latest[first.Name].Started
	needsOf := make(map[string][]string, len(loaded.Steps))
	for _, step := range loaded.Steps {
		needsOf[step.Name] = step.Needs
	}

	progress := flow{ran: map[string]bool{}, done: map[string]bool{}, failed: map[string]bool{}}
	checked := map[string]bool{}
	// The settings check refuses a loop of needs, so this recursion ends.
	var check func(name string)
	check = func(name string) {
		if checked[name] {
			return
		}
		checked[name] = true
		stepRun, ran := latest[name]
		counts := ran && !stepRun.Started.Before(since)
		for _, need := range needsOf[name] {
			check(need)
			counts = counts && progress.done[need] && !stepRun.Started.Before(latest[need].Ended)
		}
		progress.ran[name] = counts
		progress.done[name] = counts && isDoneWithDone(stepRun)
		progress.failed[name] = counts && stepRun.State.Ended() && !isDoneWithDone(stepRun)
	}
	for _, step := range loaded.Steps {
		check(step.Name)
	}
	return progress
}

// startable gives each Step with no Run that counts and whose needs are all Done, in the order of the settings.
func (progress flow) startable(steps []settings.Step) []settings.Step {
	var found []settings.Step
	for _, step := range steps {
		if !progress.ran[step.Name] && progress.allDone(step.Needs) {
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

// anyFailed reports whether a Step ended with an Outcome other than done.
func (progress flow) anyFailed() bool {
	for _, failed := range progress.failed {
		if failed {
			return true
		}
	}
	return false
}

// isDoneWithDone reports whether the Run is Done with the Outcome done.
func isDoneWithDone(checked run.Run) bool {
	return checked.State == run.Done && checked.Outcome == run.OutcomeDone
}
