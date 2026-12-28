// Package task holds the Task and its Task State.
package task

import "fmt"

// State is a Task State, stored as the name that a Task file holds.
type State string

const (
	Ready      State = "ready"
	InProgress State = "in progress"
	Done       State = "done"
	NotDone    State = "not done"
)

// Task is one piece of work that must go from not done to done.
type Task struct {
	ID            string
	Title         string
	State         State
	NotDoneReason string
}

// ParseState reads a Task State from its written name. An empty name is Ready.
func ParseState(text string) (State, error) {
	switch state := State(text); state {
	case "":
		return Ready, nil
	case Ready, InProgress, Done, NotDone:
		return state, nil
	}
	return "", fmt.Errorf("unknown state %q: use ready, in progress, done or not done", text)
}

// String gives the name of the Task State from the glossary.
func (state State) String() string {
	switch state {
	case Ready:
		return "Ready"
	case InProgress:
		return "In Progress"
	case Done:
		return "Done"
	case NotDone:
		return "Not Done"
	}
	return string(state)
}
