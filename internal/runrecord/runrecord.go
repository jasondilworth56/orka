// Package runrecord holds the format of a Run Record, which orka owns for every Source (ADR 0008).
// Each Source puts the encoded fields in its own place: between --- lines in a file, or in an HTML comment.
package runrecord

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/jasondilworth56/orka/internal/run"
	"github.com/jasondilworth56/orka/internal/strictyaml"
)

// Version is the Run Record format that this orka writes. It also reads versions 1 and 2. Version 1 has no person
// field, and version 2 has no orka_stopped field.
const Version = 3

// Style says how Encode writes the fields.
type Style int

const (
	// Plain is YAML as a person writes it, for a file. The summary goes after the fields, so Encode leaves it out.
	Plain Style = iota
	// NoDashes puts every text in double quotes, writes each "-" as \x2d and each "@" as \x40, and uses [ ] lists,
	// so the output never holds "-" or "@".
	// An HTML comment ends at "-->" or "--!>", so text from a Worker can then never end it early.
	// It also holds the Run ID and the summary, because the place around it has neither.
	NoDashes
)

// fields is what a Run Record holds.
type fields struct {
	Version     int              `yaml:"version"`
	ID          string           `yaml:"id,omitempty"`
	Worker      string           `yaml:"worker"`
	Model       string           `yaml:"model,omitempty"`
	Person      bool             `yaml:"person,omitempty"`
	State       string           `yaml:"state"`
	Outcome     string           `yaml:"outcome,omitempty"`
	Started     time.Time        `yaml:"started"`
	Ended       time.Time        `yaml:"ended,omitempty"`
	Links       []string         `yaml:"links,omitempty"`
	Failure     string           `yaml:"failure,omitempty"`
	OrkaStopped bool             `yaml:"orka_stopped,omitempty"`
	Summary     string           `yaml:"summary,omitempty"`
	Questions   []questionFields `yaml:"questions,omitempty"`
}

// questionFields is one Question in a Run Record.
type questionFields struct {
	Text     string    `yaml:"text"`
	Options  []string  `yaml:"options,omitempty"`
	Asked    time.Time `yaml:"asked"`
	Answer   string    `yaml:"answer,omitempty"`
	Answered time.Time `yaml:"answered,omitempty"`
}

// Encode writes the fields of a Run as YAML in the given Style.
func Encode(written run.Run, style Style) ([]byte, error) {
	encoded := fields{
		Version: Version, Worker: written.Worker, Model: written.Model, Person: written.Person, State: string(written.State), Outcome: string(written.Outcome),
		Started: written.Started.UTC(), Ended: utcOrZero(written.Ended), Links: written.Links,
		Failure: written.Failure, OrkaStopped: written.OrkaStopped, Questions: writeQuestions(written.Questions),
	}
	if style == NoDashes {
		encoded.ID, encoded.Summary = written.ID, written.Summary
	}
	var document yaml.Node
	if err := document.Encode(encoded); err != nil {
		return nil, err
	}
	if style == NoDashes {
		quoteEverything(&document)
	}
	var output bytes.Buffer
	encoder := yaml.NewEncoder(&output)
	encoder.SetIndent(2)
	if err := encoder.Encode(&document); err != nil {
		return nil, err
	}
	if style == NoDashes {
		// Every "-" and "@" is now inside a double-quoted text, where \x2d and \x40 mean the same characters.
		// With no "@", no text can mention a person from orka's account, even where GitHub hides it.
		noDashes := bytes.ReplaceAll(output.Bytes(), []byte("-"), []byte(`\x2d`))
		return bytes.ReplaceAll(noDashes, []byte("@"), []byte(`\x40`)), nil
	}
	return output.Bytes(), nil
}

// quoteEverything makes every text a double-quoted scalar and every list a [ ] list, so no "-" can stand outside quotes.
func quoteEverything(node *yaml.Node) {
	switch node.Kind {
	case yaml.ScalarNode:
		if node.Tag == "!!str" || node.Tag == "!!timestamp" {
			node.Style = yaml.DoubleQuotedStyle
		}
	case yaml.SequenceNode:
		node.Style = yaml.FlowStyle
	}
	for index, child := range node.Content {
		// A map's keys are orka's own field names, which hold no "-", so only the values need quotes.
		if node.Kind == yaml.MappingNode && index%2 == 0 {
			continue
		}
		quoteEverything(child)
	}
}

// PeekID reads the id field of encoded fields, for a Source whose Run Records have no file name. It gives "" if there is none.
func PeekID(header []byte) string {
	var idOnly struct {
		ID string `yaml:"id"`
	}
	if yaml.Unmarshal(header, &idOnly) != nil {
		return ""
	}
	return idOnly.ID
}

// Decode checks the format version first, so a newer Run Record gets the upgrade message and not a list of unknown keys.
// Then it checks the fields and gives the Run with the ID id. The summary comes from the fields, or else from body.
func Decode(header []byte, body, id string) (run.Run, error) {
	var versionOnly struct {
		Version int `yaml:"version"`
	}
	if err := yaml.Unmarshal(header, &versionOnly); err != nil {
		return run.Run{}, fmt.Errorf("the version must be a whole number: %w", err)
	}
	switch {
	case versionOnly.Version == 0:
		return run.Run{}, fmt.Errorf("no version: a Run Record starts with version: %d", Version)
	case versionOnly.Version > Version:
		return run.Run{}, fmt.Errorf("this Run Record was written by a newer orka (version %d): upgrade orka", versionOnly.Version)
	case versionOnly.Version < 1:
		return run.Run{}, fmt.Errorf("this Run Record has an unknown version %d", versionOnly.Version)
	}

	var decoded fields
	// The leading newline stands for the line before the fields, so YAML line numbers match the file.
	if problems := strictyaml.Decode(append([]byte("\n"), header...), &decoded); len(problems) > 0 {
		return run.Run{}, errors.Join(problems...)
	}
	if decoded.ID != "" && decoded.ID != id {
		return run.Run{}, fmt.Errorf("the Run Record says id %s, but it is in the place of %s", decoded.ID, id)
	}
	summary := decoded.Summary
	if summary == "" {
		summary = strings.TrimSuffix(body, "\n")
	}
	return check(decoded, summary, id)
}

// check turns the fields of a Run Record into a Run, and refuses a Run that this orka cannot handle.
func check(decoded fields, summary, id string) (run.Run, error) {
	taskID, step, _, err := run.ParseID(id)
	if err != nil {
		return run.Run{}, err
	}
	state, err := run.ParseState(decoded.State)
	if err != nil {
		return run.Run{}, err
	}
	if state == run.Queued {
		return run.Run{}, fmt.Errorf("this orka cannot handle a Run in state %s", state)
	}
	questions, err := readQuestions(decoded.Questions)
	if err != nil {
		return run.Run{}, err
	}
	var outcome run.Outcome
	if decoded.Outcome != "" {
		if outcome, err = run.ParseOutcome(decoded.Outcome); err != nil {
			return run.Run{}, err
		}
	}
	if decoded.Worker == "" || decoded.Started.IsZero() {
		return run.Run{}, errors.New("a Run Record needs worker and started")
	}
	checked := run.Run{
		ID: id, TaskID: taskID, Step: step, Worker: decoded.Worker, Model: decoded.Model, Person: decoded.Person, State: state, Outcome: outcome,
		Summary: summary, Links: decoded.Links, Failure: decoded.Failure, OrkaStopped: decoded.OrkaStopped, Questions: questions,
		Started: decoded.Started, Ended: decoded.Ended,
	}
	if checked.OrkaStopped && checked.State != run.Failed {
		return run.Run{}, errors.New("orka_stopped is true, but only a Failed Run can be stopped by orka")
	}
	if err := checkQuestionState(checked); err != nil {
		return run.Run{}, err
	}
	return checked, nil
}

// readQuestions turns the Questions of a Run Record into Questions, and refuses an answered Question before an open one.
func readQuestions(decoded []questionFields) ([]run.Question, error) {
	questions := make([]run.Question, 0, len(decoded))
	for index, field := range decoded {
		if field.Text == "" || field.Asked.IsZero() {
			return nil, fmt.Errorf("questions[%d] needs text and asked", index)
		}
		if field.Answered.IsZero() && index < len(decoded)-1 {
			return nil, fmt.Errorf("questions[%d] has no answer, but only the last Question can be open", index)
		}
		questions = append(questions, run.Question{Text: field.Text, Options: field.Options, Asked: field.Asked, Answer: field.Answer, Answered: field.Answered})
	}
	return questions, nil
}

// checkQuestionState refuses a Running Run with an open Question, because no command could then move it.
// A Waiting Run with no open Question is a human Run, which orka report ends.
func checkQuestionState(checked run.Run) error {
	if checked.State == run.Running && checked.HasOpenQuestion() {
		return errors.New("the Run is running, but its last Question has no answer")
	}
	return nil
}

// writeQuestions turns Questions into the fields of a Run Record.
func writeQuestions(questions []run.Question) []questionFields {
	written := make([]questionFields, 0, len(questions))
	for _, question := range questions {
		written = append(written, questionFields{
			Text: question.Text, Options: question.Options, Asked: question.Asked.UTC(), Answer: question.Answer, Answered: utcOrZero(question.Answered),
		})
	}
	return written
}

// utcOrZero gives the time in UTC, and keeps a zero time zero so that the field is left out.
func utcOrZero(moment time.Time) time.Time {
	if moment.IsZero() {
		return moment
	}
	return moment.UTC()
}
