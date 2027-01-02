package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"

	// main has its own run function.
	"github.com/jasondilworth56/orka/internal/prompt"
	orkarun "github.com/jasondilworth56/orka/internal/run"
	"github.com/jasondilworth56/orka/internal/runbranch"
	"github.com/jasondilworth56/orka/internal/safetext"
	"github.com/jasondilworth56/orka/internal/settings"
	"github.com/jasondilworth56/orka/internal/source"
	"github.com/jasondilworth56/orka/internal/taskbranch"
	"github.com/jasondilworth56/orka/internal/worker"
)

// The Run Record must stay under the 1 MiB that orka reads, with room for its other fields.
const (
	maxSummary    = 64 << 10
	maxLinks      = 20
	maxLinkLength = 2 << 10
)

// report ends one Run, of a Worker or of a person: orka report --run <id> --outcome done|failed [--summary <text>] [--link <url>]...
// The Worker's command finds its Run in ORKA_RUN and the project in ORKA_PROJECT, so it can leave out --run and run from any folder.
// It reads only the Run Record and takes no lock file, so it works while the loop runs and when it does not.
func report(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("orka report", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	runFlag := flags.String("run", "", "")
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

	runID, err := resolveRun(*runFlag)
	if err != nil {
		return refuse(stderr, err)
	}
	reported, err := checkReport(runID, *outcomeText, *summary, links)
	if err != nil {
		return refuse(stderr, err)
	}
	projectFolder, loaded, opened, err := commandSource()
	if err != nil {
		return refuse(stderr, err)
	}
	if err := checkStepReport(loaded, runID, reported); err != nil {
		return refuse(stderr, err)
	}
	if err := checkRunBranch(projectFolder, loaded, runID, reported.Outcome); err != nil {
		return refuse(stderr, err)
	}
	if err := endRun(opened, loaded, runID, reported); err != nil {
		return refuse(stderr, err)
	}
	_, _ = fmt.Fprintln(stdout, "orka: Run "+safetext.Escape(runID)+" ended with the outcome "+string(reported.Outcome))
	return 0
}

// endRun writes a checked report to the Run Record, if the Run is Running or is a human Run that waits.
// orka report and the board's key both end a Run here, so the two give the same Run Record.
func endRun(opened source.Source, loaded settings.Settings, runID string, reported orkarun.Run) error {
	return opened.UpdateRun(runID, func(changed *orkarun.Run) error {
		humanWaits := changed.State == orkarun.Waiting && loaded.HumanStep(changed.Step)
		switch {
		case humanWaits:
		case changed.State == orkarun.Waiting:
			return fmt.Errorf("the Run %s waits for the answer to its Question: record the answer first with orka question answer", changed.ID)
		case changed.State != orkarun.Running:
			return fmt.Errorf("the Run %s has already ended (%s): orka report ends only a Running Run or a waiting human Run", changed.ID, changed.State)
		}
		changed.State, changed.Outcome, changed.Summary, changed.Links, changed.Ended = orkarun.Done, reported.Outcome, reported.Summary, reported.Links, time.Now()
		return nil
	})
}

// boardReport gives the board a way to end a human Run with an Outcome, through the same checks and writes as orka report.
// It opens its own Source for each report, as orka report does, so it shares nothing with the loop.
func boardReport(projectFolder string, loaded settings.Settings) func(runID string, outcome orkarun.Outcome) error {
	return func(runID string, outcome orkarun.Outcome) error {
		reported, err := checkReport(runID, string(outcome), "", nil)
		if err != nil {
			return err
		}
		if err := checkBoardCanReport(loaded, runID, outcome); err != nil {
			return err
		}
		if err := checkStepReport(loaded, runID, reported); err != nil {
			return err
		}
		opened, err := openSource(projectFolder, loaded)
		if err != nil {
			return err
		}
		return endRun(opened, loaded, runID, reported)
	}
}

// checkBoardCanReport refuses a done pull request Run, which needs a link that the board cannot take, and gives the command that ends it.
func checkBoardCanReport(loaded settings.Settings, runID string, outcome orkarun.Outcome) error {
	_, step, _, err := orkarun.ParseID(runID)
	if err != nil {
		return err
	}
	if loaded.StepKind(step) == prompt.PullRequest && outcome == orkarun.OutcomeDone {
		return fmt.Errorf("the Step %s opens a pull request, and the board cannot take its address: run orka report --run %s --outcome done --link <pull request address>", step, runID)
	}
	return nil
}

// checkReport checks every part of the report before orka opens the Run Record, and returns every problem at once.
func checkReport(runID, outcomeText, summary string, links []string) (orkarun.Run, error) {
	var problems []error
	if _, _, _, err := orkarun.ParseID(runID); err != nil {
		problems = append(problems, err)
	}
	outcome, err := orkarun.ParseOutcome(outcomeText)
	if outcomeText == "" {
		err = errors.New("no outcome: give --outcome with an Outcome of the Step")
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

// checkStepReport refuses an Outcome that the Run's Step does not have, and a done pull request Run with no link.
// The Step Kind comes from the Project Settings, not from the Run Record, which an agent can edit.
func checkStepReport(loaded settings.Settings, runID string, reported orkarun.Run) error {
	_, step, _, err := orkarun.ParseID(runID)
	if err != nil {
		return err
	}
	if outcomes := loaded.StepOutcomes(step); !slices.Contains(outcomes, reported.Outcome) {
		return fmt.Errorf("the Step %s has no outcome %s: use %s", step, reported.Outcome, orkarun.ListOutcomes(outcomes))
	}
	if loaded.StepKind(step) == prompt.PullRequest && reported.Outcome == orkarun.OutcomeDone && len(reported.Links) == 0 {
		return fmt.Errorf("the Step %s opens a pull request: give its address with --link", step)
	}
	return nil
}

// checkRunBranch refuses a report whose Run Branch would join, but rewrote the Task Branch and lost a later join.
// The agent is still in its session, so it can get those commits back and report again. The loop checks the same at the join.
func checkRunBranch(projectFolder string, loaded settings.Settings, runID string, outcome orkarun.Outcome) error {
	if outcome == orkarun.OutcomeFailed || !runbranch.Exists(projectFolder, runID) {
		return nil
	}
	taskID, _, _, err := orkarun.ParseID(runID)
	if err != nil {
		return err
	}
	taskBranch, err := taskbranch.Find(projectFolder, loaded.Source, taskID)
	if err != nil || taskBranch == "" {
		return err
	}
	rewrites, err := runbranch.Rewrites(projectFolder, runID)
	if err != nil || !rewrites {
		return err
	}
	lost, err := runbranch.LostJoins(projectFolder, runID, "refs/heads/"+taskBranch)
	if err != nil || len(lost) == 0 {
		return err
	}
	start, err := runbranch.StartCommit(projectFolder, runID)
	if err != nil {
		return err
	}
	return fmt.Errorf("%w: %s. Get them back with git cherry-pick %s..%s in the Worktree, then report again",
		runbranch.ErrLosesJoins, strings.Join(lost, ", "), start, taskBranch)
}

// checkLink accepts only an http or https address with a host, and no spaces or control characters.
func checkLink(link string) error {
	bad := fmt.Errorf("link %q is not an http or https address", link)
	if strings.ContainsFunc(link, func(character rune) bool { return character == ' ' || safetext.IsUnsafe(character) }) {
		return bad
	}
	address, err := url.Parse(link)
	if err != nil || (address.Scheme != "http" && address.Scheme != "https") || address.Host == "" {
		return bad
	}
	return nil
}

// resolveRun gives the Run that a command changes: ORKA_RUN, which orka set for the Worker, or --run outside a Worker.
// Inside a Worker, a different --run is refused, so an agent that a Task misleads cannot end another Task's Run.
func resolveRun(runFlag string) (string, error) {
	fromWorker, inWorker := os.LookupEnv(worker.RunVariable)
	// An empty ORKA_RUN still means a Worker, so ORKA_RUN= cannot turn the check off.
	switch {
	case inWorker && runFlag != "" && runFlag != fromWorker:
		return "", fmt.Errorf("this command runs in the Run %q, so it cannot change the Run %s", fromWorker, runFlag)
	case inWorker && fromWorker == "":
		return "", errors.New("ORKA_RUN is set but empty: run the command as orka gave it to the Worker")
	case inWorker:
		return fromWorker, nil
	case runFlag != "":
		return runFlag, nil
	}
	return "", errors.New("no Run: give --run, or run the command from the Worker, where ORKA_RUN is set")
}

// commandProject gives ORKA_PROJECT, so a command that changed folder still finds its project, or else the current folder.
func commandProject() (string, error) {
	if projectFolder := os.Getenv(worker.ProjectVariable); projectFolder != "" {
		return projectFolder, nil
	}
	projectFolder, err := os.Getwd()
	if err != nil {
		return "", fmt.Errorf("cannot find the current folder: %w", err)
	}
	return projectFolder, nil
}
