package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"charm.land/huh/v2"
	"github.com/charmbracelet/x/term"
	"go.yaml.in/yaml/v3"

	"github.com/jasondilworth56/orka/internal/github"
	"github.com/jasondilworth56/orka/internal/gittrack"
	"github.com/jasondilworth56/orka/internal/harness"
	"github.com/jasondilworth56/orka/internal/prompt"
	"github.com/jasondilworth56/orka/internal/safefile"
	"github.com/jasondilworth56/orka/internal/settings"
)

const (
	settingsFile = ".orka/settings.yaml"
	// schemaComment is the first line of the settings file. It points an editor at the schema (ADR 0033).
	schemaComment = "# yaml-language-server: $schema=schema.json\n"
	tasksFolder   = ".tasks"
)

// The answers that the form gives for the Worker of one Step.
const (
	workerHuman   = "human"
	workerAgent   = "agent"
	workerPair    = "pair"
	workerProgram = "program"
)

// stepAnswer is what the person chose for one Step. The Step has the name of its Step Kind.
type stepAnswer struct {
	Kind   string
	Worker string
	// Command is the shell command of a program Worker.
	Command string
}

// answers is everything that the form asks.
type answers struct {
	Source     settings.Source
	BaseBranch string
	// Harness runs each agent Worker.
	Harness string
	Steps   []stepAnswer
}

// findings is what orka finds by itself before it asks.
type findings struct {
	Source     settings.Source
	BaseBranch string
	Harnesses  []string
}

// initProject asks questions in a form and writes .orka/settings.yaml: orka init.
func initProject(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) > 0 {
		return refuse(stderr, errors.New("orka init takes no arguments"))
	}
	projectFolder, err := os.Getwd()
	if err != nil {
		return refuse(stderr, fmt.Errorf("cannot find the current folder: %w", err))
	}
	if _, err := os.Lstat(filepath.Join(projectFolder, settingsFile)); err == nil || !errors.Is(err, fs.ErrNotExist) {
		return refuse(stderr, fmt.Errorf("%s already exists: orka init does not change it", settingsFile))
	}
	if !isTerminal(stdin) || !isTerminal(stdout) {
		return refuse(stderr, errors.New("orka init asks questions, so it needs a terminal for input and output"))
	}
	found := findings{
		Source:     findSource(projectFolder),
		BaseBranch: findBaseBranch(projectFolder),
		Harnesses:  installedHarnesses(harness.Known),
	}
	chosen, err := askQuestions(found, stdin, stdout)
	if errors.Is(err, huh.ErrUserAborted) {
		return refuse(stderr, errors.New("orka init stopped: it wrote nothing"))
	}
	if err != nil {
		return refuse(stderr, err)
	}
	if err := writeSettings(projectFolder, buildSettings(chosen)); err != nil {
		return refuse(stderr, err)
	}
	if _, err := settings.Load(projectFolder); err != nil {
		return refuse(stderr, fmt.Errorf("orka wrote settings that its own start-up check refuses:\n%w", err))
	}
	_, _ = fmt.Fprintln(stdout, "orka: wrote "+settingsFile+" and .orka/schema.json")
	if chosen.Source.Kind == "github" {
		_, _ = fmt.Fprintln(stdout, "orka: a GitHub Source needs a token or a GitHub App: run gh auth login, or orka sign-in github-app")
	}
	_, _ = fmt.Fprintln(stdout, "orka: to start, run orka")
	return 0
}

// isTerminal reports whether stream is a terminal.
func isTerminal(stream any) bool {
	file, isFile := stream.(*os.File)
	return isFile && term.IsTerminal(file.Fd())
}

// findSource gives a GitHub Source if git remote origin of the project is a GitHub repo, and a Markdown Source if not.
func findSource(projectFolder string) settings.Source {
	if repo, err := github.RepoFromRemote(projectFolder); err == nil {
		return settings.Source{Kind: "github", Repo: repo}
	}
	return settings.Source{Kind: "markdown"}
}

// findBaseBranch gives the default branch of git remote origin, or else the current branch, or else nothing.
func findBaseBranch(projectFolder string) string {
	if name, err := originHead(projectFolder); err == nil {
		return name
	}
	output, err := gittrack.Command(projectFolder, "symbolic-ref", "--short", "HEAD").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(output))
}

// installedHarnesses gives the names of the Harnesses whose program is on the PATH.
func installedHarnesses(known []harness.Harness) []string {
	var installed []string
	for _, candidate := range known {
		if _, err := exec.LookPath(candidate.Program); err == nil {
			installed = append(installed, candidate.Name)
		}
	}
	return installed
}

// noHarnessMessage tells the person which programs to install so that an agent can do a Step.
func noHarnessMessage(known []harness.Harness) string {
	programs := make([]string, 0, len(known))
	for _, candidate := range known {
		programs = append(programs, candidate.Program)
	}
	return "orka: no Harness is on the PATH, so an agent cannot do a Step. To use agents, install " +
		strings.Join(programs, " or ") + " and run orka init again."
}

// askQuestions runs the form. What orka found is the first choice of each question.
func askQuestions(found findings, stdin io.Reader, stdout io.Writer) (answers, error) {
	chosen := answers{Source: found.Source, BaseBranch: found.BaseBranch}
	if found.Source.Kind == "github" {
		if err := askSource(&chosen.Source, found.Source.Repo, stdin, stdout); err != nil {
			return answers{}, err
		}
	} else {
		_, _ = fmt.Fprintln(stdout, "orka: git remote origin is not a GitHub repo, so the Source is the Markdown files in the "+tasksFolder+" folder.")
	}
	if err := askBaseBranch(&chosen.BaseBranch, stdin, stdout); err != nil {
		return answers{}, err
	}
	kinds, err := askStepKinds(defaultStepKinds(found.Source.Kind == "github"), stdin, stdout)
	if err != nil {
		return answers{}, err
	}
	if len(found.Harnesses) == 0 {
		_, _ = fmt.Fprintln(stdout, noHarnessMessage(harness.Known))
	} else {
		chosen.Harness = found.Harnesses[0]
	}
	chosen.Steps, err = askWorkers(kinds, found.Harnesses, &chosen.Harness, stdin, stdout)
	return chosen, err
}

// askSource lets the person choose between the GitHub repo that orka found and a Markdown Source.
func askSource(source *settings.Source, repo string, stdin io.Reader, stdout io.Writer) error {
	kind := source.Kind
	form := huh.NewForm(huh.NewGroup(
		huh.NewSelect[string]().
			Title("Where do the Tasks live?").
			Options(
				huh.NewOption("GitHub issues in "+repo, "github"),
				huh.NewOption("Markdown files in the "+tasksFolder+" folder", "markdown"),
			).
			Value(&kind),
	)).WithInput(stdin).WithOutput(stdout)
	if err := form.Run(); err != nil {
		return err
	}
	source.Kind = kind
	if kind == "markdown" {
		source.Repo = ""
	}
	return nil
}

// askBaseBranch lets the person keep the Base Branch that orka found, or give another.
func askBaseBranch(baseBranch *string, stdin io.Reader, stdout io.Writer) error {
	return huh.NewForm(huh.NewGroup(
		huh.NewInput().
			Title("Which branch does each Task Branch start from?").
			Description("orka starts each Task Branch from this branch, and rebases the Task Branch onto it.").
			Validate(settings.CheckBranchName).
			Value(baseBranch),
	)).WithInput(stdin).WithOutput(stdout).Run()
}

// stepKindChoices are the Step Kinds that the form offers, in the order of prompt.Kinds. It leaves out the unblock Step,
// which needs a loop maximum that the form does not ask.
func stepKindChoices() []string {
	return slices.DeleteFunc(slices.Clone(prompt.Kinds), func(kind string) bool { return kind == prompt.Unblock })
}

// defaultStepKinds are the Step Kinds that the form chooses before the person changes them (ADRs 0028 and 0042).
// A pull request Step needs a code host, so the form chooses it only for a GitHub remote.
func defaultStepKinds(gitHubRemote bool) []string {
	kinds := []string{"build", prompt.Rebase}
	if gitHubRemote {
		kinds = append(kinds, prompt.PullRequest)
	}
	return kinds
}

// askStepKinds asks which Steps the project has, and gives them in the order of prompt.Kinds.
func askStepKinds(defaults []string, stdin io.Reader, stdout io.Writer) ([]string, error) {
	var chosen []string
	options := make([]huh.Option[string], 0, len(prompt.Kinds))
	for _, kind := range stepKindChoices() {
		options = append(options, huh.NewOption(kind, kind).Selected(slices.Contains(defaults, kind)))
	}
	form := huh.NewForm(huh.NewGroup(
		huh.NewMultiSelect[string]().
			Title("Which Steps does each Task go through?").
			Description("The Steps run in this order. Press x to choose a Step.").
			Options(options...).
			Validate(func(picked []string) error {
				if !slices.ContainsFunc(picked, func(kind string) bool { return kind != prompt.Rebase }) {
					return errors.New("choose at least one Step other than rebase")
				}
				return nil
			}).
			Value(&chosen),
	)).WithInput(stdin).WithOutput(stdout)
	if err := form.Run(); err != nil {
		return nil, err
	}
	order := stepKindChoices()
	slices.SortFunc(chosen, func(left, right string) int { return slices.Index(order, left) - slices.Index(order, right) })
	return chosen, nil
}

// workerOptions gives the Workers that the form offers. Without a Harness, it offers no agent.
func workerOptions(withAgents bool) []huh.Option[string] {
	var options []huh.Option[string]
	if withAgents {
		options = append(options,
			huh.NewOption("An agent works alone", workerAgent),
			huh.NewOption("An agent and a person work together", workerPair),
		)
	}
	return append(options,
		huh.NewOption("A person does it", workerHuman),
		huh.NewOption("A program runs a shell command", workerProgram),
	)
}

// askWorkers asks for the Worker of each Step, and for the command of a program Worker. If two or more Harnesses are
// installed and an agent does a Step, it also asks which Harness runs the agents.
func askWorkers(kinds, harnesses []string, chosenHarness *string, stdin io.Reader, stdout io.Writer) ([]stepAnswer, error) {
	steps := make([]stepAnswer, len(kinds))
	withAgents := len(harnesses) > 0
	var groups []*huh.Group
	for index, kind := range kinds {
		step := &steps[index]
		step.Kind = kind
		step.Worker = workerHuman
		if withAgents {
			step.Worker = workerAgent
		}
		groups = append(groups,
			huh.NewGroup(huh.NewSelect[string]().
				Title("Who does the "+kind+" Step?").
				Options(workerOptions(withAgents)...).
				Value(&step.Worker)),
			huh.NewGroup(huh.NewInput().
				Title("What shell command does the "+kind+" Step run?").
				Validate(func(command string) error {
					if strings.TrimSpace(command) == "" {
						return errors.New("give a command")
					}
					return nil
				}).
				Value(&step.Command)).
				WithHideFunc(func() bool { return step.Worker != workerProgram }),
		)
	}
	if len(harnesses) > 1 {
		groups = append(groups, huh.NewGroup(huh.NewSelect[string]().
			Title("Which Harness runs the agents?").
			Options(huh.NewOptions(harnesses...)...).
			Value(chosenHarness)).
			WithHideFunc(func() bool { return !slices.ContainsFunc(steps, isAgentStep) }))
	}
	if err := huh.NewForm(groups...).WithInput(stdin).WithOutput(stdout).Run(); err != nil {
		return nil, err
	}
	return steps, nil
}

// buildSettings turns the answers into Project Settings. The Steps make one line: each Step needs the Step before it.
// The rebase Step is apart from the line, because orka starts it on a conflict.
// It leaves out the keys that the form does not ask, so each of them keeps its default.
func buildSettings(chosen answers) settings.Settings {
	built := settings.Settings{
		Version:    settings.FormatVersion,
		Source:     settings.Source{Kind: chosen.Source.Kind},
		BaseBranch: chosen.BaseBranch,
		Workers:    map[string]settings.Worker{},
	}
	var previous string
	for _, answer := range chosen.Steps {
		workerName, worker := workerFor(answer, chosen.Harness)
		built.Workers[workerName] = worker
		step := settings.Step{Name: answer.Kind, Kind: stepKindFor(answer), Worker: workerName}
		if answer.Kind == prompt.Rebase {
			built.Steps = append(built.Steps, step)
			continue
		}
		if previous != "" {
			step.Needs = []string{previous}
		}
		built.Steps = append(built.Steps, step)
		previous = step.Name
	}
	return built
}

// workerFor gives the name and the definition of the Worker for a Step. Each program Step has its own Worker,
// because each one has its own command.
func workerFor(answer stepAnswer, harnessName string) (string, settings.Worker) {
	person := answer.Worker == workerPair
	switch answer.Worker {
	case workerAgent, workerPair:
		return answer.Worker, settings.Worker{Kind: "agent", Harness: harnessName, Person: &person}
	case workerProgram:
		return answer.Kind + "-program", settings.Worker{Kind: "program", Command: strings.TrimSpace(answer.Command)}
	}
	return workerHuman, settings.Worker{Kind: "human"}
}

// stepKindFor gives the Step Kind that the settings file needs for a Step. Only an agent Step has one, except triage,
// pull request and rebase, which a human or a program can do too.
func stepKindFor(answer stepAnswer) string {
	if isAgentStep(answer) || answer.Kind == prompt.Triage || answer.Kind == prompt.PullRequest || answer.Kind == prompt.Rebase {
		return answer.Kind
	}
	return ""
}

// isAgentStep reports whether an agent does the Step, alone or with a person.
func isAgentStep(answer stepAnswer) bool {
	return answer.Worker == workerAgent || answer.Worker == workerPair
}

// writeSettings writes the settings file and the schema. A Markdown Source also gets its empty Tasks folder, because
// orka refuses to start without one.
func writeSettings(projectFolder string, built settings.Settings) error {
	content, err := yaml.Marshal(built)
	if err != nil {
		return fmt.Errorf("cannot write the settings: %w", err)
	}
	if err := safefile.MakeFolders(projectFolder, ".orka"); err != nil {
		return err
	}
	if err := safefile.CreateNew(projectFolder, settingsFile, append([]byte(schemaComment), content...), 0o644); err != nil {
		return fmt.Errorf("%s: %w", settingsFile, err)
	}
	if err := settings.WriteSchema(projectFolder); err != nil {
		return fmt.Errorf(".orka/schema.json: %w", err)
	}
	if built.Source.Kind == "markdown" {
		return safefile.MakeFolders(projectFolder, tasksFolder)
	}
	return nil
}
