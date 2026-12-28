package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/jasondilworth56/orka/internal/markdown"
	// main has its own run function.
	orkarun "github.com/jasondilworth56/orka/internal/run"
	"github.com/jasondilworth56/orka/internal/safetext"
	"github.com/jasondilworth56/orka/internal/worker"
)

// The Run Record must stay under the 1 MiB that orka reads, with room for its other fields.
const (
	maxSummary    = 64 << 10
	maxLinks      = 20
	maxLinkLength = 2 << 10
)

// report ends one Run: orka report --run <id> --outcome done|failed [--summary <text>] [--link <url>]...
// The Worker's command finds its Run in ORKA_RUN and the project in ORKA_PROJECT, so it can leave out --run and run from any folder.
// It reads only the Run Record and takes no lock file, so it works while the loop runs and when it does not.
func report(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("orka report", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	runID := flags.String("run", os.Getenv(worker.RunVariable), "")
	outcomeText := flags.String("outcome", "", "")
	summary := flags.String("summary", "", "")
	var links []string
	flags.Func("link", "", func(link string) error {
		links = append(links, link)
		return nil
	})
	if err := flags.Parse(args); err != nil {
		return refuse(stderr, err)
	}
	if flags.NArg() > 0 {
		return refuse(stderr, errors.New("orka report takes only flags: --run, --outcome, --summary and --link"))
	}

	reported, err := checkReport(*runID, *outcomeText, *summary, links)
	if err != nil {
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
	err = markdownSource.UpdateRun(*runID, func(changed *orkarun.Run) error {
		if changed.State != orkarun.Running {
			return fmt.Errorf("the Run %s has already ended (%s): orka report ends only a Running Run", changed.ID, changed.State)
		}
		changed.State, changed.Outcome, changed.Summary, changed.Links, changed.Ended = orkarun.Done, reported.Outcome, reported.Summary, reported.Links, time.Now()
		return nil
	})
	if err != nil {
		return refuse(stderr, err)
	}
	_, _ = fmt.Fprintln(stdout, "orka: Run "+safetext.Escape(*runID)+" ended with the outcome "+string(reported.Outcome))
	return 0
}

// checkReport checks every part of the report before orka opens the Run Record, and returns every problem at once.
func checkReport(runID, outcomeText, summary string, links []string) (orkarun.Run, error) {
	var problems []error
	if runID == "" {
		problems = append(problems, errors.New("no Run: give --run, or run orka report from the Worker's command, where ORKA_RUN is set"))
	} else if _, _, _, err := orkarun.ParseID(runID); err != nil {
		problems = append(problems, err)
	}
	outcome, err := orkarun.ParseOutcome(outcomeText)
	if outcomeText == "" {
		err = errors.New("no outcome: give --outcome done or --outcome failed")
	}
	if err != nil {
		problems = append(problems, err)
	}
	if len(summary) > maxSummary {
		problems = append(problems, fmt.Errorf("the summary has %d bytes: the maximum is %d", len(summary), maxSummary))
	}
	if len(links) > maxLinks {
		problems = append(problems, fmt.Errorf("the report has %d links: the maximum is %d", len(links), maxLinks))
	}
	for _, link := range links {
		if len(link) > maxLinkLength {
			problems = append(problems, fmt.Errorf("a link has %d bytes: the maximum is %d", len(link), maxLinkLength))
			continue
		}
		if err := checkLink(link); err != nil {
			problems = append(problems, err)
		}
	}
	return orkarun.Run{Outcome: outcome, Summary: summary, Links: links}, errors.Join(problems...)
}

// checkLink accepts only an http or https address with a host, and no spaces or control characters.
func checkLink(link string) error {
	bad := fmt.Errorf("link %q is not an http or https address", link)
	if strings.ContainsFunc(link, func(character rune) bool { return character <= ' ' || character == 0x7f }) {
		return bad
	}
	address, err := url.Parse(link)
	if err != nil || (address.Scheme != "http" && address.Scheme != "https") || address.Host == "" {
		return bad
	}
	return nil
}

// reportProject gives ORKA_PROJECT, so a command that changed folder still finds its project, or else the current folder.
func reportProject() (string, error) {
	if projectFolder := os.Getenv(worker.ProjectVariable); projectFolder != "" {
		return projectFolder, nil
	}
	projectFolder, err := os.Getwd()
	if err != nil {
		return "", fmt.Errorf("cannot find the current folder: %w", err)
	}
	return projectFolder, nil
}
