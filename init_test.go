package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jasondilworth56/orka/internal/harness"
	"github.com/jasondilworth56/orka/internal/settings"
	"github.com/jasondilworth56/orka/internal/testproject"
)

// writeAndLoad writes the settings for chosen into a new project and loads them back, as orka does at start-up.
func writeAndLoad(t *testing.T, project string, chosen answers) settings.Settings {
	t.Helper()
	if err := writeSettings(project, buildSettings(chosen)); err != nil {
		t.Fatal(err)
	}
	loaded, err := settings.Load(project)
	if err != nil {
		t.Fatalf("the start-up check refuses the settings that orka init wrote: %v", err)
	}
	return loaded
}

var markdownSource = settings.Source{Kind: "markdown"}

// TestInitWritesSettingsThatPassTheStartUpCheckForEachWorker proves acceptance criterion 1 for each kind of Worker.
func TestInitWritesSettingsThatPassTheStartUpCheckForEachWorker(t *testing.T) {
	for name, worker := range map[string]stepAnswer{
		"a human":             {Kind: "build", Worker: workerHuman},
		"an agent":            {Kind: "build", Worker: workerAgent},
		"a pair":              {Kind: "build", Worker: workerPair},
		"a program":           {Kind: "build", Worker: workerProgram, Command: "make build"},
		"a human with triage": {Kind: "triage", Worker: workerHuman},
	} {
		t.Run(name, func(t *testing.T) {
			writeAndLoad(t, t.TempDir(), answers{Source: markdownSource, Harness: harness.ClaudeCode, Steps: []stepAnswer{worker}})
		})
	}
}

// TestInitMakesOneLineOfStepsInTheOrderThatTheFormGives proves that each Step needs the Step before it.
func TestInitMakesOneLineOfStepsInTheOrderThatTheFormGives(t *testing.T) {
	loaded := writeAndLoad(t, t.TempDir(), answers{Source: markdownSource, Harness: harness.ClaudeCode, Steps: []stepAnswer{
		{Kind: "triage", Worker: workerHuman},
		{Kind: "design", Worker: workerHuman},
		{Kind: "build", Worker: workerAgent},
		{Kind: "pull-request", Worker: workerProgram, Command: "gh pr create --fill"},
	}})
	var names []string
	for _, step := range loaded.Steps {
		names = append(names, step.Name+" needs "+strings.Join(step.Needs, ","))
	}
	if got, want := strings.Join(names, "; "), "triage needs ; design needs triage; build needs design; pull-request needs build"; got != want {
		t.Errorf("steps = %q, want %q", got, want)
	}
}

// TestInitGivesAHumanStepNoStepKind proves that a human design Step passes the start-up check, which refuses a kind there.
func TestInitGivesAHumanStepNoStepKind(t *testing.T) {
	loaded := writeAndLoad(t, t.TempDir(), answers{Source: markdownSource, Steps: []stepAnswer{{Kind: "design", Worker: workerHuman}}})
	if kind := loaded.StepKind("design"); kind != "" {
		t.Errorf("Step Kind of the human design Step = %q, want none", kind)
	}
}

// TestInitNamesEachProgramWorkerAfterItsStep proves that two program Steps keep their own commands.
func TestInitNamesEachProgramWorkerAfterItsStep(t *testing.T) {
	loaded := writeAndLoad(t, t.TempDir(), answers{Source: markdownSource, Steps: []stepAnswer{
		{Kind: "build", Worker: workerProgram, Command: "make build"},
		{Kind: "review", Worker: workerProgram, Command: "make lint"},
	}})
	if got := loaded.Workers["build-program"].Command + "|" + loaded.Workers["review-program"].Command; got != "make build|make lint" {
		t.Errorf("commands = %q, want %q", got, "make build|make lint")
	}
}

// TestInitWritesNoEmptyKeys proves that the file holds only the keys that the form asked for.
func TestInitWritesNoEmptyKeys(t *testing.T) {
	project := t.TempDir()
	writeAndLoad(t, project, answers{Source: markdownSource, Steps: []stepAnswer{{Kind: "build", Worker: workerHuman}}})
	content, err := os.ReadFile(filepath.Join(project, settingsFile))
	if err != nil {
		t.Fatal(err)
	}
	want := "# yaml-language-server: $schema=schema.json\nversion: 1\nsource:\n    kind: markdown\nworkers:\n    human:\n        kind: human\nsteps:\n    - name: build\n      worker: human\n"
	if string(content) != want {
		t.Errorf("settings file =\n%s\nwant\n%s", content, want)
	}
}

// TestInitKeepsPersonFalseForAnAgentThatWorksAlone proves that omitempty does not drop person: false, which an agent must give.
func TestInitKeepsPersonFalseForAnAgentThatWorksAlone(t *testing.T) {
	project := t.TempDir()
	writeAndLoad(t, project, answers{Source: markdownSource, Harness: harness.ClaudeCode, Steps: []stepAnswer{{Kind: "build", Worker: workerAgent}}})
	content, err := os.ReadFile(filepath.Join(project, settingsFile))
	if err != nil {
		t.Fatal(err)
	}
	testproject.AssertContains(t, string(content), "person: false")
}

// TestInitWritesTheSchemaBesideTheSettings proves that the editor can find the schema that the first line names.
func TestInitWritesTheSchemaBesideTheSettings(t *testing.T) {
	project := t.TempDir()
	writeAndLoad(t, project, answers{Source: markdownSource, Steps: []stepAnswer{{Kind: "build", Worker: workerHuman}}})
	if _, err := os.Stat(filepath.Join(project, ".orka", "schema.json")); err != nil {
		t.Errorf("no schema: %v", err)
	}
}

// TestInitMakesTheTasksFolderForAMarkdownSource proves that orka can open the Source at once, because it refuses a missing Tasks folder.
func TestInitMakesTheTasksFolderForAMarkdownSource(t *testing.T) {
	project := t.TempDir()
	loaded := writeAndLoad(t, project, answers{Source: markdownSource, Steps: []stepAnswer{{Kind: "build", Worker: workerHuman}}})
	if _, err := openSource(project, loaded); err != nil {
		t.Errorf("orka cannot open the Markdown Source: %v", err)
	}
}

// TestInitMakesNoTasksFolderForAGitHubSource proves that only a Markdown Source gets the folder.
func TestInitMakesNoTasksFolderForAGitHubSource(t *testing.T) {
	project := t.TempDir()
	writeAndLoad(t, project, answers{Source: settings.Source{Kind: "github"}, Steps: []stepAnswer{{Kind: "build", Worker: workerHuman}}})
	if _, err := os.Stat(filepath.Join(project, tasksFolder)); !os.IsNotExist(err) {
		t.Errorf("the Tasks folder exists for a GitHub Source: %v", err)
	}
}

// TestInitLeavesTheRepoOutOfAGitHubSourceSoLoadReadsOrigin proves that the file does not copy the remote.
func TestInitLeavesTheRepoOutOfAGitHubSourceSoLoadReadsOrigin(t *testing.T) {
	built := buildSettings(answers{Source: settings.Source{Kind: "github", Repo: "owner/name"}, Steps: []stepAnswer{{Kind: "build", Worker: workerHuman}}})
	if built.Source.Repo != "" {
		t.Errorf("source.repo = %q, want none", built.Source.Repo)
	}
}

// TestFindSourceGivesGitHubForEachFormOfGitHubRemote proves acceptance criterion 2.
func TestFindSourceGivesGitHubForEachFormOfGitHubRemote(t *testing.T) {
	for name, remote := range map[string]string{
		"an https remote": "https://github.com/owner/name.git",
		"an scp remote":   "git@github.com:owner/name.git",
		"an ssh remote":   "ssh://git@github.com/owner/name.git",
	} {
		t.Run(name, func(t *testing.T) {
			project := t.TempDir()
			testproject.GitRepo(t, project)
			testproject.Git(t, project, "remote", "add", "origin", remote)
			if got, want := findSource(project), (settings.Source{Kind: "github", Repo: "owner/name"}); got != want {
				t.Errorf("source = %+v, want %+v", got, want)
			}
		})
	}
}

// TestFindSourceGivesMarkdownWhenOriginIsNotGitHub proves that another host does not give a GitHub Source.
func TestFindSourceGivesMarkdownWhenOriginIsNotGitHub(t *testing.T) {
	project := t.TempDir()
	testproject.GitRepo(t, project)
	testproject.Git(t, project, "remote", "add", "origin", "https://onedev.example.com/project")
	if got := findSource(project); got != markdownSource {
		t.Errorf("source = %+v, want %+v", got, markdownSource)
	}
}

// TestFindSourceGivesMarkdownWhenThereIsNoOrigin proves that a repo with no remote gives a Markdown Source.
func TestFindSourceGivesMarkdownWhenThereIsNoOrigin(t *testing.T) {
	project := t.TempDir()
	testproject.GitRepo(t, project)
	if got := findSource(project); got != markdownSource {
		t.Errorf("source = %+v, want %+v", got, markdownSource)
	}
}

// TestInitRefusesWhenSettingsExistAndChangesNothing proves that orka init never overwrites a settings file.
func TestInitRefusesWhenSettingsExistAndChangesNothing(t *testing.T) {
	project := t.TempDir()
	testproject.WriteSettings(t, project, "version: 1\n")
	t.Chdir(project)
	var stderr bytes.Buffer
	if code := initProject(nil, os.Stdin, os.Stdout, &stderr); code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
	testproject.AssertContains(t, stderr.String(), "already exists")
	content, err := os.ReadFile(filepath.Join(project, settingsFile))
	if err != nil || string(content) != "version: 1\n" {
		t.Errorf("settings file = %q, %v: want it unchanged", content, err)
	}
	if _, err := os.Stat(filepath.Join(project, ".orka", "schema.json")); !os.IsNotExist(err) {
		t.Errorf("orka init wrote a schema: %v", err)
	}
}

// TestInitRefusesWithoutATerminal proves that the form does not start on a pipe, and that nothing is written.
func TestInitRefusesWithoutATerminal(t *testing.T) {
	project := t.TempDir()
	t.Chdir(project)
	var stderr bytes.Buffer
	if code := initProject(nil, strings.NewReader(""), &bytes.Buffer{}, &stderr); code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
	testproject.AssertContains(t, stderr.String(), "needs a terminal")
	if _, err := os.Stat(filepath.Join(project, ".orka")); !os.IsNotExist(err) {
		t.Errorf("orka init made the orka Folder: %v", err)
	}
}

// TestInitOffersEachStepKindExceptUnblock proves that the form offers the rebase Step but not the unblock Step.
func TestInitOffersEachStepKindExceptUnblock(t *testing.T) {
	if got, want := strings.Join(stepKindChoices(), " "), "triage design build review docs pull-request merge rebase"; got != want {
		t.Errorf("Step Kinds = %q, want %q", got, want)
	}
}

// TestInstalledHarnessesGivesOnlyTheHarnessesWhoseProgramIsOnThePath proves that the form offers only installed Harnesses.
func TestInstalledHarnessesGivesOnlyTheHarnessesWhoseProgramIsOnThePath(t *testing.T) {
	t.Setenv("PATH", filepath.Dir(testproject.FakeClaude(t, "exit 0")))
	known := []harness.Harness{{Name: "installed", Program: "claude"}, {Name: "missing", Program: "orka-no-such-program"}}
	if got := strings.Join(installedHarnesses(known), " "); got != "installed" {
		t.Errorf("installed Harnesses = %q, want %q", got, "installed")
	}
}

// TestInitOffersOpenCodeWhenOpenCodeIsOnThePath proves that orka init lists the OpenCode Harness once its program is installed.
func TestInitOffersOpenCodeWhenOpenCodeIsOnThePath(t *testing.T) {
	t.Setenv("PATH", filepath.Dir(testproject.FakeHarness(t, "opencode", "exit 0")))
	if got := strings.Join(installedHarnesses(harness.Known), " "); got != harness.OpenCode {
		t.Errorf("installed Harnesses = %q, want %q", got, harness.OpenCode)
	}
}

// TestEveryHarnessThatInitOffersPassesTheStartUpCheck proves that harness.Known and the settings check name the same Harnesses.
func TestEveryHarnessThatInitOffersPassesTheStartUpCheck(t *testing.T) {
	for _, known := range harness.Known {
		t.Run(known.Name, func(t *testing.T) {
			writeAndLoad(t, t.TempDir(), answers{Source: markdownSource, Harness: known.Name, Steps: []stepAnswer{{Kind: "build", Worker: workerAgent}}})
		})
	}
}

// TestTheNoHarnessMessageNamesTheProgramOfEachKnownHarness proves that the message follows harness.Known.
func TestTheNoHarnessMessageNamesTheProgramOfEachKnownHarness(t *testing.T) {
	known := []harness.Harness{{Name: "first", Program: "first-program"}, {Name: "second", Program: "second-program"}}
	if message := noHarnessMessage(known); !strings.Contains(message, "install first-program or second-program and") {
		t.Errorf("message = %q", message)
	}
}

// TestWorkerOptionsOfferNoAgentWithoutAHarness proves that a person cannot choose an agent that orka cannot start.
func TestWorkerOptionsOfferNoAgentWithoutAHarness(t *testing.T) {
	for withAgents, want := range map[bool]string{
		true:  "agent pair human program",
		false: "human program",
	} {
		var offered []string
		for _, option := range workerOptions(withAgents) {
			offered = append(offered, option.Value)
		}
		if got := strings.Join(offered, " "); got != want {
			t.Errorf("with agents %v: Workers = %q, want %q", withAgents, got, want)
		}
	}
}

// TestInitGivesEachAgentWorkerTheHarnessThatThePersonChose proves that the Harness is not fixed to Claude Code.
func TestInitGivesEachAgentWorkerTheHarnessThatThePersonChose(t *testing.T) {
	built := buildSettings(answers{Source: markdownSource, Harness: "other-harness", Steps: []stepAnswer{
		{Kind: "design", Worker: workerPair},
		{Kind: "build", Worker: workerAgent},
	}})
	if got := built.Workers[workerPair].Harness + "|" + built.Workers[workerAgent].Harness; got != "other-harness|other-harness" {
		t.Errorf("Harnesses = %q, want %q", got, "other-harness|other-harness")
	}
}

// TestFindBaseBranchGivesTheDefaultBranchOfOrigin proves that orka init finds the Base Branch as start-up does.
func TestFindBaseBranchGivesTheDefaultBranchOfOrigin(t *testing.T) {
	project := t.TempDir()
	testproject.GitRepo(t, project)
	testproject.Git(t, project, "update-ref", "refs/remotes/origin/trunk", "HEAD")
	testproject.Git(t, project, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/trunk")
	if got := findBaseBranch(project); got != "trunk" {
		t.Errorf("Base Branch = %q, want %q", got, "trunk")
	}
}

// TestFindBaseBranchGivesTheCurrentBranchWhenOriginHasNoHead proves the fallback for a repo with no remote.
func TestFindBaseBranchGivesTheCurrentBranchWhenOriginHasNoHead(t *testing.T) {
	project := t.TempDir()
	testproject.GitRepo(t, project)
	testproject.Git(t, project, "checkout", "--quiet", "-b", "work")
	if got := findBaseBranch(project); got != "work" {
		t.Errorf("Base Branch = %q, want %q", got, "work")
	}
}

// TestInitWritesTheBaseBranch proves that the settings keep the Base Branch that the person chose.
func TestInitWritesTheBaseBranch(t *testing.T) {
	loaded := writeAndLoad(t, t.TempDir(), answers{Source: markdownSource, BaseBranch: "trunk", Steps: []stepAnswer{{Kind: "build", Worker: workerHuman}}})
	if loaded.BaseBranch != "trunk" {
		t.Errorf("base_branch = %q, want %q", loaded.BaseBranch, "trunk")
	}
}

// TestInitChoosesAPullRequestStepOnlyForAGitHubRemote proves the default Steps of ADRs 0028 and 0042.
func TestInitChoosesAPullRequestStepOnlyForAGitHubRemote(t *testing.T) {
	for gitHubRemote, want := range map[bool]string{
		true:  "build rebase pull-request",
		false: "build rebase",
	} {
		if got := strings.Join(defaultStepKinds(gitHubRemote), " "); got != want {
			t.Errorf("with a GitHub remote %v: default Steps = %q, want %q", gitHubRemote, got, want)
		}
	}
}

// TestInitKeepsTheRebaseStepApartFromTheLineOfSteps proves that the rebase Step needs no Step and that no Step needs it.
func TestInitKeepsTheRebaseStepApartFromTheLineOfSteps(t *testing.T) {
	loaded := writeAndLoad(t, t.TempDir(), answers{Source: markdownSource, Harness: harness.ClaudeCode, Steps: []stepAnswer{
		{Kind: "build", Worker: workerAgent},
		{Kind: "pull-request", Worker: workerProgram, Command: "gh pr create --fill"},
		{Kind: "rebase", Worker: workerHuman},
	}})
	var names []string
	for _, step := range loaded.Steps {
		names = append(names, step.Name+" needs "+strings.Join(step.Needs, ","))
	}
	if got, want := strings.Join(names, "; "), "build needs ; pull-request needs build; rebase needs "; got != want {
		t.Errorf("steps = %q, want %q", got, want)
	}
}

// TestInitGivesTheRebaseStepItsKindForEachWorker proves that orka can find the rebase Step whoever does it.
func TestInitGivesTheRebaseStepItsKindForEachWorker(t *testing.T) {
	for _, worker := range []string{workerHuman, workerAgent, workerPair, workerProgram} {
		t.Run(worker, func(t *testing.T) {
			loaded := writeAndLoad(t, t.TempDir(), answers{Source: markdownSource, Harness: harness.ClaudeCode, Steps: []stepAnswer{
				{Kind: "build", Worker: workerHuman},
				{Kind: "rebase", Worker: worker, Command: "git rebase --abort"},
			}})
			if _, found := loaded.RebaseStep(); !found {
				t.Errorf("no rebase Step in the settings")
			}
		})
	}
}
