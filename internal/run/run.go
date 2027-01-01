// Package run holds the Run, its Run State and its Outcome.
package run

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jasondilworth56/orka/internal/prompt"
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

// Outcome is the result that ends a Run. Its name follows OutcomePattern. The Project Settings or the Step Kind say
// which Outcomes a Step has.
type Outcome string

// OutcomePattern is the rule for an Outcome name. The name goes into a shell command in an agent's prompt, and can
// become a Not Done Reason, which the GitHub Source limits to 35 characters with no comma.
const OutcomePattern = `[a-z0-9][a-z0-9-]{0,31}`

var outcomeName = regexp.MustCompile(`^` + OutcomePattern + `$`)

const (
	OutcomeDone   Outcome = "done"
	OutcomeSplit  Outcome = "split"
	OutcomePunted Outcome = "punted"
	OutcomeFailed Outcome = "failed"

	// OutcomeSkipped is for a Step that orka did not run, because its label condition did not hold. Only orka writes it.
	OutcomeSkipped Outcome = "skipped"

	OutcomeResolved      Outcome = "resolved"
	OutcomeCannotResolve Outcome = "cannot-resolve"
)

// OutcomesFor gives the Outcomes that a Run of a Step with the Step Kind can end with, in the order that a person sees them.
func OutcomesFor(kind string) []Outcome {
	switch kind {
	case prompt.Triage:
		return []Outcome{OutcomeDone, OutcomeSplit, OutcomePunted, OutcomeFailed}
	case prompt.Rebase:
		return []Outcome{OutcomeResolved, OutcomeCannotResolve, OutcomeFailed}
	}
	return []Outcome{OutcomeDone, OutcomeFailed}
}

// ListOutcomes gives the Outcomes as words for a person, such as "done or failed".
func ListOutcomes(outcomes []Outcome) string {
	words := make([]string, len(outcomes))
	for index, outcome := range outcomes {
		words[index] = string(outcome)
	}
	if len(words) < 2 {
		return strings.Join(words, "")
	}
	return strings.Join(words[:len(words)-1], ", ") + " or " + words[len(words)-1]
}

// Run is one time that a Worker does a Step on a Task.
type Run struct {
	ID     string
	TaskID string
	Step   string
	Worker string
	// Model is the model that the Model Chooser picked for an agent Run. It is empty when the Harness used its default.
	Model string
	// Person says whether a person joins an agent Run. orka decides it when the Run starts, from the Worker and the Task Mode.
	Person  bool
	State   State
	Outcome Outcome
	Summary string
	Links   []string
	// Failure says why the Run is Failed. Only orka writes it, never a Worker.
	Failure string
	// OrkaStopped says that orka stopped the Run, so the Run does not count and a new Run of its Step starts.
	// Only orka writes it, and only on a Failed Run. It is not "Stopped", because a stale Run also has the failure "orka stopped the Run".
	OrkaStopped bool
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

// EarlierRuns gives the Runs on the same Task as current that started before current, oldest first.
func EarlierRuns(runs []Run, current Run) []Run {
	var earlier []Run
	for _, other := range runs {
		if other.TaskID == current.TaskID && other.ID != current.ID && other.Started.Before(current.Started) {
			earlier = append(earlier, other)
		}
	}
	slices.SortFunc(earlier, func(first, second Run) int {
		if byStart := first.Started.Compare(second.Started); byStart != 0 {
			return byStart
		}
		return strings.Compare(first.ID, second.ID)
	})
	return earlier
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

// ParseOutcome reads an Outcome name and refuses one that breaks OutcomePattern.
func ParseOutcome(text string) (Outcome, error) {
	if outcomeName.MatchString(text) {
		return Outcome(text), nil
	}
	return "", fmt.Errorf("outcome %q is not an Outcome name: use lower-case letters, digits and hyphens, at most 32 characters", text)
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
