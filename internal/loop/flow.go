package loop

import (
	"github.com/jasondilworth56/orka/internal/run"
	"github.com/jasondilworth56/orka/internal/settings"
	"github.com/jasondilworth56/orka/internal/task"
)

// stepToStart gives the Step that a Task starts now: the first Step for a Ready Task, or the next Step for an
// In Progress Task whose latest Run is Done. It reports false when the Task has nothing to start.
func (loop *looper) stepToStart(candidate task.Task, runs []run.Run) (settings.Step, bool) {
	switch candidate.State {
	case task.Ready:
		if hasOpenRun(runs) {
			return settings.Step{}, false
		}
		return loop.config.Settings.FirstStep()
	case task.InProgress:
		latest, found := latestRun(runs)
		if !found || !isDoneWithDone(latest) {
			return settings.Step{}, false
		}
		return nextStep(loop.config.Settings.Steps, runs)
	}
	return settings.Step{}, false
}

// nextStep gives the first Step that is not Done and whose needs are all Done, or false when every Step is Done.
func nextStep(steps []settings.Step, runs []run.Run) (settings.Step, bool) {
	done := doneSteps(steps, runs)
	for _, step := range steps {
		if !done[step.Name] && allDone(step.Needs, done) {
			return step, true
		}
	}
	return settings.Step{}, false
}

// allDone reports whether each named Step is Done.
func allDone(names []string, done map[string]bool) bool {
	for _, name := range names {
		if !done[name] {
			return false
		}
	}
	return true
}

// doneSteps gives each Step whose latest Run is Done with the Outcome done, whose needs are Done, and whose Run started
// after the Runs of its needs ended. When a needed Step runs again, the Steps after it are no longer Done.
func doneSteps(steps []settings.Step, runs []run.Run) map[string]bool {
	latest := map[string]run.Run{}
	for _, candidate := range runs {
		if known, seen := latest[candidate.Step]; !seen || isLater(candidate, known) {
			latest[candidate.Step] = candidate
		}
	}
	needsOf := make(map[string][]string, len(steps))
	for _, step := range steps {
		needsOf[step.Name] = step.Needs
	}

	done := map[string]bool{}
	checked := map[string]bool{}
	// The settings check refuses a loop of needs, so this recursion ends.
	var isDone func(name string) bool
	isDone = func(name string) bool {
		if checked[name] {
			return done[name]
		}
		checked[name] = true
		stepRun, ran := latest[name]
		result := ran && isDoneWithDone(stepRun)
		for _, need := range needsOf[name] {
			result = result && isDone(need) && !stepRun.Started.Before(latest[need].Ended)
		}
		done[name] = result
		return result
	}
	for _, step := range steps {
		isDone(step.Name)
	}
	return done
}

// isDoneWithDone reports whether the Run is Done with the Outcome done.
func isDoneWithDone(checked run.Run) bool {
	return checked.State == run.Done && checked.Outcome == run.OutcomeDone
}
