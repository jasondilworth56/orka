// Package task holds the Task and its Task State.
package task

import (
	"cmp"
	"fmt"
	"strconv"
	"strings"
)

// IDPattern is the rule for a Task ID, and for every name that goes into a Run ID or a file name.
// A Task ID becomes part of a git branch name later, so it must not start with a hyphen.
const IDPattern = `[a-z0-9][a-z0-9-]{0,63}`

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
	// Marker changes each time the Source changes the Task, even when no field above changes.
	// orka writes a Task only if its Marker is still the one that orka read.
	Marker string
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

// CompareIDs orders issue numbers as numbers, so Task 5 comes before Task 10, and other IDs as text.
func CompareIDs(first, second string) int {
	firstNumber, firstErr := strconv.Atoi(first)
	secondNumber, secondErr := strconv.Atoi(second)
	if firstErr == nil && secondErr == nil {
		return cmp.Compare(firstNumber, secondNumber)
	}
	return strings.Compare(first, second)
}
