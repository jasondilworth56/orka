// Package task holds the Task and its Task State.
package task

import (
	"cmp"
	"fmt"
	"slices"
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

// Priority is how soon a Ready Task should start, as its Source names it. NoPriority is the empty name.
type Priority string

const (
	High       Priority = "high"
	Medium     Priority = "medium"
	Low        Priority = "low"
	NoPriority Priority = ""
)

// Mode is the Task Mode: whether a person joins the agent Runs of a Task, as its Source names it. NoMode is the empty name.
type Mode string

const (
	HITL   Mode = "hitl"
	AFK    Mode = "afk"
	NoMode Mode = ""
)

// Wait is the reason on the Waiting Label of an In Progress Task. NoWait is no reason, so the label goes.
type Wait string

const (
	NoWait           Wait = ""
	WaitHuman        Wait = "human"
	WaitCannotRebase Wait = "cannot rebase"
	WaitCannotJoin   Wait = "cannot join"
)

// Task is one piece of work that must go from not done to done.
type Task struct {
	ID            string
	Title         string
	State         State
	NotDoneReason string
	Priority      Priority
	Mode          Mode
	// Labels are the Task Labels that a person put on the Task in the Source.
	Labels []string
	// Marker changes each time the Source changes the Task, even when no field above changes.
	// orka writes a Task only if its Marker is still the one that orka read.
	Marker string
	// URL is the address of the Task in its Source: an https address, or the absolute path of a Task file.
	URL string
}

// HasLabel reports whether the Task has the label, in any letter case, as GitHub compares labels.
func (task Task) HasLabel(name string) bool {
	return slices.ContainsFunc(task.Labels, func(have string) bool { return strings.EqualFold(have, name) })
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

// ParsePriority reads a Priority from its written name. An empty name is NoPriority.
func ParsePriority(text string) (Priority, error) {
	switch priority := Priority(text); priority {
	case NoPriority, High, Medium, Low:
		return priority, nil
	}
	return "", fmt.Errorf("unknown priority %q: use high, medium or low", text)
}

// ParseMode reads a Task Mode from its written name. An empty name is NoMode.
func ParseMode(text string) (Mode, error) {
	switch mode := Mode(text); mode {
	case NoMode, HITL, AFK:
		return mode, nil
	}
	return "", fmt.Errorf("unknown mode %q: use hitl or afk", text)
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

// CompareStartOrder orders Ready Tasks by the place that they get when a place becomes free: Priority first, then number.
func CompareStartOrder(first, second Task) int {
	return cmp.Or(ComparePriority(first.Priority, second.Priority), CompareIDs(first.ID, second.ID))
}

// ComparePriority orders Priorities from the one that starts first: high, medium, none, then low.
func ComparePriority(first, second Priority) int {
	return cmp.Compare(priorityRank(first), priorityRank(second))
}

// priorityRank gives the place of a Priority in the start order, where a lower rank starts first.
func priorityRank(priority Priority) int {
	switch priority {
	case High:
		return 0
	case Medium:
		return 1
	case Low:
		return 3
	}
	return 2
}
