package loop

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"time"

	"github.com/jasondilworth56/orka/internal/event"
	"github.com/jasondilworth56/orka/internal/run"
	"github.com/jasondilworth56/orka/internal/task"
	"github.com/jasondilworth56/orka/internal/worker"
)

// errAlreadyEnded stops UpdateRun from writing a Run that a report or another writer already ended.
var errAlreadyEnded = errors.New("the Run has already ended")

const noRunMessage = "is In Progress, but has no Run: set its state to ready to start one"

// settle gives an In Progress Task the result of its latest Run, once that Run has ended.
func (loop *looper) settle(settled task.Task, runs []run.Run, now time.Time) []event.Event {
	memory := &loop.memory
	if settled.State != task.InProgress {
		delete(memory.reportedNoRun, settled.ID)
		return nil
	}
	latest, found := latestRun(runs)
	if !found {
		if memory.reportedNoRun[settled.ID] {
			return nil
		}
		if memory.reportedNoRun == nil {
			memory.reportedNoRun = map[string]bool{}
		}
		memory.reportedNoRun[settled.ID] = true
		return []event.Event{{Time: now, Kind: event.TaskHasNoRun, Ref: settled.ID, Message: noRunMessage}}
	}
	delete(memory.reportedNoRun, settled.ID)
	if !latest.State.Ended() {
		return nil
	}

	state, reason := task.NotDone, "failed"
	if latest.State == run.Done && latest.Outcome == run.OutcomeDone {
		state, reason = task.Done, ""
	}
	err := loop.taskSource.SetTaskState(settled, state, reason)
	if err == nil {
		delete(memory.settleErrors, settled.ID)
		return []event.Event{loop.taskMoved(settled, state, reason, now)}
	}
	if memory.settleErrors[settled.ID] == err.Error() {
		return nil
	}
	if memory.settleErrors == nil {
		memory.settleErrors = map[string]string{}
	}
	memory.settleErrors[settled.ID] = err.Error()
	return []event.Event{{Time: now, Kind: event.SourceNotWritten, Message: err.Error()}}
}

// taskMoved records the new Task State that orka wrote, so the Event comes now and the next pass does not send it again.
func (loop *looper) taskMoved(moved task.Task, state task.State, reason string, now time.Time) event.Event {
	moved.State, moved.NotDoneReason = state, reason
	loop.memory.tasks[moved.ID] = moved
	return event.Event{Time: now, Kind: event.TaskChanged, Task: moved}
}

// latestRun gives the Run with the newest start, then the highest number.
func latestRun(runs []run.Run) (run.Run, bool) {
	var latest run.Run
	for index, candidate := range runs {
		if index == 0 || candidate.Started.After(latest.Started) ||
			(candidate.Started.Equal(latest.Started) && runNumber(candidate) > runNumber(latest)) {
			latest = candidate
		}
	}
	return latest, len(runs) > 0
}

// runNumber gives the number in a Run ID, or 0 if the ID breaks the rule.
func runNumber(numbered run.Run) int {
	_, _, number, _ := run.ParseID(numbered.ID)
	return number
}

// startRuns starts a Run of the one Step for each Ready Task that has no open Run, up to MaxOpenRuns.
func (loop *looper) startRuns(current map[string]task.Task, runsByTask map[string][]run.Run, blocked map[string]bool, now time.Time) []event.Event {
	if len(loop.config.Settings.Steps) == 0 {
		return nil
	}
	openRecords := 0
	for _, runs := range runsByTask {
		for _, counted := range runs {
			if !counted.State.Ended() {
				openRecords++
			}
		}
	}
	// A Worker can report and then go on working, so a live process counts even when its Run has ended.
	open := max(openRecords, len(loop.processes))

	var changes []event.Event
	for _, id := range slices.Sorted(maps.Keys(current)) {
		candidate := current[id]
		if open >= MaxOpenRuns {
			break
		}
		if candidate.State != task.Ready || blocked[id] || hasOpenRun(runsByTask[id]) || loop.startFailedBefore(candidate) {
			continue
		}
		started, startChanges := loop.startRun(candidate, now)
		changes = append(changes, startChanges...)
		if started {
			open++
		}
	}
	return changes
}

// startFailedBefore reports whether a Run of this Task failed to start while the Task looked exactly as it does now.
func (loop *looper) startFailedBefore(candidate task.Task) bool {
	before, failed := loop.memory.startFailed[candidate.ID]
	if failed && before != candidate {
		delete(loop.memory.startFailed, candidate.ID)
		return false
	}
	return failed
}

// hasOpenRun reports whether any of the Runs has not ended.
func hasOpenRun(runs []run.Run) bool {
	for _, checked := range runs {
		if !checked.State.Ended() {
			return true
		}
	}
	return false
}

// startRun writes the Run Record, moves the Task to In Progress and starts the process, in that order.
// If a step after the Run Record fails, the Run is Failed at once, so it does not stay Running with no process.
func (loop *looper) startRun(ready task.Task, now time.Time) (bool, []event.Event) {
	step := loop.config.Settings.Steps[0]
	created, err := loop.taskSource.CreateRun(run.Run{TaskID: ready.ID, Step: step.Name, Worker: step.Worker, State: run.Running, Started: now})
	if err != nil {
		loop.rememberStartFailed(ready)
		return false, []event.Event{{Time: now, Kind: event.SourceNotWritten, Message: err.Error()}}
	}
	process, err := loop.startProcess(ready, created)
	if err != nil {
		loop.rememberStartFailed(ready)
		return false, loop.failRun(created.ID, "orka could not start the Run: "+err.Error(), now)
	}
	loop.processes[created.ID] = process
	loop.memory.runs[created.ID] = created

	changes := []event.Event{loop.taskMoved(ready, task.InProgress, "", now), {Time: now, Kind: event.RunStarted, Run: created}}
	return true, append(changes, loop.savePIDs(now)...)
}

// savePIDs writes the process group of each process that this copy started to the local PID file.
func (loop *looper) savePIDs(now time.Time) []event.Event {
	pids := make(map[string]int, len(loop.processes))
	for id, process := range loop.processes {
		pids[id] = process.PID()
	}
	if err := worker.SavePIDs(loop.config.ProjectFolder, pids); err != nil {
		return []event.Event{{Time: now, Kind: event.SourceNotWritten, Message: err.Error()}}
	}
	return nil
}

// startProcess moves the Task to In Progress, opens the log file if the settings ask for one, and starts the Worker.
func (loop *looper) startProcess(ready task.Task, created run.Run) (*worker.Process, error) {
	if err := loop.taskSource.SetTaskState(ready, task.InProgress, ""); err != nil {
		return nil, err
	}
	var log *os.File
	if loop.config.Settings.Debug {
		opened, err := worker.OpenLog(loop.config.ProjectFolder, created.ID)
		if err != nil {
			return nil, err
		}
		log = opened
		defer log.Close()
	}
	program := worker.Program{Command: loop.config.Settings.Workers[created.Worker].Command, ProjectFolder: loop.config.ProjectFolder}
	return program.Start(created.ID, log, loop.exits)
}

// rememberStartFailed keeps the Task as it is now, so startRuns does not try it again on each pass.
func (loop *looper) rememberStartFailed(failed task.Task) {
	if loop.memory.startFailed == nil {
		loop.memory.startFailed = map[string]task.Task{}
	}
	loop.memory.startFailed[failed.ID] = failed
}

// processEnded marks the Run Failed if its process ended with no report. The pass after it settles the Task.
func (loop *looper) processEnded(exit worker.Exit, now time.Time) []event.Event {
	delete(loop.processes, exit.RunID)
	return append(loop.failRun(exit.RunID, exit.Describe(), now), loop.savePIDs(now)...)
}

// failRun marks a Running Run with no Outcome as Failed, and returns its RunEnded Event.
// It writes nothing if a report or another writer ended the Run first.
func (loop *looper) failRun(id, failure string, now time.Time) []event.Event {
	var failed run.Run
	err := loop.taskSource.UpdateRun(id, func(changed *run.Run) error {
		if changed.State != run.Running || changed.Outcome != "" {
			return errAlreadyEnded
		}
		changed.State, changed.Failure, changed.Ended = run.Failed, failure, now
		failed = *changed
		return nil
	})
	switch {
	case errors.Is(err, errAlreadyEnded):
		return nil
	case err != nil:
		return []event.Event{{Time: now, Kind: event.SourceNotWritten, Message: fmt.Sprintf("cannot mark Run %s Failed: %v", id, err)}}
	}
	if known, ok := loop.memory.runs[id]; ok {
		known.State = run.Failed
		loop.memory.runs[id] = known
	}
	return []event.Event{{Time: now, Kind: event.RunEnded, Run: failed}}
}

// endRunsOfAnEarlierCopy ends each Run that an earlier copy of orka left Running, once it can read what it needs.
// A Run with no PID in the local PID file never started, so its Task goes back to Ready.
// Any other Run's process group is ended, and the Run is Failed.
func (loop *looper) endRunsOfAnEarlierCopy(now time.Time) []event.Event {
	runs, _, runsErr := loop.taskSource.ListRuns()
	tasks, _, tasksErr := loop.taskSource.ListTasks()
	pids, pidsErr := worker.LoadPIDs(loop.config.ProjectFolder)
	if err := errors.Join(runsErr, tasksErr, pidsErr); err != nil {
		if err.Error() == loop.earlierCopyError {
			return nil
		}
		loop.earlierCopyError = err.Error()
		return []event.Event{{Time: now, Kind: event.SourceNotRead, Message: "cannot end the Runs of an earlier copy yet: " + err.Error()}}
	}
	loop.earlierCopyEnded = true
	byID := make(map[string]task.Task, len(tasks))
	for _, listed := range tasks {
		byID[listed.ID] = listed
	}

	var changes []event.Event
	for _, left := range runs {
		if left.State != run.Running {
			continue
		}
		pid := pids[left.ID]
		if pid == 0 {
			ended := loop.failRun(left.ID, "orka stopped before the process started", now)
			changes = append(changes, ended...)
			if owner, known := byID[left.TaskID]; len(ended) == 1 && ended[0].Kind == event.RunEnded && known && owner.State == task.InProgress {
				changes = append(changes, loop.backToReady(owner, now)...)
			}
			continue
		}
		worker.KillGroup(pid)
		changes = append(changes, loop.failRun(left.ID, "orka stopped while the Run was running", now)...)
	}
	return append(changes, loop.savePIDs(now)...)
}

// backToReady moves a Task whose Run never started back to Ready, so the next pass starts a new Run.
func (loop *looper) backToReady(owner task.Task, now time.Time) []event.Event {
	if err := loop.taskSource.SetTaskState(owner, task.Ready, ""); err != nil {
		return []event.Event{{Time: now, Kind: event.SourceNotWritten, Message: err.Error()}}
	}
	return nil
}
