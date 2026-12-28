// Package source holds what orka needs from every Source.
package source

import "github.com/jasondilworth56/orka/internal/task"

// TaskError says that orka could not read one Task in a Source.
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
}
