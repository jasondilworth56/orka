// Package settings reads and checks the Project Settings in .orka/settings.yaml.
package settings

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"go.yaml.in/yaml/v3"

	"github.com/jasondilworth56/orka/internal/prompt"
	"github.com/jasondilworth56/orka/internal/run"
	"github.com/jasondilworth56/orka/internal/safefile"
	"github.com/jasondilworth56/orka/internal/strictyaml"
	"github.com/jasondilworth56/orka/internal/task"
)

// FormatVersion is the only settings format that this orka reads.
const FormatVersion = 1

const (
	// DefaultInterval is the time between two passes of the loop when the settings give none.
	DefaultInterval = 30 * time.Second
	// MinInterval stops a typo such as 30ms from making orka read the Source without a pause.
	MinInterval = 5 * time.Second
	// DefaultMaxAgentRuns keeps the bill and the rate limits small for a project that gives no maximum.
	DefaultMaxAgentRuns = 2
	// DefaultBackToMax is how many times a "back to" rule sends the Task back when its settings give no maximum.
	DefaultBackToMax = 2
)

// A Worker or Step name becomes part of a Run ID and a file name, so it follows the Task ID rule.
var nameRule = regexp.MustCompile(`^` + task.IDPattern + `$`)

var harnessChoices = strings.Join(Harnesses, " or ")

const nameRuleText = "use lower-case letters, digits and hyphens, and start with a letter or digit"

const (
	orkaFolder   = ".orka"
	settingsPath = ".orka/settings.yaml"
	maxFileSize  = 1 << 20
)

var errEmpty = fmt.Errorf("the file is empty: add version: %d as the first line", FormatVersion)

// Settings are the Project Settings of one project.
type Settings struct {
	Version int `yaml:"version"`
	// IntervalText is the interval as written. Load reads it into Interval.
	IntervalText string        `yaml:"interval,omitempty"`
	Interval     time.Duration `yaml:"-"`
	// Debug makes orka write a log file of each Run's output.
	Debug bool `yaml:"debug,omitempty"`
	// MaxAgentRuns is the maximum of agent Runs at the same time. If it is nil, AgentRunMaximum gives the default.
	MaxAgentRuns *int `yaml:"max_agent_runs,omitempty"`
	// Routing false turns Routing off for this project. A project cannot turn it on: only the User Settings can.
	Routing *bool  `yaml:"routing,omitempty"`
	Source  Source `yaml:"source"`
	// BaseBranch is the Base Branch. If it is empty, orka uses the repo's default branch.
	BaseBranch string            `yaml:"base_branch,omitempty"`
	Workers    map[string]Worker `yaml:"workers"`
	Steps      []Step            `yaml:"steps"`
}

// AgentRunMaximum gives the maximum of agent Runs at the same time, or DefaultMaxAgentRuns if the settings give none.
func (loaded Settings) AgentRunMaximum() int {
	if loaded.MaxAgentRuns == nil {
		return DefaultMaxAgentRuns
	}
	return *loaded.MaxAgentRuns
}

// RoutingOff reports whether the settings turn Routing off for this project.
func (loaded Settings) RoutingOff() bool {
	return loaded.Routing != nil && !*loaded.Routing
}

// MergeQueue is the Worker kind of the Merge Queue, which orka runs itself.
const MergeQueue = "merge-queue"

// Worker is one named Worker: a program that runs a shell command, an agent in a Harness, a human, or the Merge Queue.
type Worker struct {
	Kind string `yaml:"kind"`
	// Command is for a program Worker only.
	Command string `yaml:"command,omitempty"`
	// Harness is for an agent Worker only.
	Harness string `yaml:"harness,omitempty"`
	// Person says whether a person joins an agent Worker, which makes it a HITL Worker. An agent Worker must give it.
	// A Task Mode wins over it: see PersonJoins.
	Person *bool `yaml:"person,omitempty"`
}

// HasPerson reports whether a person joins the Worker.
func (worker Worker) HasPerson() bool {
	return worker.Person != nil && *worker.Person
}

// Step is one Step, with the name of the Worker that does it.
type Step struct {
	Name string `yaml:"name"`
	// Kind is the Step Kind, which gives an agent its default prompt. Only a Step whose Worker is an agent has one,
	// except triage, pull-request, rebase and unblock, which any Step can have.
	Kind   string `yaml:"kind,omitempty"`
	Worker string `yaml:"worker"`
	// Needs names the Steps that must be Done before this Step starts.
	Needs []string `yaml:"needs,omitempty"`
	// Outcomes is the list as written. If it is nil, the Step gets the Outcomes of its Step Kind.
	Outcomes StepOutcomes `yaml:"outcomes,omitempty"`
	// OnlyWithLabel is a Task Label. If it is set, the Step runs only for a Task that has the label (ADR 0047).
	// It is a pointer, so the check can refuse an empty label and not read it as no label.
	OnlyWithLabel *string `yaml:"only_with_label,omitempty"`
}

// SkipsTask reports whether the Step has a label condition that the Task does not meet.
func (step Step) SkipsTask(candidate task.Task) bool {
	return step.OnlyWithLabel != nil && !candidate.HasLabel(*step.OnlyWithLabel)
}

// Rule says what the loop does after a Run ends with an Outcome.
type Rule string

const (
	// RuleNext lets the Steps that need this Step start.
	RuleNext Rule = "next"
	// RuleStop makes the Task Not Done, with the Outcome as the Not Done Reason.
	RuleStop Rule = "stop"
	// RuleBack sends the Task back to an earlier Step, which runs again with every Step that needs it.
	RuleBack Rule = "back"
)

// backToKey is the key of a "back to" rule, such as changes-needed: {back to: build}.
const backToKey = "back to"

// maxKey is the optional key of a "back to" rule that gives its maximum, such as {back to: build, max: 2}.
const maxKey = "max"

// StepOutcome is one Outcome of a Step, with its rule.
type StepOutcome struct {
	Name run.Outcome
	Rule Rule
	// BackTo is the Step that the Task goes back to, for RuleBack only.
	BackTo string
	// Max is how many times the rule sends the Task back, for RuleBack only. Zero means DefaultBackToMax.
	Max int
}

// StepOutcomes is the outcomes list of a Step, as written.
type StepOutcomes []StepOutcome

// maxOutcomes is the number of keys, 1 to 9, that the board gives to the Outcomes of a Step.
const maxOutcomes = 9

// UnmarshalYAML reads each item as a plain name with its default rule, or as a map of one name to its rule.
// The rule is next, stop, or a map such as {back to: build}. The start-up check checks the names and the rules.
func (outcomes *StepOutcomes) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind != yaml.SequenceNode {
		return &yaml.TypeError{Errors: []string{fmt.Sprintf("line %d: outcomes must be a list of Outcome names", node.Line)}}
	}
	read := StepOutcomes{}
	var problems []string
	for _, item := range node.Content {
		switch {
		case item.Kind == yaml.ScalarNode:
			read = append(read, StepOutcome{Name: run.Outcome(item.Value), Rule: defaultRule(run.Outcome(item.Value))})
		case item.Kind == yaml.MappingNode && len(item.Content) == 2 && item.Content[0].Kind == yaml.ScalarNode && item.Content[1].Kind == yaml.ScalarNode:
			read = append(read, StepOutcome{Name: run.Outcome(item.Content[0].Value), Rule: Rule(item.Content[1].Value)})
		case item.Kind == yaml.MappingNode && len(item.Content) == 2 && item.Content[0].Kind == yaml.ScalarNode && item.Content[1].Kind == yaml.MappingNode:
			target, limit, problem := readBackTo(item.Content[1])
			if problem != "" {
				problems = append(problems, problem)
				continue
			}
			read = append(read, StepOutcome{Name: run.Outcome(item.Content[0].Value), Rule: RuleBack, BackTo: target, Max: limit})
		default:
			problems = append(problems, fmt.Sprintf("line %d: an Outcome is a name, or one name and its rule, such as approved: next", item.Line))
		}
	}
	if problems != nil {
		return &yaml.TypeError{Errors: problems}
	}
	*outcomes = read
	return nil
}

// readBackTo reads a rule such as {back to: build} or {back to: build, max: 2}. It gives the Step name and the maximum,
// which is zero when the rule gives none, or a problem if the map is not that form.
func readBackTo(rule *yaml.Node) (string, int, string) {
	target := valueOf(rule, backToKey)
	limit := valueOf(rule, maxKey)
	keys := len(rule.Content) / 2
	shapeProblem := fmt.Sprintf("line %d: a rule that is a map has one key, back to, with a Step name, such as {back to: build}, or also max, such as {back to: build, max: 2}", rule.Line)
	if target == nil || target.Kind != yaml.ScalarNode || keys > 2 || (keys == 2 && limit == nil) {
		return "", 0, shapeProblem
	}
	if limit == nil {
		return target.Value, 0, ""
	}
	number, err := strconv.Atoi(limit.Value)
	if limit.Kind != yaml.ScalarNode || err != nil || number < 1 {
		return "", 0, fmt.Sprintf("line %d: max is a whole number of 1 or more, such as max: 2", limit.Line)
	}
	return target.Value, number, ""
}

// defaultRule gives the rule of an Outcome written as a plain name: done and resolved go on, and every other Outcome stops.
func defaultRule(outcome run.Outcome) Rule {
	if outcome == run.OutcomeDone || outcome == run.OutcomeResolved {
		return RuleNext
	}
	return RuleStop
}

// StepWorker gives the Worker of the named Step, from the settings and not from a Run Record, which an agent can edit.
func (loaded Settings) StepWorker(stepName string) (Worker, bool) {
	for _, step := range loaded.Steps {
		if step.Name == stepName {
			worker, known := loaded.Workers[step.Worker]
			return worker, known
		}
	}
	return Worker{}, false
}

// StepKind gives the Step Kind of the named Step, from the settings and not from a Run Record, which an agent can edit.
func (loaded Settings) StepKind(stepName string) string {
	for _, step := range loaded.Steps {
		if step.Name == stepName {
			return step.Kind
		}
	}
	return ""
}

// HasStepKind reports whether a Step of the project has the Step Kind.
func (loaded Settings) HasStepKind(kind string) bool {
	return slices.ContainsFunc(loaded.Steps, func(step Step) bool { return step.Kind == kind })
}

// StepOutcomes gives the Outcomes that a Run of the named Step can end with, in order, with failed at the end.
func (loaded Settings) StepOutcomes(stepName string) []run.Outcome {
	list := stepOutcomeList(loaded.step(stepName))
	names := make([]run.Outcome, len(list))
	for index, outcome := range list {
		names[index] = outcome.Name
	}
	return names
}

// OutcomeRule gives the rule of an Outcome of the named Step. An Outcome that is not on the list gives RuleStop, so a
// Run Record whose Outcome the settings no longer list stops the Task and does not let it go on by mistake.
func (loaded Settings) OutcomeRule(stepName string, outcome run.Outcome) Rule {
	for _, listed := range stepOutcomeList(loaded.step(stepName)) {
		if listed.Name == outcome {
			return listed.Rule
		}
	}
	return RuleStop
}

// BackToTarget gives the Step that an Outcome of the named Step sends the Task back to, if its rule is RuleBack.
func (loaded Settings) BackToTarget(stepName string, outcome run.Outcome) (string, bool) {
	for _, listed := range stepOutcomeList(loaded.step(stepName)) {
		if listed.Name == outcome && listed.Rule == RuleBack {
			return listed.BackTo, true
		}
	}
	return "", false
}

// BackToMaximum gives how many times the named Step's back to Outcome sends the Task back, or DefaultBackToMax if its rule
// gives no maximum. It gives zero for an Outcome that is not a back to rule.
func (loaded Settings) BackToMaximum(stepName string, outcome run.Outcome) int {
	for _, listed := range stepOutcomeList(loaded.step(stepName)) {
		if listed.Name == outcome && listed.Rule == RuleBack {
			if listed.Max == 0 {
				return DefaultBackToMax
			}
			return listed.Max
		}
	}
	return 0
}

// step gives the named Step, or an empty Step if the settings have no Step with that name.
func (loaded Settings) step(stepName string) Step {
	for _, step := range loaded.Steps {
		if step.Name == stepName {
			return step
		}
	}
	return Step{}
}

// stepOutcomeList gives the Outcomes of a Step with their rules: its own list or its Step Kind's, with failed at the end.
func stepOutcomeList(step Step) []StepOutcome {
	list := slices.Clone(step.Outcomes)
	if list == nil {
		for _, outcome := range run.OutcomesFor(step.Kind) {
			list = append(list, StepOutcome{Name: outcome, Rule: defaultRule(outcome)})
		}
	}
	if !slices.ContainsFunc(list, func(listed StepOutcome) bool { return listed.Name == run.OutcomeFailed }) {
		list = append(list, StepOutcome{Name: run.OutcomeFailed, Rule: RuleStop})
	}
	return list
}

// AgentHarnesses gives each Harness that the Worker of a Step uses, once. It is empty when no Step uses an agent.
func (loaded Settings) AgentHarnesses() []string {
	var harnesses []string
	for _, step := range loaded.Steps {
		stepWorker := loaded.Workers[step.Worker]
		if stepWorker.Kind == "agent" && !slices.Contains(harnesses, stepWorker.Harness) {
			harnesses = append(harnesses, stepWorker.Harness)
		}
	}
	return harnesses
}

// AgentKinds gives the Step Kind of each Step whose Worker is an agent. It is empty when no Step uses an agent.
func (loaded Settings) AgentKinds() []string {
	var kinds []string
	for _, step := range loaded.Steps {
		if loaded.IsAgent(step.Worker) {
			kinds = append(kinds, step.Kind)
		}
	}
	return kinds
}

// IsAgent reports whether the named Worker is an agent.
func (loaded Settings) IsAgent(workerName string) bool {
	return loaded.Workers[workerName].Kind == "agent"
}

// PersonJoins reports whether a person joins a new Run of the named Worker on a Task with the Task Mode.
// The Task Mode wins over the Worker's person value, and changes only an agent Worker.
func (loaded Settings) PersonJoins(workerName string, mode task.Mode) bool {
	worker := loaded.Workers[workerName]
	if worker.Kind != "agent" {
		return false
	}
	switch mode {
	case task.HITL:
		return true
	case task.AFK:
		return false
	}
	return worker.HasPerson()
}

// HumanStep reports whether the Worker of the named Step is a Human Worker, for whom orka starts nothing.
// It reads the settings and not a Run Record, which anyone with access to the Source can edit.
func (loaded Settings) HumanStep(stepName string) bool {
	stepWorker, _ := loaded.StepWorker(stepName)
	return stepWorker.Kind == "human"
}

// MergeQueueStep reports whether the Worker of the named Step is the Merge Queue, for which orka starts no process.
func (loaded Settings) MergeQueueStep(stepName string) bool {
	stepWorker, _ := loaded.StepWorker(stepName)
	return stepWorker.Kind == MergeQueue
}

// HasMergeQueue reports whether a Step of the project has the Merge Queue as its Worker.
func (loaded Settings) HasMergeQueue() bool {
	return slices.ContainsFunc(loaded.Steps, func(step Step) bool { return loaded.MergeQueueStep(step.Name) })
}

// Source names the kind of Source that holds the project's Tasks.
type Source struct {
	Kind string `yaml:"kind"`
	// Repo is owner/name, for a GitHub Source only. If it is empty, orka reads git remote origin.
	Repo string `yaml:"repo,omitempty"`
}

// RepoPattern is the form of a GitHub repo name. orka puts the name into API paths, so nothing else may pass.
var RepoPattern = regexp.MustCompile(`^[A-Za-z0-9-]{1,39}/[A-Za-z0-9._-]{1,100}$`)

// IsRepo reports whether name is a GitHub repo name that orka can put into an API path.
func IsRepo(name string) bool {
	_, repoName, _ := strings.Cut(name, "/")
	return RepoPattern.MatchString(name) && repoName != "." && repoName != ".."
}

// Load reads .orka/settings.yaml in projectFolder and runs the start-up check.
// It returns every error that it finds, joined, unless the version is bad.
func Load(projectFolder string) (Settings, error) {
	// A missing orka Folder falls through, so the message names the settings file.
	if err := safefile.CheckRealFolder(projectFolder, orkaFolder); err != nil && !errors.Is(err, safefile.ErrNotFound) {
		return Settings{}, fmt.Errorf("%s: %w", settingsPath, err)
	}
	content, err := safefile.ReadRegular(projectFolder, settingsPath, maxFileSize)
	if err != nil {
		return Settings{}, fmt.Errorf("%s: %w", settingsPath, err)
	}

	document, err := readOneDocument(content)
	if err != nil {
		return Settings{}, fmt.Errorf("%s: %w", settingsPath, err)
	}
	if err := checkVersion(document); err != nil {
		return Settings{}, fmt.Errorf("%s: %w", settingsPath, err)
	}

	var loaded Settings
	problems := strictyaml.Decode(content, &loaded)
	// Any problem except an unknown key can leave fields empty, so the check would report problems that are not there.
	if onlyUnknownKeys(problems) {
		problems = append(problems, check(&loaded)...)
	}
	for index, problem := range problems {
		problems[index] = fmt.Errorf("%s: %w", settingsPath, problem)
	}
	return loaded, errors.Join(problems...)
}

// readOneDocument parses content as exactly one YAML document whose top is a map.
func readOneDocument(content []byte) (*yaml.Node, error) {
	decoder := yaml.NewDecoder(bytes.NewReader(content))
	var document yaml.Node
	if err := decoder.Decode(&document); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, errEmpty
		}
		return nil, err
	}
	if len(document.Content) == 0 || document.Content[0].ShortTag() == "!!null" {
		return nil, errEmpty
	}
	var second yaml.Node
	if err := decoder.Decode(&second); !errors.Is(err, io.EOF) {
		return nil, strictyaml.ErrSecondDocument
	}
	top := document.Content[0]
	if top.Kind != yaml.MappingNode {
		return nil, fmt.Errorf("line %d: the settings must be a map of keys, such as version: %d", top.Line, FormatVersion)
	}
	return top, nil
}

// checkVersion refuses settings whose version is missing, is not a whole number or is not FormatVersion.
func checkVersion(top *yaml.Node) error {
	version := valueOf(top, "version")
	if version == nil {
		return fmt.Errorf("no version: add version: %d as the first line", FormatVersion)
	}
	number, err := strconv.ParseInt(version.Value, 0, 64)
	if version.Kind != yaml.ScalarNode || version.ShortTag() != "!!int" || err != nil {
		return fmt.Errorf("line %d: version must be a whole number, such as %d", version.Line, FormatVersion)
	}
	if number > FormatVersion {
		return fmt.Errorf("line %d: settings version %d is newer than this orka reads (%d): upgrade orka", version.Line, number, FormatVersion)
	}
	if number != FormatVersion {
		return fmt.Errorf("line %d: settings version %d is not known: use version: %d", version.Line, number, FormatVersion)
	}
	return nil
}

// valueOf returns the value of key in a YAML map, or nil if the map has no such key.
func valueOf(mapping *yaml.Node, key string) *yaml.Node {
	for index := 0; index+1 < len(mapping.Content); index += 2 {
		if mapping.Content[index].Value == key {
			return mapping.Content[index+1]
		}
	}
	return nil
}

// onlyUnknownKeys reports whether every problem is an unknown key.
func onlyUnknownKeys(problems []error) bool {
	for _, problem := range problems {
		var unknownKey *strictyaml.UnknownKeyError
		if !errors.As(problem, &unknownKey) {
			return false
		}
	}
	return true
}

// check is the part of the start-up check that the YAML decode cannot do. It also fills Interval.
func check(loaded *Settings) []error {
	var problems []error
	problems = append(problems, checkSource(loaded.Source)...)
	problems = append(problems, readInterval(loaded)...)
	if loaded.MaxAgentRuns != nil && *loaded.MaxAgentRuns < 1 {
		problems = append(problems, fmt.Errorf("max_agent_runs %d is less than 1: use 1 or more", *loaded.MaxAgentRuns))
	}
	if loaded.Routing != nil && *loaded.Routing {
		problems = append(problems, errors.New("routing: true cannot turn Routing on: use orka sign-in openrouter, and remove routing from the settings"))
	}
	if loaded.BaseBranch != "" {
		if err := CheckBranchName(loaded.BaseBranch); err != nil {
			problems = append(problems, fmt.Errorf("base_branch: %w", err))
		}
	}
	problems = append(problems, checkWorkers(loaded.Workers)...)
	problems = append(problems, checkSteps(loaded.Steps, loaded.Workers)...)
	return append(problems, checkMergeQueue(loaded.Source, loaded.Workers)...)
}

// checkMergeQueue refuses a Merge Queue in a project whose Source is not GitHub, because it merges GitHub pull requests.
func checkMergeQueue(source Source, workers map[string]Worker) []error {
	var problems []error
	for _, name := range slices.Sorted(maps.Keys(workers)) {
		if workers[name].Kind == MergeQueue && source.Kind != "github" {
			problems = append(problems, fmt.Errorf("workers.%s: the merge queue merges GitHub pull requests, so it needs source kind: github", name))
		}
	}
	return problems
}

// checkSource refuses a Source kind that orka does not know, and a repo that is not owner/name.
func checkSource(source Source) []error {
	switch source.Kind {
	case "markdown":
		if source.Repo != "" {
			return []error{errors.New("source.repo is only for kind: github")}
		}
		return nil
	case "github":
		if source.Repo != "" && !IsRepo(source.Repo) {
			return []error{fmt.Errorf("source.repo %q is not a GitHub repo: use owner/name", source.Repo)}
		}
		return nil
	case "":
		return []error{errors.New("source.kind is missing: use markdown or github")}
	}
	return []error{fmt.Errorf("unknown source.kind %q: use markdown or github", source.Kind)}
}

// branchName is a safe part of git's rules for a branch name. The name goes into an agent's prompt as a command
// argument, so it holds no spaces and no characters that a shell treats in a special way.
var branchName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]{0,199}$`)

// CheckBranchName refuses a branch name that git would not accept, or that could do harm in a command line.
// orka checks every Base Branch with it, from the settings, from GitHub or from git, because git itself accepts names
// such as $(id).
func CheckBranchName(name string) error {
	if !branchName.MatchString(name) || strings.Contains(name, "..") || strings.Contains(name, "//") ||
		strings.HasSuffix(name, "/") || strings.HasSuffix(name, ".") || strings.HasSuffix(name, ".lock") {
		return fmt.Errorf("%q is not a branch name that orka can use", name)
	}
	return nil
}

// readInterval reads IntervalText into Interval, with DefaultInterval when it is empty.
func readInterval(loaded *Settings) []error {
	if loaded.IntervalText == "" {
		loaded.Interval = DefaultInterval
		return nil
	}
	interval, err := time.ParseDuration(loaded.IntervalText)
	if err != nil {
		return []error{fmt.Errorf("interval %q is not a duration: use a number and a unit, such as 30s or 2m", loaded.IntervalText)}
	}
	if interval < MinInterval {
		return []error{fmt.Errorf("interval %s is shorter than the minimum: use %s or more", loaded.IntervalText, MinInterval)}
	}
	loaded.Interval = interval
	return nil
}

// checkWorkers checks each Worker, in the order of the names.
func checkWorkers(workers map[string]Worker) []error {
	var problems []error
	for _, name := range slices.Sorted(maps.Keys(workers)) {
		worker := workers[name]
		if !nameRule.MatchString(name) {
			problems = append(problems, fmt.Errorf("worker name %q: %s", name, nameRuleText))
		}
		problems = append(problems, checkWorker(name, worker)...)
	}
	return problems
}

// checkStepKind checks that an agent Step has a known Step Kind, and that no other Step has one other than triage,
// pull request, rebase or unblock. A human or a program can triage (ADR 0003), reach the code host (ADR 0042), rebase
// (ADR 0028) or clear a block (ADR 0022).
func checkStepKind(index int, step Step, worker Worker) []error {
	kinds := strings.Join(prompt.Kinds, ", ")
	switch {
	case worker.Kind == MergeQueue && step.Kind != "":
		return []error{fmt.Errorf("steps[%d].kind is not for a Step whose Worker is the merge queue", index)}
	case worker.Kind != "agent" && step.Kind != "" && step.Kind != prompt.Triage && step.Kind != prompt.PullRequest && step.Kind != prompt.Rebase && step.Kind != prompt.Unblock:
		return []error{fmt.Errorf("steps[%d].kind is only for a Step whose Worker is an agent", index)}
	case worker.Kind != "agent":
		return nil
	case step.Kind == "":
		return []error{fmt.Errorf("steps[%d].kind is missing: use %s", index, kinds)}
	case !prompt.IsKind(step.Kind):
		return []error{fmt.Errorf("unknown steps[%d].kind %q: use %s", index, step.Kind, kinds)}
	}
	return nil
}

// checkWorker checks the fields of one Worker for its kind.
func checkWorker(name string, worker Worker) []error {
	var problems []error
	switch worker.Kind {
	case "program":
		if worker.Command == "" {
			problems = append(problems, fmt.Errorf("workers.%s.command is missing: give the shell command that does the Run", name))
		}
		if worker.Harness != "" || worker.Person != nil {
			problems = append(problems, fmt.Errorf("workers.%s: harness and person are only for kind: agent", name))
		}
	case "agent":
		switch {
		case worker.Harness == "":
			problems = append(problems, fmt.Errorf("workers.%s.harness is missing: use %s", name, harnessChoices))
		case !slices.Contains(Harnesses, worker.Harness):
			problems = append(problems, fmt.Errorf("unknown workers.%s.harness %q: use %s", name, worker.Harness, harnessChoices))
		}
		if worker.Person == nil {
			problems = append(problems, fmt.Errorf("workers.%s.person is missing: use true if a person joins the agent, or false", name))
		}
		if worker.Command != "" {
			problems = append(problems, fmt.Errorf("workers.%s.command is only for kind: program", name))
		}
	case "human":
		if worker.Command != "" || worker.Harness != "" || worker.Person != nil {
			problems = append(problems, fmt.Errorf("workers.%s: a human Worker takes no command, harness or person", name))
		}
	case MergeQueue:
		if worker.Command != "" || worker.Harness != "" || worker.Person != nil {
			problems = append(problems, fmt.Errorf("workers.%s: the merge queue takes no command, harness or person", name))
		}
	case "":
		problems = append(problems, fmt.Errorf("workers.%s.kind is missing: use program, agent, human or merge-queue", name))
	default:
		problems = append(problems, fmt.Errorf("unknown workers.%s.kind %q: use program, agent, human or merge-queue", name, worker.Kind))
	}
	return problems
}

// checkSteps checks each Step and that it names a Worker that exists.
func checkSteps(steps []Step, workers map[string]Worker) []error {
	var problems []error
	names := map[string]bool{}
	for index, step := range steps {
		if !nameRule.MatchString(step.Name) {
			problems = append(problems, fmt.Errorf("steps[%d].name %q: %s", index, step.Name, nameRuleText))
		}
		if names[step.Name] {
			problems = append(problems, fmt.Errorf("steps[%d].name %q is the name of an earlier Step", index, step.Name))
		}
		names[step.Name] = true
		if step.Worker == "" {
			problems = append(problems, fmt.Errorf("steps[%d].worker is missing: name a Worker from workers", index))
			continue
		}
		worker, known := workers[step.Worker]
		if !known {
			problems = append(problems, fmt.Errorf("steps[%d].worker %q is not in workers", index, step.Worker))
			continue
		}
		problems = append(problems, checkStepKind(index, step, worker)...)
		problems = append(problems, checkOutcomes(index, step.Outcomes)...)
		problems = append(problems, checkOnlyWithLabel(index, step)...)
	}
	for index, step := range steps {
		for _, need := range step.Needs {
			if !names[need] {
				problems = append(problems, fmt.Errorf("steps[%d].needs %q is not a Step", index, need))
			}
		}
	}
	problems = append(problems, checkTriage(steps)...)
	problems = append(problems, checkRebase(steps)...)
	problems = append(problems, checkUnblock(steps)...)
	if needsLoop := findNeedsLoop(steps); needsLoop != nil {
		problems = append(problems, fmt.Errorf("steps: the needs make a loop: %s", strings.Join(needsLoop, " needs ")))
	}
	return append(problems, checkBackToTargets(steps)...)
}

// checkBackToTargets checks that each "back to" rule names a Step that its own Step needs, directly or through other
// Steps. A later Step, or the Step itself, would make the Task go forwards or wait for ever.
func checkBackToTargets(steps []Step) []error {
	needsOf := make(map[string][]string, len(steps))
	for _, step := range steps {
		needsOf[step.Name] = step.Needs
	}
	var problems []error
	for index, step := range steps {
		earlier := allNeeds(needsOf, step.Name)
		for item, outcome := range step.Outcomes {
			if outcome.Rule == RuleBack && outcome.BackTo != "" && !earlier[outcome.BackTo] {
				problems = append(problems, fmt.Errorf("steps[%d].outcomes[%d]: back to %q is not a Step that %s needs", index, item, outcome.BackTo, step.Name))
			}
		}
	}
	return problems
}

// allNeeds gives each Step that the named Step needs, directly or through other Steps. It ends on a loop of needs too.
func allNeeds(needsOf map[string][]string, name string) map[string]bool {
	found := map[string]bool{}
	var visit func(name string)
	visit = func(name string) {
		for _, need := range needsOf[name] {
			if !found[need] {
				found[need] = true
				visit(need)
			}
		}
	}
	visit(name)
	return found
}

// checkOutcomes checks the outcomes list of the Step at index, if the Step has one.
func checkOutcomes(index int, outcomes StepOutcomes) []error {
	if outcomes == nil {
		return nil
	}
	if len(outcomes) == 0 {
		return []error{fmt.Errorf("steps[%d].outcomes is empty: name the Outcomes, or leave out the key to use the Outcomes of the Step Kind", index)}
	}
	var problems []error
	seen := map[run.Outcome]bool{}
	for item, outcome := range outcomes {
		path := fmt.Sprintf("steps[%d].outcomes[%d]", index, item)
		if _, err := run.ParseOutcome(string(outcome.Name)); err != nil {
			problems = append(problems, fmt.Errorf("%s: %w", path, err))
		}
		if seen[outcome.Name] {
			problems = append(problems, fmt.Errorf("%s: the Step already has the Outcome %s", path, outcome.Name))
		}
		seen[outcome.Name] = true
		switch {
		case outcome.Rule != RuleNext && outcome.Rule != RuleStop && (outcome.Rule != RuleBack || outcome.BackTo == ""):
			problems = append(problems, fmt.Errorf("%s: unknown rule %q: use next or stop, or {back to: <Step>}", path, outcome.Rule))
		case outcome.Name == run.OutcomeFailed && outcome.Rule != RuleStop:
			problems = append(problems, fmt.Errorf("%s: the rule of failed is always stop", path))
		}
	}
	if count := len(stepOutcomeList(Step{Outcomes: outcomes})); count > maxOutcomes {
		problems = append(problems, fmt.Errorf("steps[%d].outcomes has %d Outcomes with failed: the maximum is %d, one for each key of the board", index, count, maxOutcomes))
	}
	return problems
}

// orkaLabels are the labels that the GitHub Source writes. A person does not put them on a Task, so a Step cannot wait for one.
var orkaLabels = []string{"orka:in progress", "orka:skip"}

const (
	orkaNotDonePrefix = "orka:not done:"
	orkaWaitingPrefix = "orka:waiting:"
	// maxLabelLength is the longest name that GitHub gives a label.
	maxLabelLength = 50
)

// checkOnlyWithLabel checks the label of a Step that runs only for Tasks with a label. A rebase or unblock Step has no
// label, because a conflict or a maximum starts it and not the flow. A Step cannot list skipped, which only orka writes.
func checkOnlyWithLabel(index int, step Step) []error {
	var problems []error
	if slices.ContainsFunc(step.Outcomes, func(outcome StepOutcome) bool { return outcome.Name == run.OutcomeSkipped }) {
		problems = append(problems, fmt.Errorf("steps[%d].outcomes: %s is only for orka to write when a Step does not run", index, run.OutcomeSkipped))
	}
	if step.OnlyWithLabel == nil {
		return problems
	}
	path := fmt.Sprintf("steps[%d].only_with_label", index)
	label := *step.OnlyWithLabel
	switch {
	case label == "":
		problems = append(problems, fmt.Errorf("%s: orka cannot read an empty label: name a label, or leave out the key", path))
	case step.Kind == prompt.Rebase || step.Kind == prompt.Unblock:
		problems = append(problems, fmt.Errorf("%s: orka starts a %s Step on its own, so it has no label", path, step.Kind))
	case label != strings.TrimSpace(label):
		problems = append(problems, fmt.Errorf("%s %q: remove the space at the start or end", path, label))
	case len(label) > maxLabelLength:
		problems = append(problems, fmt.Errorf("%s: a label has at most %d characters", path, maxLabelLength))
	case strings.ContainsFunc(label, unicode.IsControl):
		problems = append(problems, fmt.Errorf("%s: a label has no control characters", path))
	case isOrkaLabel(label):
		problems = append(problems, fmt.Errorf("%s %q: orka writes this label itself, so use another label", path, label))
	}
	return problems
}

// isOrkaLabel reports whether the GitHub Source writes the label, in any letter case, as GitHub compares labels.
func isOrkaLabel(label string) bool {
	lower := strings.ToLower(label)
	return slices.Contains(orkaLabels, lower) || strings.HasPrefix(lower, orkaNotDonePrefix) || strings.HasPrefix(lower, orkaWaitingPrefix)
}

// checkTriage checks that a triage Step is the only Step with no needs, so each other Step needs it.
func checkTriage(steps []Step) []error {
	triageIndex := slices.IndexFunc(steps, func(step Step) bool { return step.Kind == prompt.Triage })
	if triageIndex < 0 {
		return nil
	}
	var problems []error
	if len(steps[triageIndex].Needs) > 0 {
		problems = append(problems, fmt.Errorf("steps[%d].needs: the triage Step comes first, so it needs no Step", triageIndex))
	}
	for index, step := range steps {
		switch {
		case index == triageIndex, step.Kind == prompt.Rebase, step.Kind == prompt.Unblock:
		case step.Kind == prompt.Triage:
			problems = append(problems, fmt.Errorf("steps[%d]: only one Step can have the kind triage", index))
		case len(step.Needs) == 0:
			problems = append(problems, fmt.Errorf("steps[%d].needs is missing: only the triage Step can have no needs", index))
		}
	}
	return problems
}

// checkRebase checks that a project has at most one rebase Step, and that it is apart from the other Steps.
// orka starts it on a conflict, not after another Step (ADR 0028).
func checkRebase(steps []Step) []error {
	var problems []error
	rebaseSteps := 0
	for index, step := range steps {
		if step.Kind != prompt.Rebase {
			continue
		}
		rebaseSteps++
		if rebaseSteps > 1 {
			problems = append(problems, fmt.Errorf("steps[%d]: only one Step can have the kind rebase", index))
		}
		if len(step.Needs) > 0 {
			problems = append(problems, fmt.Errorf("steps[%d].needs: orka starts the rebase Step on a conflict, so it needs no Step", index))
		}
	}
	for index, step := range steps {
		for _, need := range step.Needs {
			if slices.ContainsFunc(steps, func(other Step) bool { return other.Name == need && other.Kind == prompt.Rebase }) {
				problems = append(problems, fmt.Errorf("steps[%d].needs %q: no Step can need the rebase Step", index, need))
			}
		}
	}
	return problems
}

// checkUnblock checks that a project with a "back to" rule has an unblock Step. Without one, a loop at its maximum
// starts nothing and the Task stays In Progress for ever (ADR 0022).
func checkUnblock(steps []Step) []error {
	if slices.ContainsFunc(steps, func(step Step) bool { return step.Kind == prompt.Unblock }) {
		return nil
	}
	var problems []error
	for index, step := range steps {
		for item, outcome := range step.Outcomes {
			if outcome.Rule == RuleBack {
				problems = append(problems, fmt.Errorf("steps[%d].outcomes[%d]: a \"back to\" rule needs a Step with the kind unblock, which a person or an agent does when the loop reaches its maximum", index, item))
			}
		}
	}
	return problems
}

// findNeedsLoop gives the names of the Steps in a loop of needs, with the first name again at the end, or nil if there is none.
func findNeedsLoop(steps []Step) []string {
	needsOf := make(map[string][]string, len(steps))
	for _, step := range steps {
		needsOf[step.Name] = step.Needs
	}
	finished := map[string]bool{}
	var path []string
	var visit func(name string) []string
	visit = func(name string) []string {
		if start := slices.Index(path, name); start >= 0 {
			return append(slices.Clone(path[start:]), name)
		}
		if finished[name] {
			return nil
		}
		path = append(path, name)
		for _, need := range needsOf[name] {
			if found := visit(need); found != nil {
				return found
			}
		}
		path = path[:len(path)-1]
		finished[name] = true
		return nil
	}
	for _, step := range steps {
		if found := visit(step.Name); found != nil {
			return found
		}
	}
	return nil
}

// FirstStep gives the first Step in the settings that needs no other Step, other than the rebase and unblock Steps.
func (loaded Settings) FirstStep() (Step, bool) {
	for _, step := range loaded.Steps {
		if len(step.Needs) == 0 && step.Kind != prompt.Rebase && step.Kind != prompt.Unblock {
			return step, true
		}
	}
	return Step{}, false
}

// UnblockStep gives the unblock Step of the project, if it has one. orka starts it when a "back to" rule reaches its maximum.
func (loaded Settings) UnblockStep() (Step, bool) {
	for _, step := range loaded.Steps {
		if step.Kind == prompt.Unblock {
			return step, true
		}
	}
	return Step{}, false
}

// RebaseStep gives the rebase Step of the project, if it has one.
func (loaded Settings) RebaseStep() (Step, bool) {
	for _, step := range loaded.Steps {
		if step.Kind == prompt.Rebase {
			return step, true
		}
	}
	return Step{}, false
}
