package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	orkarun "github.com/jasondilworth56/orka/internal/run"
	"github.com/jasondilworth56/orka/internal/safetext"
)

// earlierRuns prints the Runs that started before a Run on the same Task, with their Outcomes, summaries and links: orka runs [--run <id>]
// The agent's own Run is the Run of ORKA_RUN. The command reads only the Source and takes no lock file, so it works while the loop runs.
func earlierRuns(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("orka runs", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	runFlag := flags.String("run", "", "")
	if err := flags.Parse(args); err != nil {
		return refuse(stderr, err)
	}
	if flags.NArg() > 0 {
		return refuse(stderr, errors.New("orka runs takes only the flag --run"))
	}
	runID, err := resolveRun(*runFlag)
	if err != nil {
		return refuse(stderr, err)
	}
	_, _, opened, err := commandSource()
	if err != nil {
		return refuse(stderr, err)
	}
	listed, recordErrors, err := opened.ListRuns()
	if err != nil {
		return refuse(stderr, err)
	}
	// A Run Record that orka cannot read can be an earlier Run, so the agent must know of it.
	for _, recordError := range recordErrors {
		_, _ = fmt.Fprintln(stderr, "orka: cannot read "+safetext.Escape(recordError.Error()))
	}
	var current orkarun.Run
	for _, candidate := range listed {
		if candidate.ID == runID {
			current = candidate
		}
	}
	if current.ID == "" {
		return refuse(stderr, fmt.Errorf("no Run %s in the Source", runID))
	}
	earlier := orkarun.EarlierRuns(listed, current)
	if len(earlier) == 0 {
		_, _ = fmt.Fprintln(stdout, "orka: no earlier Run on the Task "+safetext.Escape(current.TaskID))
		return 0
	}
	for _, earlierRun := range earlier {
		_, _ = fmt.Fprint(stdout, describeRun(earlierRun))
	}
	return 0
}

// describeRun gives one Run as text: a heading, then its links, its failure and its summary, which is the Run's output.
func describeRun(described orkarun.Run) string {
	var text strings.Builder
	text.WriteString("## " + safetext.Escape(described.ID) + " (" + safetext.Escape(described.Step) + " by " + safetext.Escape(described.Worker) + "): " + described.State.String())
	if described.Outcome != "" {
		text.WriteString(", outcome " + string(described.Outcome))
	}
	text.WriteString("\n")
	for _, link := range described.Links {
		text.WriteString("Link: " + safetext.Escape(link) + "\n")
	}
	if described.Failure != "" {
		text.WriteString("Failure: " + escapeLines(described.Failure) + "\n")
	}
	if described.Summary != "" {
		text.WriteString("\n" + escapeLines(described.Summary) + "\n")
	}
	return text.String() + "\n"
}

// escapeLines escapes each line of a text, so that a multi-line summary keeps its lines.
func escapeLines(text string) string {
	lines := strings.Split(text, "\n")
	for index, line := range lines {
		lines[index] = safetext.Escape(line)
	}
	return strings.Join(lines, "\n")
}
