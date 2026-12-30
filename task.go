package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/jasondilworth56/orka/internal/safetext"
)

const maxTitle = 256

// task creates a Task in the project's Source: orka task create --title <title> [--body <body>].
// It prints the new Task's ID.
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
	_, _, opened, err := commandSource()
	if err != nil {
		return refuse(stderr, err)
	}
	created, err := opened.CreateTask(*title, *body, "")
	if err != nil {
		return refuse(stderr, err)
	}
	_, _ = fmt.Fprintln(stdout, "orka: created Task "+safetext.Escape(created.ID))
	return 0
}
