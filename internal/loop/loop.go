// Package loop checks the Source at a fixed interval and sends an Event for each change.
// It draws nothing.
package loop

import (
	"context"
	"slices"
	"time"

	"github.com/jasondilworth56/orka/internal/event"
	"github.com/jasondilworth56/orka/internal/source"
	"github.com/jasondilworth56/orka/internal/task"
)

// Interval is the time between two passes of the loop.
const Interval = 30 * time.Second

// Run makes one pass at once, then one pass each interval until ctx ends. It closes events when it returns.
func Run(ctx context.Context, taskSource source.Source, interval time.Duration, events chan<- event.Event) {
	defer close(events)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	var memory passMemory
	for {
		for _, change := range memory.pass(taskSource, time.Now()) {
			select {
			case events <- change:
			case <-ctx.Done():
				return
			}
		}
		select {
		case <-ticker.C:
		case <-ctx.Done():
			return
		}
	}
}

// passMemory is what the loop keeps from one pass to the next.
type passMemory struct {
	tasks       map[string]task.Task
	fileErrors  map[string]string
	sourceError string
}

// pass reads the Source once and returns the Events for what changed since the last pass.
func (memory *passMemory) pass(taskSource source.Source, now time.Time) []event.Event {
	tasks, taskErrors, err := taskSource.ListTasks()
	if err != nil {
		if err.Error() == memory.sourceError {
			return nil
		}
		memory.sourceError = err.Error()
		return []event.Event{{Time: now, Kind: event.SourceNotRead, Message: err.Error()}}
	}
	memory.sourceError = ""

	current := make(map[string]task.Task, len(tasks))
	for _, readTask := range tasks {
		current[readTask.ID] = readTask
	}
	var changes []event.Event
	fileErrors := make(map[string]string, len(taskErrors))
	for _, taskError := range taskErrors {
		// Keep the Task from the last pass, so a file that an editor is writing does not look deleted.
		if previous, known := memory.tasks[taskError.ID]; known && taskError.ID != "" {
			current[taskError.ID] = previous
		}
		message := taskError.Err.Error()
		fileErrors[taskError.Ref] = message
		if memory.fileErrors[taskError.Ref] != message {
			changes = append(changes, event.Event{Time: now, Kind: event.TaskFileNotRead, Ref: taskError.Ref, Message: message})
		}
	}
	changes = append(changes, compare(memory.tasks, current, now)...)
	memory.tasks = current
	memory.fileErrors = fileErrors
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

// sortedIDs returns every Task ID in either map, in order.
func sortedIDs(previous, current map[string]task.Task) []string {
	ids := make([]string, 0, len(current))
	for id := range current {
		ids = append(ids, id)
	}
	for id := range previous {
		if _, isThere := current[id]; !isThere {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids
}
