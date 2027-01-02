// Package source holds what orka needs from every Source.
package source

import (
	"errors"

	"github.com/jasondilworth56/orka/internal/run"
	"github.com/jasondilworth56/orka/internal/task"
)

// ErrRunGone says that the Run Record of a Run is no longer in the Source, such as a deleted comment. Nothing can write it again.
var ErrRunGone = errors.New("the Run Record is gone from the Source")

// TaskError says that orka could not read one Task, or one Run Record of a Task, in a Source.
type TaskError struct {
	// Ref is the place in the Source, such as a path from the project folder. It never holds an absolute path.
	Ref string
	// ID is the Task that the place holds, or empty if the Source cannot tell.
	ID  string
	Err error
}

// Error gives the place and the problem on one line.
func (taskError TaskError) Error() string {
	return taskError.Ref + ": " + taskError.Err.Error()
}

// Source is the place where the Tasks of a project live.
type Source interface {
	// ListTasks returns the Tasks that it can read and one TaskError for each Task that it cannot.
	// The error is for a Source that it cannot read at all.
	ListTasks() ([]task.Task, []TaskError, error)
	// TaskBody returns the text of a Task, which an agent gets in its prompt.
	TaskBody(id string) (string, error)
	// SetTaskState gives a Task a new Task State. The reason is for Not Done only.
	// It refuses if the Task changed in the Source since ListTasks returned current.
	SetTaskState(current task.Task, state task.State, reason string) error

	// ListRuns returns every Run that it can read, and one TaskError for each Run Record that it cannot.
	ListRuns() ([]run.Run, []TaskError, error)
	// CreateRun gives the Run the next free number for its Task and Step, writes its Run Record and returns it with its ID.
	CreateRun(newRun run.Run) (run.Run, error)
	// UpdateRun reads a Run, calls change and writes the result, with no other writer on this machine in between.
	// If change returns an error, UpdateRun writes nothing and returns that error.
	UpdateRun(id string, change func(*run.Run) error) error
	// CreateTask makes a new Task in Ready. A parentID makes it a child of that Task, which then holds no work of its own.
	// An empty parentID makes a Task with no parent.
	CreateTask(title, body, parentID string) (task.Task, error)
	// SetWaiting gives the Waiting Label of a Task the reason, or removes it when the reason is empty.
	SetWaiting(taskID string, reason task.Wait) error
}
