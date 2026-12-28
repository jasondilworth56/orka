// Package event holds the Events that the loop sends. They are plain data, so any screen can draw them.
package event

import (
	"time"

	"github.com/jasondilworth56/orka/internal/task"
)

// Kind says what changed.
type Kind string

const (
	TaskFound       Kind = "task found"
	TaskChanged     Kind = "task changed"
	TaskGone        Kind = "task gone"
	TaskFileNotRead Kind = "task file not read"
	SourceNotRead   Kind = "source not read"
)

// Event is a report from the loop that something changed.
type Event struct {
	Time time.Time
	Kind Kind
	// Task is the Task that changed. It is empty for TaskFileNotRead and SourceNotRead.
	Task task.Task
	// Ref is the place in the Source for TaskFileNotRead, such as a file path.
	Ref string
	// Message is the reason for TaskFileNotRead and SourceNotRead.
	Message string
}
