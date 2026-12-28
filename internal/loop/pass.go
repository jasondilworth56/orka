package loop

import (
	"maps"
	"slices"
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
	// startFailed holds each Task whose Run could not start, as it was then. orka tries it again only after it changes.
	startFailed map[string]task.Task
}

// pass reads the Source once, settles and starts Runs, and returns the Events for what changed since the last pass.
func (loop *looper) pass(now time.Time) []event.Event {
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
			changes = append(changes, event.Event{Time: now, Kind: event.TaskFileNotRead, Ref: taskError.Ref, Message: message})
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
	for _, id := range slices.Sorted(maps.Keys(current)) {
		if !blocked[id] {
			changes = append(changes, loop.settle(current[id], runsByTask[id], now)...)
		}
	}
	return append(changes, loop.startRuns(current, runsByTask, blocked, now)...)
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
		// The first pass only learns the Runs, so the history of a project does not print again at each start.
		if before, known := memory.runs[readRun.ID]; memory.runsRead && known && !before.State.Ended() && readRun.State.Ended() {
			changes = append(changes, event.Event{Time: now, Kind: event.RunEnded, Run: readRun})
		}
	}
	memory.runs, memory.runsRead = runsNow, true
	return runsByTask, changes, true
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
