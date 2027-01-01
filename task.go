package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/jasondilworth56/orka/internal/prompt"
	orkarun "github.com/jasondilworth56/orka/internal/run"
	"github.com/jasondilworth56/orka/internal/safetext"
	"github.com/jasondilworth56/orka/internal/settings"
	"github.com/jasondilworth56/orka/internal/worker"
)

const maxTitle = 256

// task creates a Task in the project's Source: orka task create --title <title> [--body <body>].
// It prints the new Task's ID. In a design Run, where ORKA_RUN is set, the new Task is a child of the Task of the Run,
// so a Task that an agent splits becomes a Parent Task. A Run of another Step makes a Task with no parent.
func task(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] != "create" {
		return refuse(stderr, errors.New("use orka task create --title <title> [--body <body>]"))
	}
	flags := flag.NewFlagSet("orka task create", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	title := flags.String("title", "", "")
	body := flags.String("body", "", "")
	if err := flags.Parse(args[1:]); err != nil {
		return refuse(stderr, err)
	}
	if flags.NArg() > 0 {
		return refuse(stderr, errors.New("orka task create takes only --title and --body"))
	}
	if strings.TrimSpace(*title) == "" || len(*title) > maxTitle || strings.ContainsAny(*title, "\r\n") {
		return refuse(stderr, fmt.Errorf("give a --title of one line with at most %d bytes", maxTitle))
	}
	if len(*body) > maxSummary {
		return refuse(stderr, fmt.Errorf("the body has %d bytes: the maximum is %d", len(*body), maxSummary))
	}
	_, loaded, opened, err := commandSource()
	if err != nil {
		return refuse(stderr, err)
	}
	parentID, err := parentOfNewTask(loaded)
	if err != nil {
		return refuse(stderr, err)
	}
	created, err := opened.CreateTask(*title, *body, parentID)
	if err != nil {
		return refuse(stderr, err)
	}
	_, _ = fmt.Fprintln(stdout, "orka: created Task "+safetext.Escape(created.ID))
	return 0
}

// parentOfNewTask gives the Task of the design Run that ORKA_RUN names. It gives empty outside a Worker and in a Run
// of any other Step, because a Parent Task gets no more Steps: a triage or review Run that files a Task must not hide its own Task.
func parentOfNewTask(loaded settings.Settings) (string, error) {
	if _, inWorker := os.LookupEnv(worker.RunVariable); !inWorker {
		return "", nil
	}
	runID, err := resolveRun("")
	if err != nil {
		return "", err
	}
	parentID, step, _, err := orkarun.ParseID(runID)
	if err != nil {
		return "", fmt.Errorf("ORKA_RUN is %q, which is not a Run ID: run the command as orka gave it to the Worker", runID)
	}
	if loaded.StepKind(step) != prompt.Design {
		return "", nil
	}
	return parentID, nil
}
