// Package run holds the Run, its Run State and its Outcome.
package run

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"time"

	"github.com/jasondilworth56/orka/internal/task"
)

// State is a Run State, stored as the name that a Run Record holds.
type State string

const (
	Queued  State = "queued"
	Running State = "running"
	Waiting State = "waiting"
	Done    State = "done"
	Failed  State = "failed"
)

// Outcome is the result that ends a Run. In this version every Step has the same two.
type Outcome string

const (
	OutcomeDone   Outcome = "done"
	OutcomeFailed Outcome = "failed"
)

// Outcomes are the Outcomes that ParseOutcome accepts, in the order that a person sees them.
var Outcomes = []Outcome{OutcomeDone, OutcomeFailed}

// Run is one time that a Worker does a Step on a Task.
type Run struct {
	ID      string
	TaskID  string
	Step    string
	Worker  string
	State   State
	Outcome Outcome
	Summary string
	Links   []string
	// Failure says why the Run is Failed. Only orka writes it, never a Worker.
	Failure string
	// Questions are the Questions that the Worker asked a person, in order. Only the last one can be open.
	Questions []Question
	Started   time.Time
	Ended     time.Time
}

// Question is something that a Worker asked a person during a Run, with its options and the answer.
type Question struct {
	Text     string
	Options  []string
	Asked    time.Time
	Answer   string
	Answered time.Time
}

// HasOpenQuestion reports whether the last Question has no answer yet.
func (checked Run) HasOpenQuestion() bool {
	return len(checked.Questions) > 0 && checked.Questions[len(checked.Questions)-1].Answered.IsZero()
}

// NumberPattern is the rule for the number of a Run. It has no leading zero, so one Run cannot have two file names.
const NumberPattern = `[1-9][0-9]{0,8}`

// MaxNumber is the highest number that NumberPattern allows.
const MaxNumber = 999_999_999

// Apply gives a copy of current with change made to it. The copy has its own lists, and keeps the identity of current,
// so change cannot move the Run to another Task or Step. If change returns an error, Apply returns it.
func Apply(current Run, change func(*Run) error) (Run, error) {
	changed := current
	changed.Links = append([]string(nil), current.Links...)
	changed.Questions = append([]Question(nil), current.Questions...)
	if err := change(&changed); err != nil {
		return Run{}, err
	}
	changed.ID, changed.TaskID, changed.Step = current.ID, current.TaskID, current.Step
	return changed, nil
}

var runID = regexp.MustCompile(`^(` + task.IDPattern + `)/(` + task.IDPattern + `)-(` + NumberPattern + `)$`)

var errBadID = errors.New("not a Run ID: use <task-id>/<step>-<number>, such as fix-login/build-1")

// ID gives the Run ID of the numbered Run of a Step on a Task.
func ID(taskID, step string, number int) string {
	return taskID + "/" + step + "-" + strconv.Itoa(number)
}

// ParseID splits a Run ID and refuses one that breaks the rule, so the parts are safe in a path.
func ParseID(id string) (taskID, step string, number int, err error) {
	match := runID.FindStringSubmatch(id)
	if match == nil {
		return "", "", 0, errBadID
	}
	number, err = strconv.Atoi(match[3])
	if err != nil {
		return "", "", 0, errBadID
	}
	return match[1], match[2], number, nil
}

// FilePath gives "<task-id>/<step>-<number><extension>" for a Run, from the parsed parts of its ID only,
// so the path cannot leave the folder that the caller puts in front of it.
func FilePath(id, extension string) (string, error) {
	taskID, step, number, err := ParseID(id)
	if err != nil {
		return "", err
	}
	return taskID + "/" + step + "-" + strconv.Itoa(number) + extension, nil
}

// ParseState reads a Run State from its written name.
func ParseState(text string) (State, error) {
	switch state := State(text); state {
	case Queued, Running, Waiting, Done, Failed:
		return state, nil
	}
	return "", fmt.Errorf("unknown Run state %q: use queued, running, waiting, done or failed", text)
}

// ParseOutcome reads an Outcome from its written name.
func ParseOutcome(text string) (Outcome, error) {
	if outcome := Outcome(text); slices.Contains(Outcomes, outcome) {
		return outcome, nil
	}
	return "", fmt.Errorf("unknown outcome %q: use done or failed", text)
}

// String gives the name of the Run State from the glossary.
func (state State) String() string {
	switch state {
	case Queued:
		return "Queued"
	case Running:
		return "Running"
	case Waiting:
		return "Waiting"
	case Done:
		return "Done"
	case Failed:
		return "Failed"
	}
	return string(state)
}

// Ended reports whether the Run can change no more.
func (state State) Ended() bool {
	return state == Done || state == Failed
}
