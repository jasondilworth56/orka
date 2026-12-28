package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"time"

	"github.com/jasondilworth56/orka/internal/markdown"
	orkarun "github.com/jasondilworth56/orka/internal/run"
	"github.com/jasondilworth56/orka/internal/safetext"
	"github.com/jasondilworth56/orka/internal/settings"
)

// These limits keep a Run Record well under the 1 MiB that orka reads, whatever an agent asks.
const (
	maxQuestionText = 2 << 10
	maxOptions      = 10
	maxOptionText   = 200
	maxQuestions    = 20
)

// question records a Question that a Worker asks a person, or its answer:
// orka question ask --text <text> [--option <option>]... [--run <id>]
// orka question answer --text <text> [--run <id>]
func question(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || (args[0] != "ask" && args[0] != "answer") {
		return refuse(stderr, errors.New("use orka question ask or orka question answer"))
	}
	asking := args[0] == "ask"
	flags := flag.NewFlagSet("orka question "+args[0], flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	runFlag := flags.String("run", "", "")
	text := flags.String("text", "", "")
	var options []string
	if asking {
		flags.Func("option", "", func(option string) error {
			options = append(options, option)
			return nil
		})
	}
	if err := flags.Parse(args[1:]); err != nil {
		return refuse(stderr, err)
	}
	if flags.NArg() > 0 {
		return refuse(stderr, errors.New("orka question takes only flags"))
	}
	runID, err := resolveRun(*runFlag)
	if err != nil {
		return refuse(stderr, err)
	}
	if err := checkQuestion(*text, options); err != nil {
		return refuse(stderr, err)
	}
	projectFolder, err := reportProject()
	if err != nil {
		return refuse(stderr, err)
	}
	markdownSource, err := markdown.Open(projectFolder)
	if err != nil {
		return refuse(stderr, err)
	}

	if asking {
		err = ask(projectFolder, markdownSource, runID, orkarun.Question{Text: *text, Options: options, Asked: time.Now()})
	} else {
		err = answer(markdownSource, runID, *text)
	}
	if err != nil {
		return refuse(stderr, err)
	}
	_, _ = fmt.Fprintln(stdout, "orka: recorded for Run "+safetext.Escape(runID))
	return 0
}

// checkQuestion checks the text and the options before orka opens the Run Record, and returns every problem at once.
func checkQuestion(text string, options []string) error {
	var problems []error
	if text == "" {
		problems = append(problems, errors.New("no text: give --text"))
	}
	if len(text) > maxQuestionText {
		problems = append(problems, fmt.Errorf("the text has %d bytes: the maximum is %d", len(text), maxQuestionText))
	}
	if len(options) > maxOptions {
		problems = append(problems, fmt.Errorf("the Question has %d options: the maximum is %d", len(options), maxOptions))
	}
	for _, option := range options {
		if len(option) > maxOptionText {
			problems = append(problems, fmt.Errorf("an option has %d bytes: the maximum is %d", len(option), maxOptionText))
		}
	}
	return errors.Join(problems...)
}

// ask records a Question and sets the Run to Waiting. It reads from the Project Settings whether a person joins the Worker,
// because the Run Record is in the Source, where the agent itself can write.
func ask(projectFolder string, markdownSource *markdown.Source, runID string, asked orkarun.Question) error {
	loaded, err := settings.Load(projectFolder)
	if err != nil {
		return err
	}
	return markdownSource.UpdateRun(runID, func(changed *orkarun.Run) error {
		stepWorker, _ := loaded.StepWorker(changed.Step)
		switch {
		case !stepWorker.HasPerson():
			return fmt.Errorf("the Worker %s of the Run %s works alone, so nobody can answer a Question: report failed with the reason", changed.Worker, changed.ID)
		case changed.State == orkarun.Waiting:
			return fmt.Errorf("the Run %s already waits for an answer: record it with orka question answer first", changed.ID)
		case changed.State != orkarun.Running:
			return fmt.Errorf("the Run %s has ended (%s)", changed.ID, changed.State)
		case len(changed.Questions) >= maxQuestions:
			return fmt.Errorf("the Run %s has asked %d Questions: the maximum is %d", changed.ID, len(changed.Questions), maxQuestions)
		}
		changed.Questions = append(changed.Questions, asked)
		changed.State = orkarun.Waiting
		return nil
	})
}

// answer records the answer to the open Question and sets the Run back to Running.
func answer(markdownSource *markdown.Source, runID, text string) error {
	return markdownSource.UpdateRun(runID, func(changed *orkarun.Run) error {
		if changed.State != orkarun.Waiting || !changed.HasOpenQuestion() {
			return fmt.Errorf("the Run %s has no open Question: ask one first with orka question ask", changed.ID)
		}
		last := &changed.Questions[len(changed.Questions)-1]
		last.Answer, last.Answered = text, time.Now()
		changed.State = orkarun.Running
		return nil
	})
}
