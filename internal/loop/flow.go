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
			if progress.atMaximum {
				return progress.unblockToStart
			}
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
	// atMaximum is true when a Run that counts sent the Task back past the maximum of its rule. The loop then starts
	// no Run of a loop, even for a send that is inside its own maximum, and the Task waits for an unblock Run.
	atMaximum bool
	// unblockToStart is the unblock Step, if no Run of it has started since the first Run that sent the Task past its maximum.
	unblockToStart []settings.Step
}

// readFlow finds the Run that counts for each Step. That is the latest Run of the Step, if it started after the Runs of
// its needs ended, not before the latest Run of the first Step, and not before a Run sent the Task back to the Step.
// Older Runs belong to an earlier time through the Steps. A Run that orka stopped is never the latest Run of its Step
// (ADR 0050), so the Step gets a new Run.
func readFlow(loaded settings.Settings, runs []run.Run) flow {
	latest := map[string]run.Run{}
	// latestAny is latest with the Runs that orka stopped too. Only the first Step uses it, for since.
	latestAny := map[string]run.Run{}
	backAt := map[string]time.Time{}
	refused := map[string]bool{}
	var refusedSenders []run.Run
	for _, candidate := range runs {
		if known, seen := latestAny[candidate.Step]; !seen || isLater(candidate, known) {
			latestAny[candidate.Step] = candidate
		}
		if known, seen := latest[candidate.Step]; !candidate.OrkaStopped && (!seen || isLater(candidate, known)) {
			latest[candidate.Step] = candidate
		}
		target, isBack := loaded.BackToTarget(candidate.Step, candidate.Outcome)
		if !isBack || candidate.State != run.Done {
			continue
		}
		if sendsPastMaximum(loaded, runs, candidate) {
			refused[candidate.ID] = true
			refusedSenders = append(refusedSenders, candidate)
		} else if candidate.Ended.After(backAt[target]) {
			backAt[target] = candidate.Ended
		}
	}
	first, _ := loaded.FirstStep()
	since := latestAny[first.Name].Started
	needsOf := make(map[string][]string, len(loaded.Steps))
	for _, step := range loaded.Steps {
		needsOf[step.Name] = step.Needs
	}

	progress := flow{counted: map[string]string{}, done: map[string]bool{}, stopped: map[string]string{}}
	if sentAt, found := firstSendThatCounts(refusedSenders, since); found {
		progress.atMaximum = true
		progress.unblockToStart = unblockStepDue(loaded, runs, sentAt)
	}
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
		if counts && stepRun.State.Ended() && !progress.done[name] && !refused[stepRun.ID] {
			progress.stopped[name] = stopReason(stepRun)
		}
	}
	for _, step := range loaded.Steps {
		check(step.Name)
	}
	return progress
}

// startable gives each Step with no Run that counts and whose needs are all Done, in the order of the settings.
// The rebase and unblock Steps are not among them, because only a conflict or a maximum starts them.
func (progress flow) startable(steps []settings.Step) []settings.Step {
	var found []settings.Step
	for _, step := range steps {
		if step.Kind != prompt.Rebase && step.Kind != prompt.Unblock && progress.counted[step.Name] == "" && progress.allDone(step.Needs) {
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

// sendsPastMaximum reports whether the sender is more Done sends of its back to Outcome than its rule allows.
// Such a send starts no Run of its target.
func sendsPastMaximum(loaded settings.Settings, runs []run.Run, sender run.Run) bool {
	sends := 0
	for _, other := range runs {
		if other.Step == sender.Step && other.Outcome == sender.Outcome && other.State == run.Done && !other.Ended.After(sender.Ended) {
			sends++
		}
	}
	return sends > loaded.BackToMaximum(sender.Step, sender.Outcome)
}

// firstSendThatCounts gives when the first of the senders ended, among those that started at or after since. An earlier
// sender belongs to an earlier time through the Steps, such as before a restart sent the Task back to the first Step.
func firstSendThatCounts(senders []run.Run, since time.Time) (time.Time, bool) {
	var sentAt time.Time
	found := false
	for _, sender := range senders {
		if !sender.Started.Before(since) && (!found || sender.Ended.Before(sentAt)) {
			sentAt, found = sender.Ended, true
		}
	}
	return sentAt, found
}

// sentBackBy gives the latest Done Run whose "back to" Outcome sends the Task to the named Step, if no Run of that Step
// has started since it ended. The next Run of the Step then comes after it. A Run that orka stopped does not count,
// so the new Run of the Step still gets the Run that sent the Task back.
func sentBackBy(loaded settings.Settings, runs []run.Run, stepName string) (run.Run, bool) {
	var sender run.Run
	found := false
	for _, candidate := range runs {
		target, isBack := loaded.BackToTarget(candidate.Step, candidate.Outcome)
		if isBack && target == stepName && candidate.State == run.Done && (!found || candidate.Ended.After(sender.Ended)) {
			sender, found = candidate, true
		}
	}
	if !found {
		return run.Run{}, false
	}
	for _, candidate := range runs {
		if candidate.Step == stepName && !candidate.OrkaStopped && candidate.Started.After(sender.Ended) {
			return run.Run{}, false
		}
	}
	return sender, true
}

// unblockStepDue gives the unblock Step as the only Step to start, unless a Run of it started after the sentAt time.
// A Run that orka stopped does not count, so the unblock Step starts again.
func unblockStepDue(loaded settings.Settings, runs []run.Run, sentAt time.Time) []settings.Step {
	unblock, found := loaded.UnblockStep()
	if !found {
		return nil
	}
	for _, candidate := range runs {
		if candidate.Step == unblock.Name && !candidate.OrkaStopped && candidate.Started.After(sentAt) {
			return nil
		}
	}
	return []settings.Step{unblock}
}

// stopReason gives the Not Done Reason that an ended Run gives its Task: the Outcome of a Done Run, or else failed.
func stopReason(ended run.Run) string {
	if ended.State == run.Done && ended.Outcome != "" {
		return string(ended.Outcome)
	}
	return "failed"
}

// goesOn reports whether the Run is Done with an Outcome whose rule lets the Steps that need its Step start.
// A skipped Run always goes on, because no Step lists skipped.
func goesOn(loaded settings.Settings, checked run.Run) bool {
	if checked.State == run.Done && checked.Outcome == run.OutcomeSkipped {
		return true
	}
	return checked.State == run.Done && loaded.OutcomeRule(checked.Step, checked.Outcome) == settings.RuleNext
}
