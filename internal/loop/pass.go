package loop

import (
	"context"
	"time"

	"github.com/jasondilworth56/orka/internal/event"
	"github.com/jasondilworth56/orka/internal/run"
	"github.com/jasondilworth56/orka/internal/task"
)

// passMemory is what the loop keeps from one pass to the next.
type passMemory struct {
	tasks         map[string]task.Task
	fileErrors    map[string]string
	sourceError   string
	runsRead      bool
	runs          map[string]run.Run
	recordErrors  map[string]string
	runsError     string
	settleErrors  map[string]string
	reportedNoRun map[string]bool
	// waiting holds the Waiting Label reason that orka last wrote for each In Progress Task.
	waiting map[string]task.Wait
	// runBranchErrors holds the last problem that orka sent for the Run Branch of each Run, so it does not send it again.
	runBranchErrors map[string]branchProblem
	// rebaseErrors holds the last problem that orka sent for the rebase of each Task Branch, by Task ID.
	rebaseErrors map[string]string
	// cleanupErrors holds the last cleanup problem that orka sent, by the branch or folder it is about.
	cleanupErrors map[string]string
	// lastFetch is when orka last fetched the Base Branch for the cleanup.
	lastFetch time.Time
	// startFailed holds each Task whose Run could not start, as it was then. orka tries it again only after it changes.
	startFailed map[string]task.Task
}

// branchProblem is a problem with the Run Branch of a Run: the Task it belongs to, the Event Kind that reported it, and its message.
type branchProblem struct {
	taskID  string
	kind    event.Kind
	message string
}

// pass reads the Source once, settles and starts Runs, and returns the Events for what changed since the last pass.
func (loop *looper) pass(ctx context.Context, now time.Time) []event.Event {
	memory := &loop.memory
	var changes []event.Event
	if !loop.earlierCopyEnded {
		changes = loop.endRunsOfAnEarlierCopy(now)
	}
	tasks, taskErrors, err := loop.taskSource.ListTasks()
	if err != nil {
		if err.Error() == memory.sourceError {
			return changes
		}
		memory.sourceError = err.Error()
		return append(changes, event.Event{Time: now, Kind: event.SourceNotRead, Message: err.Error()})
	}
	memory.sourceError = ""

	current := make(map[string]task.Task, len(tasks))
	for _, readTask := range tasks {
		current[readTask.ID] = readTask
	}
	blocked := map[string]bool{}
	fileErrors := make(map[string]string, len(taskErrors))
	for _, taskError := range taskErrors {
		// Keep the Task from the last pass, so a file that an editor is writing does not look deleted.
		if previous, known := memory.tasks[taskError.ID]; known && taskError.ID != "" {
			current[taskError.ID] = previous
		}
		blocked[taskError.ID] = true
		message := taskError.Err.Error()
		fileErrors[taskError.Ref] = message
		if memory.fileErrors[taskError.Ref] != message {
			changes = append(changes, event.Event{Time: now, Kind: event.TaskNotRead, Ref: taskError.Ref, Message: message})
		}
	}
	changes = append(changes, compare(memory.tasks, current, now)...)
	memory.tasks = current
	memory.fileErrors = fileErrors

	runsByTask, runChanges, ok := loop.readRuns(blocked, now)
	changes = append(changes, runChanges...)
	if !ok {
		return changes
	}
	changes = append(changes, loop.writeUnwrittenFailures(now)...)
	changes = append(changes, loop.closeEndedTabs(runsByTask, now)...)
	if loop.earlierCopyEnded {
		changes = append(changes, loop.stopStaleRuns(current, runsByTask, blocked, now)...)
		changes = append(changes, loop.continueWaitingRuns(current, runsByTask, blocked, now)...)
		changes = append(changes, loop.failRunsWithNoWorker(runsByTask, now)...)
		changes = append(changes, loop.finishRunBranches(current, runsByTask, blocked, now)...)
		changes = append(changes, loop.finishRebaseRuns(current, runsByTask, blocked, now)...)
		changes = append(changes, loop.cleanUp(current, runsByTask, blocked, now)...)
	}
	changes = append(changes, loop.settleAndStart(ctx, current, runsByTask, blocked, now)...)
	// Last, so a problem that startRuns finds in a rebase shows in this pass.
	return append(changes, loop.syncWaiting(current, runsByTask, now)...)
}

// settleAndStart settles each Task, then starts the Runs that the Tasks need, unless this copy must not start any.
func (loop *looper) settleAndStart(ctx context.Context, current map[string]task.Task, runsByTask map[string][]run.Run, blocked map[string]bool, now time.Time) []event.Event {
	var changes []event.Event
	for _, id := range sortedTaskIDs(current) {
		if !blocked[id] {
			changes = append(changes, loop.settle(current[id], runsByTask[id], now)...)
		}
	}
	// Until the earlier copy's Runs are ended, a new tab could look like one of them and be closed.
	if !loop.earlierCopyEnded {
		return changes
	}
	if loop.draining {
		loop.finishDrainIfIdle(runsByTask)
		return changes
	}
	changes = append(changes, loop.runMergeQueue(current, runsByTask, blocked, now)...)
	return append(changes, loop.startRuns(ctx, current, runsByTask, blocked, now)...)
}

// finishDrainIfIdle marks the drain finished once no agent or program Run is open. A human Run does not count. A Run of
// the Merge Queue does not count either: the next copy of orka takes it again.
func (loop *looper) finishDrainIfIdle(runsByTask map[string][]run.Run) {
	if loop.openRuns(runsByTask, true)+loop.openRuns(runsByTask, false) == 0 {
		loop.drained = true
	}
}

// readRuns lists the Runs and groups them by Task. It adds the Task of each Run Record that it cannot read to blocked,
// because orka cannot be sure what that Task's Runs are. It reports false if it cannot read the Runs at all.
func (loop *looper) readRuns(blocked map[string]bool, now time.Time) (map[string][]run.Run, []event.Event, bool) {
	memory := &loop.memory
	runs, recordErrors, err := loop.taskSource.ListRuns()
	if err != nil {
		if err.Error() == memory.runsError {
			return nil, nil, false
		}
		memory.runsError = err.Error()
		return nil, []event.Event{{Time: now, Kind: event.SourceNotRead, Message: err.Error()}}, false
	}
	memory.runsError = ""

	var changes []event.Event
	errorsNow := make(map[string]string, len(recordErrors))
	for _, recordError := range recordErrors {
		blocked[recordError.ID] = true
		message := recordError.Err.Error()
		errorsNow[recordError.Ref] = message
		if memory.recordErrors[recordError.Ref] != message {
			changes = append(changes, event.Event{Time: now, Kind: event.RunRecordNotRead, Ref: recordError.Ref, Message: message})
		}
	}
	memory.recordErrors = errorsNow

	runsByTask := map[string][]run.Run{}
	runsNow := make(map[string]run.Run, len(runs))
	for _, readRun := range runs {
		runsByTask[readRun.TaskID] = append(runsByTask[readRun.TaskID], readRun)
		runsNow[readRun.ID] = readRun
		before, known := memory.runs[readRun.ID]
		if !memory.runsRead {
			changes = append(changes, event.Event{Time: now, Kind: firstPassKind(readRun), Run: readRun})
		}
		changes = append(changes, questionChanges(before, readRun, memory.runsRead && known, now)...)
		// The first pass only learns the Runs, so the history of a project does not print again at each start.
		if memory.runsRead && known && !before.State.Ended() && readRun.State.Ended() {
			changes = append(changes, event.Event{Time: now, Kind: event.RunEnded, Run: readRun})
		}
	}
	// Keep the last known Runs of a Task whose Run Record cannot be read now, so an answer or an end in it still shows later.
	for id, known := range memory.runs {
		if _, readNow := runsNow[id]; !readNow && blocked[known.TaskID] {
			runsNow[id] = known
		}
	}
	memory.runs, memory.runsRead = runsNow, true
	return runsByTask, changes, true
}

// firstPassKind gives the Kind of the Event that the first pass sends for a Run: RunKnown for an ended Run, else RunFound.
func firstPassKind(readRun run.Run) event.Kind {
	if readRun.State.Ended() {
		return event.RunKnown
	}
	return event.RunFound
}

// syncWaiting gives each In Progress Task the Waiting Label of its reason, and removes the label when no reason is left.
// It writes only when the reason changes, and on the first pass, so a label left by an earlier copy is put right.
func (loop *looper) syncWaiting(current map[string]task.Task, runsByTask map[string][]run.Run, now time.Time) []event.Event {
	memory := &loop.memory
	if memory.waiting == nil {
		memory.waiting = map[string]task.Wait{}
	}
	var changes []event.Event
	for _, id := range sortedTaskIDs(current) {
		if current[id].State != task.InProgress {
			// A Task that leaves In Progress loses its mark, so the board must hear that too.
			if memory.waiting[id] != task.NoWait {
				changes = append(changes, event.Event{Time: now, Kind: event.WaitingChanged, Task: current[id]})
			}
			delete(memory.waiting, id)
			continue
		}
		reason := loop.waitReason(id, runsByTask[id])
		if known, seen := memory.waiting[id]; seen && known == reason {
			continue
		}
		if err := loop.taskSource.SetWaiting(id, reason); err != nil {
			changes = append(changes, event.Event{Time: now, Kind: event.SourceNotWritten, Message: err.Error()})
			continue
		}
		memory.waiting[id] = reason
		changes = append(changes, event.Event{Time: now, Kind: event.WaitingChanged, Task: current[id], Message: string(reason)})
	}
	return changes
}

// waitReason gives the one reason that a Task waits, or NoWait. A problem that orka found comes before a human Run.
func (loop *looper) waitReason(taskID string, runs []run.Run) task.Wait {
	if _, stuck := loop.memory.rebaseErrors[taskID]; stuck {
		return task.WaitCannotRebase
	}
	for _, problem := range loop.memory.runBranchErrors {
		if problem.taskID == taskID && problem.kind == event.JoinFailed {
			return task.WaitCannotJoin
		}
	}
	for _, checked := range runs {
		if checked.State == run.Waiting {
			return task.WaitHuman
		}
	}
	return task.NoWait
}

// questionChanges gives an Event for each Question that was asked or answered since the last pass, by its place in the list,
// so a Question that is asked and answered between two passes still shows. A Run that the loop did not know shows only its open Question.
func questionChanges(before, after run.Run, known bool, now time.Time) []event.Event {
	var changes []event.Event
	for index, question := range after.Questions {
		seen := known && index < len(before.Questions)
		if !seen && (known || (question.Answered.IsZero() && !after.State.Ended())) {
			changes = append(changes, event.Event{Time: now, Kind: event.QuestionAsked, Run: after, Question: question})
		}
		wasOpen := !seen || before.Questions[index].Answered.IsZero()
		if known && wasOpen && !question.Answered.IsZero() {
			changes = append(changes, event.Event{Time: now, Kind: event.QuestionAnswered, Run: after, Question: question})
		}
	}
	return changes
}

// compare returns TaskFound, TaskChanged and TaskGone Events in the order of the Task IDs.
func compare(previous, current map[string]task.Task, now time.Time) []event.Event {
	var changes []event.Event
	for _, id := range sortedIDs(previous, current) {
		before, wasThere := previous[id]
		after, isThere := current[id]
		switch {
		case !wasThere:
			changes = append(changes, event.Event{Time: now, Kind: event.TaskFound, Task: after})
		case !isThere:
			changes = append(changes, event.Event{Time: now, Kind: event.TaskGone, Task: before})
		case before.Title != after.Title || before.State != after.State || before.NotDoneReason != after.NotDoneReason:
			changes = append(changes, event.Event{Time: now, Kind: event.TaskChanged, Task: after})
		}
	}
	return changes
}
