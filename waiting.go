package main

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	orkarun "github.com/jasondilworth56/orka/internal/run"
	"github.com/jasondilworth56/orka/internal/safetext"
	// main has its own task function.
	orkatask "github.com/jasondilworth56/orka/internal/task"
)

// waiting lists the human Runs that wait for a person: orka waiting
// It reads only the Source and takes no lock file, so it works on any machine, while the loop runs elsewhere.
func waiting(args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 {
		return refuse(stderr, errors.New("orka waiting takes no arguments"))
	}
	_, loaded, opened, err := commandSource()
	if err != nil {
		return refuse(stderr, err)
	}
	tasks, _, err := opened.ListTasks()
	if err != nil {
		return refuse(stderr, err)
	}
	runs, recordErrors, err := opened.ListRuns()
	if err != nil {
		return refuse(stderr, err)
	}
	// A Run Record that orka cannot read can be a human Run that waits, so the person must know of it.
	for _, recordError := range recordErrors {
		_, _ = fmt.Fprintln(stderr, "orka: cannot read "+safetext.Escape(recordError.Error()))
	}

	var waits []orkarun.Run
	for _, listed := range runs {
		if listed.State == orkarun.Waiting && loaded.HumanStep(listed.Step) {
			waits = append(waits, listed)
		}
	}
	if len(waits) == 0 {
		_, _ = fmt.Fprintln(stdout, "orka: no human Run waits")
		return 0
	}
	slices.SortFunc(waits, compareRuns)
	titles := make(map[string]string, len(tasks))
	for _, listed := range tasks {
		titles[listed.ID] = listed.Title
	}
	for _, humanRun := range waits {
		_, _ = fmt.Fprintln(stdout, waitingLine(humanRun, titles[humanRun.TaskID]))
	}
	_, _ = fmt.Fprintln(stdout, "End a Run with: orka report --run <run> --outcome done|failed [--summary <text>]")
	return 0
}

// waitingLine gives the Run ID, the title of its Task and when the Run started.
func waitingLine(humanRun orkarun.Run, title string) string {
	return safetext.Escape(humanRun.ID) + "  " + safetext.Escape(title) + "  (waiting since " + humanRun.Started.Local().Format("2006-01-02 15:04") + ")"
}

// compareRuns orders Runs by Task ID, as the loop orders Tasks, then by Run ID.
func compareRuns(first, second orkarun.Run) int {
	if byTask := orkatask.CompareIDs(first.TaskID, second.TaskID); byTask != 0 {
		return byTask
	}
	return strings.Compare(first.ID, second.ID)
}
