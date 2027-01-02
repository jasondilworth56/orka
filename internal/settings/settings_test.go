package settings_test

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jasondilworth56/orka/internal/prompt"
	"github.com/jasondilworth56/orka/internal/run"
	"github.com/jasondilworth56/orka/internal/settings"
	"github.com/jasondilworth56/orka/internal/task"
	"github.com/jasondilworth56/orka/internal/testproject"
)

// projectWithSettings makes a project folder whose .orka/settings.yaml holds the given text.
func projectWithSettings(t *testing.T, text string) string {
	t.Helper()
	project := t.TempDir()
	testproject.WriteSettings(t, project, text)
	return project
}

// loadError loads the settings of the project and fails the test if they load with no error.
func loadError(t *testing.T, project string) string {
	t.Helper()
	_, err := settings.Load(project)
	if err == nil {
		t.Fatal("Load gave no error")
	}
	return err.Error()
}

// TestValidSettingsLoadWithAMarkdownSource proves the smallest settings file that orka accepts.
func TestValidSettingsLoadWithAMarkdownSource(t *testing.T) {
	project := projectWithSettings(t, "version: 1\nsource:\n  kind: markdown\n")

	loaded, err := settings.Load(project)

	if err != nil {
		t.Fatal(err)
	}
	if loaded.Version != 1 || loaded.Source.Kind != "markdown" {
		t.Fatalf("Load = %+v", loaded)
	}
}

// TestAMissingSettingsFileSaysWhereOrkaLooked proves the message when a folder has no Project Settings.
func TestAMissingSettingsFileSaysWhereOrkaLooked(t *testing.T) {
	message := loadError(t, t.TempDir())

	if message != ".orka/settings.yaml: not found" {
		t.Fatalf("message = %q", message)
	}
}

// TestADocumentMarkerAloneIsEmpty proves that a file with only --- gets the empty-file message.
func TestADocumentMarkerAloneIsEmpty(t *testing.T) {
	testproject.AssertContains(t, loadError(t, projectWithSettings(t, "---\n")), "empty", "version: 1")
}

// TestAnOrkaFolderThatIsASymlinkIsRefused proves that orka reads Project Settings only from a real folder.
func TestAnOrkaFolderThatIsASymlinkIsRefused(t *testing.T) {
	elsewhere := projectWithSettings(t, "version: 1\nsource:\n  kind: markdown\n")
	project := t.TempDir()
	if err := os.Symlink(filepath.Join(elsewhere, ".orka"), filepath.Join(project, ".orka")); err != nil {
		t.Fatal(err)
	}

	testproject.AssertContains(t, loadError(t, project), ".orka", "symlink")
}

// TestASettingsFileThatIsASymlinkIsRefused proves that a settings file cannot point at a file outside the project.
func TestASettingsFileThatIsASymlinkIsRefused(t *testing.T) {
	elsewhere := projectWithSettings(t, "version: 1\nsource:\n  kind: markdown\n")
	project := t.TempDir()
	if err := os.Mkdir(filepath.Join(project, ".orka"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(elsewhere, ".orka", "settings.yaml"), filepath.Join(project, ".orka", "settings.yaml")); err != nil {
		t.Fatal(err)
	}

	testproject.AssertContains(t, loadError(t, project), ".orka/settings.yaml", "symlink")
}

// TestAnEmptySettingsFileSaysToAddTheVersion proves the message for a file with only comments.
func TestAnEmptySettingsFileSaysToAddTheVersion(t *testing.T) {
	testproject.AssertContains(t, loadError(t, projectWithSettings(t, "# nothing yet\n")), "empty", "version: 1")
}

// TestAMissingVersionIsRefused proves that orka does not guess the format of settings with no version.
func TestAMissingVersionIsRefused(t *testing.T) {
	message := loadError(t, projectWithSettings(t, "source:\n  kind: markdown\n"))

	testproject.AssertContains(t, message, "no version", "version: 1")
}

// TestANewerVersionSaysToUpgradeOrka proves the message for settings from a newer orka.
func TestANewerVersionSaysToUpgradeOrka(t *testing.T) {
	message := loadError(t, projectWithSettings(t, "version: 2\nsource:\n  kind: markdown\n"))

	testproject.AssertContains(t, message, "line 1", "version 2", "upgrade orka")
}

// TestAVersionThatIsNotAWholeNumberIsRefused proves that 1.5, "1" and ~ are not read as version 1.
func TestAVersionThatIsNotAWholeNumberIsRefused(t *testing.T) {
	for _, version := range []string{"1.5", `"1"`, "~", "[1]"} {
		message := loadError(t, projectWithSettings(t, "version: "+version+"\nsource:\n  kind: markdown\n"))

		testproject.AssertContains(t, message, "line 1", "version must be a whole number")
	}
}

// TestAVersionErrorStopsBeforeTheRestIsRead proves that a bad version is the only error that orka gives.
func TestAVersionErrorStopsBeforeTheRestIsRead(t *testing.T) {
	message := loadError(t, projectWithSettings(t, "version: 2\nsource:\n  kind: onedev\nextra: true\n"))

	if strings.Contains(message, "onedev") || strings.Contains(message, "extra") {
		t.Fatalf("message %q reads past the version", message)
	}
}

// TestASecondYAMLDocumentIsRefused proves that settings after a --- line are not ignored.
func TestASecondYAMLDocumentIsRefused(t *testing.T) {
	message := loadError(t, projectWithSettings(t, "version: 1\nsource:\n  kind: markdown\n---\nsource:\n  kind: onedev\n"))

	testproject.AssertContains(t, message, "second YAML document")
}

// TestSettingsThatAreNotAMapAreRefused proves the message for a list or a plain value at the top.
func TestSettingsThatAreNotAMapAreRefused(t *testing.T) {
	testproject.AssertContains(t, loadError(t, projectWithSettings(t, "- version: 1\n")), "must be a map")
}

// TestEachUnknownKeyIsNamedWithItsLine proves that the start-up check lists every typo, not only the first.
func TestEachUnknownKeyIsNamedWithItsLine(t *testing.T) {
	message := loadError(t, projectWithSettings(t, "version: 1\nsource:\n  kind: markdown\n  folder: tasks\nintervall: 5\n"))

	testproject.AssertContains(t, message, `line 4: unknown key "folder"`, `line 5: unknown key "intervall"`)
}

// TestAMissingSourceKindIsAnError proves that the start-up check needs a Source.
func TestAMissingSourceKindIsAnError(t *testing.T) {
	testproject.AssertContains(t, loadError(t, projectWithSettings(t, "version: 1\n")), "source.kind is missing", "markdown")
}

// TestAnUnknownSourceKindIsAnError proves that the start-up check names the Source kinds that orka knows.
func TestAnUnknownSourceKindIsAnError(t *testing.T) {
	message := loadError(t, projectWithSettings(t, "version: 1\nsource:\n  kind: onedev\n"))

	testproject.AssertContains(t, message, `unknown source.kind "onedev"`, "markdown")
}

// TestADecodeErrorGivesNoFalseCheckError proves that a duplicate key does not also report a missing Source.
func TestADecodeErrorGivesNoFalseCheckError(t *testing.T) {
	message := loadError(t, projectWithSettings(t, "version: 1\nversion: 2\nsource:\n  kind: markdown\n"))

	if strings.Contains(message, "source.kind") {
		t.Fatalf("message %q holds a false error", message)
	}
}

// TestATypeErrorGivesNoFalseCheckError proves that a Source written as a plain value does not also report it missing.
func TestATypeErrorGivesNoFalseCheckError(t *testing.T) {
	message := loadError(t, projectWithSettings(t, "version: 1\nsource: markdown\n"))

	if strings.Contains(message, "source.kind") {
		t.Fatalf("message %q holds a false error", message)
	}
}

// TestEveryStartUpErrorIsGivenAtOnce proves that one Load names an unknown key and a bad Source together.
func TestEveryStartUpErrorIsGivenAtOnce(t *testing.T) {
	message := loadError(t, projectWithSettings(t, "version: 1\nsource:\n  kind: onedev\nextra: true\n"))

	testproject.AssertContains(t, message, `unknown key "extra"`, `unknown source.kind "onedev"`)
}

const withOneStep = "version: 1\nsource:\n  kind: markdown\nworkers:\n  script:\n    kind: program\n    command: ./do.sh\nsteps:\n  - name: build\n    worker: script\n"

// TestAWorkerAndAStepLoad proves the settings shape of a project with one Step.
func TestAWorkerAndAStepLoad(t *testing.T) {
	loaded, err := settings.Load(projectWithSettings(t, withOneStep))

	if err != nil {
		t.Fatal(err)
	}
	if loaded.Workers["script"].Command != "./do.sh" || len(loaded.Steps) != 1 || !reflect.DeepEqual(loaded.Steps[0], settings.Step{Name: "build", Worker: "script"}) {
		t.Fatalf("Load = %+v", loaded)
	}
}

// TestTheMaximumOfAgentRunsIsTwoWhenTheSettingsGiveNone proves the default maximum of agent Runs.
func TestTheMaximumOfAgentRunsIsTwoWhenTheSettingsGiveNone(t *testing.T) {
	loaded, err := settings.Load(projectWithSettings(t, withOneStep))

	if err != nil || loaded.AgentRunMaximum() != 2 {
		t.Fatalf("AgentRunMaximum = %d, %v", loaded.AgentRunMaximum(), err)
	}
}

// TestTheSettingsCanChangeTheMaximumOfAgentRuns proves that max_agent_runs sets the maximum.
func TestTheSettingsCanChangeTheMaximumOfAgentRuns(t *testing.T) {
	loaded, err := settings.Load(projectWithSettings(t, "version: 1\nmax_agent_runs: 3\nsource:\n  kind: markdown\n"))

	if err != nil || loaded.AgentRunMaximum() != 3 {
		t.Fatalf("AgentRunMaximum = %d, %v", loaded.AgentRunMaximum(), err)
	}
}

// TestAMaximumOfAgentRunsBelowOneIsRefused proves that a maximum of 0 cannot stop every agent Run without a word.
func TestAMaximumOfAgentRunsBelowOneIsRefused(t *testing.T) {
	message := loadError(t, projectWithSettings(t, "version: 1\nmax_agent_runs: 0\nsource:\n  kind: markdown\n"))

	if message != ".orka/settings.yaml: max_agent_runs 0 is less than 1: use 1 or more" {
		t.Fatalf("message = %q", message)
	}
}

// TestRoutingIsNotOffForAProjectWhoseSettingsGiveNoRouting proves that a project follows the User Settings by default.
func TestRoutingIsNotOffForAProjectWhoseSettingsGiveNoRouting(t *testing.T) {
	loaded, err := settings.Load(projectWithSettings(t, "version: 1\nsource:\n  kind: markdown\n"))

	if err != nil || loaded.RoutingOff() {
		t.Fatalf("RoutingOff = %v, %v", loaded.RoutingOff(), err)
	}
}

// TestRoutingFalseTurnsRoutingOffForTheProject proves the override of the User Settings.
func TestRoutingFalseTurnsRoutingOffForTheProject(t *testing.T) {
	loaded, err := settings.Load(projectWithSettings(t, "version: 1\nrouting: false\nsource:\n  kind: markdown\n"))

	if err != nil || !loaded.RoutingOff() {
		t.Fatalf("RoutingOff = %v, %v", loaded.RoutingOff(), err)
	}
}

// TestRoutingTrueIsRefused proves that a project cannot turn Routing on with no sign-in.
func TestRoutingTrueIsRefused(t *testing.T) {
	message := loadError(t, projectWithSettings(t, "version: 1\nrouting: true\nsource:\n  kind: markdown\n"))

	if message != ".orka/settings.yaml: routing: true cannot turn Routing on: use orka sign-in openrouter, and remove routing from the settings" {
		t.Fatalf("message = %q", message)
	}
}

// TestTheIntervalIsThirtySecondsWhenTheSettingsGiveNone proves the default interval.
func TestTheIntervalIsThirtySecondsWhenTheSettingsGiveNone(t *testing.T) {
	loaded, err := settings.Load(projectWithSettings(t, withOneStep))

	if err != nil || loaded.Interval != 30*time.Second {
		t.Fatalf("Interval = %v, %v", loaded.Interval, err)
	}
}

// TestTheIntervalIsReadAsADuration proves that the settings can change the interval.
func TestTheIntervalIsReadAsADuration(t *testing.T) {
	loaded, err := settings.Load(projectWithSettings(t, "version: 1\ninterval: 2m\nsource:\n  kind: markdown\n"))

	if err != nil || loaded.Interval != 2*time.Minute {
		t.Fatalf("Interval = %v, %v", loaded.Interval, err)
	}
}

// TestAnIntervalWithNoUnitIsRefusedInOrkasWords proves that a bare number gets a clear message.
func TestAnIntervalWithNoUnitIsRefusedInOrkasWords(t *testing.T) {
	message := loadError(t, projectWithSettings(t, "version: 1\ninterval: 30\nsource:\n  kind: markdown\n"))

	if message != `.orka/settings.yaml: interval "30" is not a duration: use a number and a unit, such as 30s or 2m` {
		t.Fatalf("message = %q", message)
	}
}

// TestAnIntervalBelowTheMinimumIsRefused proves that a typo such as 30ms cannot make orka read the Source without a pause.
func TestAnIntervalBelowTheMinimumIsRefused(t *testing.T) {
	message := loadError(t, projectWithSettings(t, "version: 1\ninterval: 30ms\nsource:\n  kind: markdown\n"))

	if message != ".orka/settings.yaml: interval 30ms is shorter than the minimum: use 5s or more" {
		t.Fatalf("message = %q", message)
	}
}

// TestAStepThatNamesAWorkerThatDoesNotExistIsRefused proves the rule of ADR 0015.
func TestAStepThatNamesAWorkerThatDoesNotExistIsRefused(t *testing.T) {
	message := loadError(t, projectWithSettings(t, strings.Replace(withOneStep, "worker: script", "worker: scrpit", 1)))

	if message != `.orka/settings.yaml: steps[0].worker "scrpit" is not in workers` {
		t.Fatalf("message = %q", message)
	}
}

const withTwoSteps = "version: 1\nsource:\n  kind: markdown\nworkers:\n  script:\n    kind: program\n    command: ./do.sh\n" +
	"steps:\n  - name: build\n    worker: script\n  - name: check\n    worker: script\n    needs: [build]\n"

// TestTwoStepsWithNeedsLoad proves the settings shape of a Step that needs another Step.
func TestTwoStepsWithNeedsLoad(t *testing.T) {
	loaded, err := settings.Load(projectWithSettings(t, withTwoSteps))

	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Steps) != 2 || len(loaded.Steps[1].Needs) != 1 || loaded.Steps[1].Needs[0] != "build" {
		t.Fatalf("Load = %+v", loaded)
	}
}

// TestANeedThatNamesAnUnknownStepIsRefused proves that a typo in needs stops orka at start.
func TestANeedThatNamesAnUnknownStepIsRefused(t *testing.T) {
	message := loadError(t, projectWithSettings(t, strings.Replace(withTwoSteps, "needs: [build]", "needs: [biuld]", 1)))

	if message != `.orka/settings.yaml: steps[1].needs "biuld" is not a Step` {
		t.Fatalf("message = %q", message)
	}
}

// TestNeedsThatMakeALoopAreRefused proves that no Step can wait, through its needs, for itself.
func TestNeedsThatMakeALoopAreRefused(t *testing.T) {
	text := strings.Replace(withTwoSteps, "  - name: build\n    worker: script\n", "  - name: build\n    worker: script\n    needs: [check]\n", 1)

	message := loadError(t, projectWithSettings(t, text))

	if message != ".orka/settings.yaml: steps: the needs make a loop: build needs check needs build" {
		t.Fatalf("message = %q", message)
	}
}

// TestAStepThatNeedsItselfIsRefused proves that the smallest loop is found.
func TestAStepThatNeedsItselfIsRefused(t *testing.T) {
	message := loadError(t, projectWithSettings(t, strings.Replace(withTwoSteps, "needs: [build]", "needs: [check]", 1)))

	if message != ".orka/settings.yaml: steps: the needs make a loop: check needs check" {
		t.Fatalf("message = %q", message)
	}
}

// TestTwoStepsWithTheSameNameAreRefused proves that each Step name, which is part of a Run ID, is used once.
func TestTwoStepsWithTheSameNameAreRefused(t *testing.T) {
	message := loadError(t, projectWithSettings(t, strings.Replace(withTwoSteps, "name: check", "name: build", 1)))

	testproject.AssertContains(t, message, `steps[1].name "build" is the name of an earlier Step`)
}

// TestNoStepsIsValid proves that a project with no Steps still starts, and only lists its Tasks.
func TestNoStepsIsValid(t *testing.T) {
	if _, err := settings.Load(projectWithSettings(t, "version: 1\nsource:\n  kind: markdown\n")); err != nil {
		t.Fatal(err)
	}
}

// TestEveryWorkerAndStepProblemIsNamedAtOnce proves that the start-up check reports all of them, not the first only.
func TestEveryWorkerAndStepProblemIsNamedAtOnce(t *testing.T) {
	text := "version: 1\nsource:\n  kind: markdown\nworkers:\n  Bad_Name:\n    kind: robot\n  no-command:\n    kind: program\n" +
		"steps:\n  - name: ../x\n  - name: build\n    worker: nobody\n"

	message := loadError(t, projectWithSettings(t, text))

	testproject.AssertContains(t, message,
		`worker name "Bad_Name"`,
		`unknown workers.Bad_Name.kind "robot": use program, agent, human or merge-queue`,
		"workers.no-command.command is missing",
		`steps[0].name "../x"`,
		"steps[0].worker is missing",
		`steps[1].worker "nobody" is not in workers`)
}

const withAgent = "version: 1\nsource:\n  kind: markdown\nworkers:\n  claude:\n    kind: agent\n    harness: claude-code\n    person: true\n" +
	"steps:\n  - name: build\n    kind: build\n    worker: claude\n"

// TestAnAgentWorkerAndItsStepLoad proves the settings shape of a Step that Claude Code does with a person.
func TestAnAgentWorkerAndItsStepLoad(t *testing.T) {
	loaded, err := settings.Load(projectWithSettings(t, withAgent))

	if err != nil {
		t.Fatal(err)
	}
	if !loaded.IsAgent("claude") || !loaded.Workers["claude"].HasPerson() || loaded.Steps[0].Kind != "build" {
		t.Fatalf("Load = %+v", loaded)
	}
}

// TestAPiAgentWorkerLoads proves that an agent Worker can name the Pi Harness.
func TestAPiAgentWorkerLoads(t *testing.T) {
	loaded, err := settings.Load(projectWithSettings(t, strings.Replace(withAgent, "harness: claude-code", "harness: pi", 1)))

	if err != nil || loaded.Workers["claude"].Harness != "pi" {
		t.Fatalf("Load = %+v, %v", loaded, err)
	}
}

// TestAnOpenCodeAgentWorkerLoads proves that the Project Settings accept the OpenCode Harness.
func TestAnOpenCodeAgentWorkerLoads(t *testing.T) {
	text := strings.Replace(withAgent, "harness: claude-code", "harness: opencode", 1)

	loaded, err := settings.Load(projectWithSettings(t, text))

	if err != nil || loaded.Workers["claude"].Harness != "opencode" {
		t.Fatalf("Load = %+v, %v", loaded.Workers, err)
	}
}

// TestAgentHarnessesNamesEachHarnessThatAStepUsesOnce proves which Harness programs the start-up check looks for.
func TestAgentHarnessesNamesEachHarnessThatAStepUsesOnce(t *testing.T) {
	text := strings.Replace(withAgent, "steps:", "  pi:\n    kind: agent\n    harness: pi\n    person: false\nsteps:", 1) +
		"  - name: review\n    kind: review\n    worker: pi\n  - name: docs\n    kind: docs\n    worker: pi\n"
	loaded, err := settings.Load(projectWithSettings(t, text))
	if err != nil {
		t.Fatal(err)
	}

	if harnesses := loaded.AgentHarnesses(); !slices.Equal(harnesses, []string{"claude-code", "pi"}) {
		t.Fatalf("AgentHarnesses = %v", harnesses)
	}
}

// TestAgentHarnessesNamesEachHarnessOnceInStepOrder proves that the OpenCode Harness is listed once, in the order of the Steps.
func TestAgentHarnessesNamesEachHarnessOnceInStepOrder(t *testing.T) {
	text := "version: 1\nsource:\n  kind: markdown\nworkers:\n  open:\n    kind: agent\n    harness: opencode\n    person: false\n" +
		"  first:\n    kind: agent\n    harness: claude-code\n    person: false\n  second:\n    kind: agent\n    harness: claude-code\n    person: false\n" +
		"steps:\n  - name: build\n    kind: build\n    worker: open\n  - name: review\n    kind: review\n    worker: first\n  - name: docs\n    kind: docs\n    worker: second\n"

	loaded, err := settings.Load(projectWithSettings(t, text))

	if err != nil || !reflect.DeepEqual(loaded.AgentHarnesses(), []string{"opencode", "claude-code"}) {
		t.Fatalf("AgentHarnesses = %v, %v", loaded.AgentHarnesses(), err)
	}
}

// TestEveryAgentProblemIsNamedAtOnce proves the start-up check of an agent Worker and its Step.
func TestEveryAgentProblemIsNamedAtOnce(t *testing.T) {
	text := "version: 1\nsource:\n  kind: markdown\nworkers:\n  pi:\n    kind: agent\n    harness: codex\n    command: x\n" +
		"  script:\n    kind: program\n    command: x\n    person: true\n" +
		"steps:\n  - name: build\n    kind: deploy\n    worker: pi\n"

	message := loadError(t, projectWithSettings(t, text))

	testproject.AssertContains(t, message,
		`unknown workers.pi.harness "codex": use claude-code or pi or opencode`,
		"workers.pi.person is missing",
		"workers.pi.command is only for kind: program",
		"workers.script: harness and person are only for kind: agent",
		`unknown steps[0].kind "deploy": use triage, design, build, review, docs, pull-request, merge, unblock, rebase`)
}

// TestEveryStepKindIsAcceptedOnAnAgentStep proves that the settings check knows each built-in Step Kind.
func TestEveryStepKindIsAcceptedOnAnAgentStep(t *testing.T) {
	for _, kind := range prompt.Kinds {
		if _, err := settings.Load(projectWithSettings(t, strings.Replace(withAgent, "    kind: build\n", "    kind: "+kind+"\n", 1))); err != nil {
			t.Errorf("%s: %v", kind, err)
		}
	}
}

const withHuman = "version: 1\nsource:\n  kind: markdown\nworkers:\n  human:\n    kind: human\nsteps:\n  - name: merge\n    worker: human\n"

// TestAHumanWorkerAndItsStepLoad proves the settings shape of a Step that a person does alone.
func TestAHumanWorkerAndItsStepLoad(t *testing.T) {
	loaded, err := settings.Load(projectWithSettings(t, withHuman))

	if err != nil {
		t.Fatal(err)
	}
	if !loaded.HumanStep("merge") || len(loaded.AgentKinds()) != 0 {
		t.Fatalf("Load = %+v", loaded)
	}
}

// TestAHumanWorkerWithACommandHarnessOrPersonIsRefused proves that orka starts nothing for a Human Worker.
func TestAHumanWorkerWithACommandHarnessOrPersonIsRefused(t *testing.T) {
	message := loadError(t, projectWithSettings(t, strings.Replace(withHuman, "    kind: human\n", "    kind: human\n    command: x\n", 1)))

	if message != ".orka/settings.yaml: workers.human: a human Worker takes no command, harness or person" {
		t.Fatalf("message = %q", message)
	}
}

// TestAScriptStepWithAKindIsRefused proves that a Step Kind belongs only to an agent Step.
func TestAScriptStepWithAKindIsRefused(t *testing.T) {
	message := loadError(t, projectWithSettings(t, strings.Replace(withOneStep, "  - name: build\n", "  - name: build\n    kind: build\n", 1)))

	if message != ".orka/settings.yaml: steps[0].kind is only for a Step whose Worker is an agent" {
		t.Fatalf("message = %q", message)
	}
}

// TestAnAgentStepWithNoKindIsRefused proves that an agent always knows which prompt it gets.
func TestAnAgentStepWithNoKindIsRefused(t *testing.T) {
	message := loadError(t, projectWithSettings(t, strings.Replace(withAgent, "    kind: build\n", "", 1)))

	if message != ".orka/settings.yaml: steps[0].kind is missing: use triage, design, build, review, docs, pull-request, merge, unblock, rebase" {
		t.Fatalf("message = %q", message)
	}
}

// TestAGitHubSourceLoadsWithOrWithoutARepo proves the settings of a GitHub Source.
func TestAGitHubSourceLoadsWithOrWithoutARepo(t *testing.T) {
	for _, text := range []string{"version: 1\nsource:\n  kind: github\n", "version: 1\nsource:\n  kind: github\n  repo: jasondilworth56/orka\n"} {
		if _, err := settings.Load(projectWithSettings(t, text)); err != nil {
			t.Errorf("%q: %v", text, err)
		}
	}
}

// TestARepoThatIsNotOwnerAndNameIsRefused proves that the repo cannot send orka's token to another API path.
func TestARepoThatIsNotOwnerAndNameIsRefused(t *testing.T) {
	for _, repo := range []string{"a/b/../../user", "a", "a/b/c", "a/..", "a/.", "a b/c", "a/b?x", "-/x/y"} {
		message := loadError(t, projectWithSettings(t, "version: 1\nsource:\n  kind: github\n  repo: '"+repo+"'\n"))
		if !strings.Contains(message, "is not a GitHub repo") {
			t.Errorf("%q: message = %q", repo, message)
		}
	}
}

// TestARepoOnAMarkdownSourceIsRefused proves that repo belongs only to a GitHub Source.
func TestARepoOnAMarkdownSourceIsRefused(t *testing.T) {
	message := loadError(t, projectWithSettings(t, "version: 1\nsource:\n  kind: markdown\n  repo: a/b\n"))

	if message != ".orka/settings.yaml: source.repo is only for kind: github" {
		t.Fatalf("message = %q", message)
	}
}

// TestABaseBranchLoads proves that the settings can name the Base Branch.
func TestABaseBranchLoads(t *testing.T) {
	loaded, err := settings.Load(projectWithSettings(t, "version: 1\nbase_branch: release/2026\nsource:\n  kind: markdown\n"))

	if err != nil || loaded.BaseBranch != "release/2026" {
		t.Fatalf("Load = %+v, %v", loaded, err)
	}
}

// TestABaseBranchThatIsNotABranchNameIsRefused proves that the name cannot be anything that git refuses or a shell treats in a special way.
func TestABaseBranchThatIsNotABranchNameIsRefused(t *testing.T) {
	for _, name := range []string{"-x", "a b", "a..b", "a/", "a.lock", "a//b", "main;rm", "$(id)", "a."} {
		message := loadError(t, projectWithSettings(t, "version: 1\nbase_branch: '"+name+"'\nsource:\n  kind: markdown\n"))
		if !strings.Contains(message, "base_branch: ") || !strings.Contains(message, "is not a branch name that orka can use") {
			t.Errorf("%q: message = %q", name, message)
		}
	}
}

const withTriage = "version: 1\nsource:\n  kind: markdown\nworkers:\n  human:\n    kind: human\n" +
	"steps:\n  - name: triage\n    kind: triage\n    worker: human\n  - name: build\n    worker: human\n    needs: [triage]\n"

// TestAHumanTriageStepLoads proves that a person can triage, although only an agent Step has any other Step Kind.
func TestAHumanTriageStepLoads(t *testing.T) {
	loaded, err := settings.Load(projectWithSettings(t, withTriage))

	if err != nil {
		t.Fatal(err)
	}
	if first, _ := loaded.FirstStep(); first.Name != "triage" {
		t.Fatalf("FirstStep = %+v", first)
	}
}

// TestAHumanPullRequestStepLoads proves that a person can open the pull request, as ADR 0042 lets any Worker reach the code host.
func TestAHumanPullRequestStepLoads(t *testing.T) {
	text := withTriage + "  - name: pull-request\n    kind: pull-request\n    worker: human\n    needs: [build]\n"

	loaded, err := settings.Load(projectWithSettings(t, text))

	if err != nil {
		t.Fatal(err)
	}
	if !loaded.HasStepKind("pull-request") {
		t.Fatalf("Steps = %+v", loaded.Steps)
	}
}

// TestASecondStepWithNoNeedsNextToATriageStepIsRefused proves that no Step can start before triage.
func TestASecondStepWithNoNeedsNextToATriageStepIsRefused(t *testing.T) {
	message := loadError(t, projectWithSettings(t, strings.Replace(withTriage, "    needs: [triage]\n", "", 1)))

	if message != ".orka/settings.yaml: steps[1].needs is missing: only the triage Step can have no needs" {
		t.Fatalf("message = %q", message)
	}
}

// TestATriageStepWithNeedsIsRefused proves that the triage Step comes first.
func TestATriageStepWithNeedsIsRefused(t *testing.T) {
	text := strings.Replace(withTriage, "    kind: triage\n    worker: human\n", "    kind: triage\n    worker: human\n    needs: [build]\n", 1)

	message := loadError(t, projectWithSettings(t, text))

	testproject.AssertContains(t, message, "steps[0].needs: the triage Step comes first, so it needs no Step")
}

// TestTwoTriageStepsAreRefused proves that a project has at most one triage Step.
func TestTwoTriageStepsAreRefused(t *testing.T) {
	text := strings.Replace(withTriage, "  - name: build\n", "  - name: build\n    kind: triage\n", 1)

	message := loadError(t, projectWithSettings(t, text))

	if message != ".orka/settings.yaml: steps[1]: only one Step can have the kind triage" {
		t.Fatalf("message = %q", message)
	}
}

const withReview = "version: 1\nsource:\n  kind: markdown\nworkers:\n  claude:\n    kind: agent\n    harness: claude-code\n    person: false\n" +
	"steps:\n  - name: review\n    kind: review\n    worker: claude\n"

// withOutcomes gives withReview with the outcomes list in YAML under the review Step.
func withOutcomes(list string) string {
	return withReview + "    outcomes:\n" + list
}

// TestAStepWithNoOutcomesGetsTheOutcomesOfItsStepKindAndFailed proves the default list of a Step.
func TestAStepWithNoOutcomesGetsTheOutcomesOfItsStepKindAndFailed(t *testing.T) {
	loaded, err := settings.Load(projectWithSettings(t, withReview))

	if err != nil {
		t.Fatal(err)
	}
	if got := loaded.StepOutcomes("review"); !reflect.DeepEqual(got, []run.Outcome{"done", "failed"}) {
		t.Fatalf("StepOutcomes = %v", got)
	}
}

// TestAStepWithOutcomesGetsThatListInOrderWithFailedAtTheEnd proves that the settings list replaces the defaults.
func TestAStepWithOutcomesGetsThatListInOrderWithFailedAtTheEnd(t *testing.T) {
	loaded, err := settings.Load(projectWithSettings(t, withOutcomes("      - approved: next\n      - changes-needed: stop\n      - blocked\n")))

	if err != nil {
		t.Fatal(err)
	}
	if got := loaded.StepOutcomes("review"); !reflect.DeepEqual(got, []run.Outcome{"approved", "changes-needed", "blocked", "failed"}) {
		t.Fatalf("StepOutcomes = %v", got)
	}
}

// TestFailedWrittenInTheListKeepsItsPlace proves that orka adds failed only when the list does not name it.
func TestFailedWrittenInTheListKeepsItsPlace(t *testing.T) {
	loaded, err := settings.Load(projectWithSettings(t, withOutcomes("      - failed\n      - approved: next\n")))

	if err != nil {
		t.Fatal(err)
	}
	if got := loaded.StepOutcomes("review"); !reflect.DeepEqual(got, []run.Outcome{"failed", "approved"}) {
		t.Fatalf("StepOutcomes = %v", got)
	}
}

// TestAPlainOutcomeNameOtherThanDoneGetsTheRuleStop proves the default rule of a plain name.
func TestAPlainOutcomeNameOtherThanDoneGetsTheRuleStop(t *testing.T) {
	loaded, err := settings.Load(projectWithSettings(t, withOutcomes("      - done\n      - blocked\n")))

	if err != nil {
		t.Fatal(err)
	}
	if rule := loaded.OutcomeRule("review", "blocked"); rule != settings.RuleStop {
		t.Fatalf("OutcomeRule = %q", rule)
	}
}

// TestAPlainDoneGetsTheRuleNext proves that done goes on when the list does not give it a rule.
func TestAPlainDoneGetsTheRuleNext(t *testing.T) {
	loaded, err := settings.Load(projectWithSettings(t, withOutcomes("      - done\n      - blocked\n")))

	if err != nil {
		t.Fatal(err)
	}
	if rule := loaded.OutcomeRule("review", "done"); rule != settings.RuleNext {
		t.Fatalf("OutcomeRule = %q", rule)
	}
}

// TestAnOutcomeThatTheStepDoesNotListGetsTheRuleStop proves that an old Run Record cannot let a Task go on by mistake.
func TestAnOutcomeThatTheStepDoesNotListGetsTheRuleStop(t *testing.T) {
	loaded, err := settings.Load(projectWithSettings(t, withOutcomes("      - approved: next\n")))

	if err != nil {
		t.Fatal(err)
	}
	if rule := loaded.OutcomeRule("review", "done"); rule != settings.RuleStop {
		t.Fatalf("OutcomeRule = %q", rule)
	}
}

// TestAnOutcomeNameThatBreaksTheNameRuleIsRefused proves that a name which could harm a shell command does not load.
func TestAnOutcomeNameThatBreaksTheNameRuleIsRefused(t *testing.T) {
	message := loadError(t, projectWithSettings(t, withOutcomes("      - approved\n      - Changes Needed\n")))

	testproject.AssertContains(t, message, `steps[0].outcomes[1]: outcome "Changes Needed" is not an Outcome name`)
}

// TestTheSameOutcomeTwiceInOneStepIsRefused proves that each Outcome of a Step has one rule.
func TestTheSameOutcomeTwiceInOneStepIsRefused(t *testing.T) {
	message := loadError(t, projectWithSettings(t, withOutcomes("      - approved: next\n      - approved: stop\n")))

	testproject.AssertContains(t, message, "steps[0].outcomes[1]: the Step already has the Outcome approved")
}

// TestARuleOtherThanNextOrStopIsRefused proves that the loop knows the rule of each Outcome.
func TestARuleOtherThanNextOrStopIsRefused(t *testing.T) {
	message := loadError(t, projectWithSettings(t, withOutcomes("      - approved: go\n")))

	testproject.AssertContains(t, message, `steps[0].outcomes[0]: unknown rule "go": use next or stop`)
}

// TestAnOutcomeMapWithMoreThanOneKeyIsRefused proves that each map item names one Outcome, with its line.
func TestAnOutcomeMapWithMoreThanOneKeyIsRefused(t *testing.T) {
	message := loadError(t, projectWithSettings(t, withOutcomes("      - approved: next\n        blocked: stop\n")))

	testproject.AssertContains(t, message, "line 14: an Outcome is a name, or one name and its rule")
}

// TestOutcomesThatAreNotAListAreRefused proves the message when outcomes is a plain value.
func TestOutcomesThatAreNotAListAreRefused(t *testing.T) {
	message := loadError(t, projectWithSettings(t, withReview+"    outcomes: approved\n"))

	testproject.AssertContains(t, message, "line 13: outcomes must be a list of Outcome names")
}

// TestFailedWithTheRuleNextIsRefused proves that a failed Run never lets a Task go on.
func TestFailedWithTheRuleNextIsRefused(t *testing.T) {
	message := loadError(t, projectWithSettings(t, withOutcomes("      - approved: next\n      - failed: next\n")))

	testproject.AssertContains(t, message, "steps[0].outcomes[1]: the rule of failed is always stop")
}

// TestAnEmptyOutcomesListIsRefused proves that a Step cannot have failed as its only Outcome by mistake.
func TestAnEmptyOutcomesListIsRefused(t *testing.T) {
	message := loadError(t, projectWithSettings(t, withReview+"    outcomes: []\n"))

	testproject.AssertContains(t, message, "steps[0].outcomes is empty")
}

// TestMoreThanNineOutcomesWithFailedAreRefused proves that each Outcome of a Step gets a key on the board.
func TestMoreThanNineOutcomesWithFailedAreRefused(t *testing.T) {
	message := loadError(t, projectWithSettings(t, withOutcomes(
		"      - a1\n      - a2\n      - a3\n      - a4\n      - a5\n      - a6\n      - a7\n      - a8\n      - a9\n")))

	testproject.AssertContains(t, message, "steps[0].outcomes has 10 Outcomes with failed: the maximum is 9")
}

// withRebase gives withTriage with a rebase Step that a person does.
const withRebase = withTriage + "  - name: rebase\n    kind: rebase\n    worker: human\n"

// TestARebaseStepWithNoNeedsLoadsNextToATriageStep proves that the rebase Step stays apart from the flow of the other Steps.
func TestARebaseStepWithNoNeedsLoadsNextToATriageStep(t *testing.T) {
	loaded, err := settings.Load(projectWithSettings(t, withRebase))

	if err != nil {
		t.Fatal(err)
	}
	if rebase, found := loaded.RebaseStep(); !found || rebase.Name != "rebase" {
		t.Fatalf("RebaseStep = %+v, %v", rebase, found)
	}
}

// TestTheRebaseStepIsNeverTheFirstStep proves that a new Task does not start with a rebase Run.
func TestTheRebaseStepIsNeverTheFirstStep(t *testing.T) {
	text := "version: 1\nsource:\n  kind: markdown\nworkers:\n  human:\n    kind: human\n" +
		"steps:\n  - name: rebase\n    kind: rebase\n    worker: human\n  - name: build\n    worker: human\n"

	loaded, err := settings.Load(projectWithSettings(t, text))

	if err != nil {
		t.Fatal(err)
	}
	if first, _ := loaded.FirstStep(); first.Name != "build" {
		t.Fatalf("FirstStep = %+v", first)
	}
}

// TestARebaseStepWithNeedsIsRefused proves that orka, not another Step, starts the rebase Step.
func TestARebaseStepWithNeedsIsRefused(t *testing.T) {
	message := loadError(t, projectWithSettings(t, withRebase+"    needs: [build]\n"))

	if message != ".orka/settings.yaml: steps[2].needs: orka starts the rebase Step on a conflict, so it needs no Step" {
		t.Fatalf("message = %q", message)
	}
}

// TestAStepThatNeedsTheRebaseStepIsRefused proves that no Step waits for a rebase that may never happen.
func TestAStepThatNeedsTheRebaseStepIsRefused(t *testing.T) {
	message := loadError(t, projectWithSettings(t, withRebase+"  - name: docs\n    worker: human\n    needs: [rebase]\n"))

	if message != `.orka/settings.yaml: steps[3].needs "rebase": no Step can need the rebase Step` {
		t.Fatalf("message = %q", message)
	}
}

// TestTwoRebaseStepsAreRefused proves that a project has at most one rebase Step.
func TestTwoRebaseStepsAreRefused(t *testing.T) {
	message := loadError(t, projectWithSettings(t, withRebase+"  - name: rebase-again\n    kind: rebase\n    worker: human\n"))

	if message != ".orka/settings.yaml: steps[3]: only one Step can have the kind rebase" {
		t.Fatalf("message = %q", message)
	}
}

// TestARebaseStepGetsResolvedThatGoesOnAndCannotResolveThatStops proves the Outcomes of the rebase Step Kind (ADR 0028).
func TestARebaseStepGetsResolvedThatGoesOnAndCannotResolveThatStops(t *testing.T) {
	loaded, err := settings.Load(projectWithSettings(t, withRebase))

	if err != nil {
		t.Fatal(err)
	}
	if got := loaded.StepOutcomes("rebase"); !reflect.DeepEqual(got, []run.Outcome{"resolved", "cannot-resolve", "failed"}) {
		t.Fatalf("StepOutcomes = %v", got)
	}
	if next, stop := loaded.OutcomeRule("rebase", "resolved"), loaded.OutcomeRule("rebase", "cannot-resolve"); next != settings.RuleNext || stop != settings.RuleStop {
		t.Fatalf("rules = %q, %q", next, stop)
	}
}

const withBuildAndReview = "version: 1\nsource:\n  kind: markdown\nworkers:\n  claude:\n    kind: agent\n    harness: claude-code\n    person: false\n" +
	"steps:\n  - name: build\n    kind: build\n    worker: claude\n  - name: docs\n    kind: docs\n    worker: claude\n" +
	"  - name: review\n    kind: review\n    worker: claude\n    needs: [build]\n"

// anUnblockStep is an unblock Step that an agent does, which a project with a back to rule needs.
const anUnblockStep = "  - name: unblock\n    kind: unblock\n    worker: claude\n"

// withReviewOutcomes gives withBuildAndReview with the outcomes list in YAML under the review Step, and an unblock Step.
func withReviewOutcomes(list string) string {
	return withBuildAndReview + "    outcomes:\n" + list + anUnblockStep
}

// TestABackToRuleWithNoUnblockStepIsRefused proves that a loop at its maximum always has an unblock Run to wait for (ADR 0022).
func TestABackToRuleWithNoUnblockStepIsRefused(t *testing.T) {
	text := withBuildAndReview + "    outcomes:\n      - done\n      - changes-needed: {back to: build}\n"

	message := loadError(t, projectWithSettings(t, text))

	testproject.AssertContains(t, message, `steps[2].outcomes[1]: a "back to" rule needs a Step with the kind unblock`)
}

// TestAHumanUnblockStepLoads proves that a person can be the unblock Worker (ADR 0022).
func TestAHumanUnblockStepLoads(t *testing.T) {
	text := strings.Replace(withReviewOutcomes("      - done\n      - changes-needed: {back to: build}\n"),
		"workers:\n", "workers:\n  human:\n    kind: human\n", 1)
	text = strings.Replace(text, anUnblockStep, "  - name: unblock\n    kind: unblock\n    worker: human\n", 1)

	loaded, err := settings.Load(projectWithSettings(t, text))
	if err != nil {
		t.Fatal(err)
	}

	if unblock, found := loaded.UnblockStep(); !found || !loaded.HumanStep(unblock.Name) {
		t.Fatalf("UnblockStep = %+v, %v", unblock, found)
	}
}

// TestABackToRuleReadsAsTheRuleBackWithItsStep proves that the map form names the Step that the Task goes back to.
func TestABackToRuleReadsAsTheRuleBackWithItsStep(t *testing.T) {
	loaded, err := settings.Load(projectWithSettings(t, withReviewOutcomes("      - done\n      - changes-needed: {back to: build}\n")))
	if err != nil {
		t.Fatal(err)
	}

	target, isBack := loaded.BackToTarget("review", "changes-needed")

	if rule := loaded.OutcomeRule("review", "changes-needed"); rule != settings.RuleBack || !isBack || target != "build" {
		t.Fatalf("rule = %q, target = %q, back = %v", rule, target, isBack)
	}
}

// TestAnOutcomeWithAnotherRuleHasNoBackToTarget proves that only a back to rule sends the Task back.
func TestAnOutcomeWithAnotherRuleHasNoBackToTarget(t *testing.T) {
	loaded, err := settings.Load(projectWithSettings(t, withReviewOutcomes("      - done\n      - changes-needed: {back to: build}\n")))
	if err != nil {
		t.Fatal(err)
	}

	if target, isBack := loaded.BackToTarget("review", "done"); isBack {
		t.Fatalf("done goes back to %q", target)
	}
}

// TestABackToRuleWhoseStepIsNotANeedIsRefused proves that a Task cannot go back to a Step that does not come before.
func TestABackToRuleWhoseStepIsNotANeedIsRefused(t *testing.T) {
	message := loadError(t, projectWithSettings(t, withReviewOutcomes("      - done\n      - changes-needed: {back to: docs}\n")))

	testproject.AssertContains(t, message, `steps[2].outcomes[1]: back to "docs" is not a Step that review needs`)
}

// TestABackToRuleToItsOwnStepIsRefused proves that a Step cannot send the Task back to itself.
func TestABackToRuleToItsOwnStepIsRefused(t *testing.T) {
	message := loadError(t, projectWithSettings(t, withReviewOutcomes("      - done\n      - changes-needed: {back to: review}\n")))

	testproject.AssertContains(t, message, `steps[2].outcomes[1]: back to "review" is not a Step that review needs`)
}

// TestABackToRuleToAStepNeededThroughAnotherStepLoads proves that the target can be any earlier Step, not only a direct need.
func TestABackToRuleToAStepNeededThroughAnotherStepLoads(t *testing.T) {
	text := withBuildAndReview + "  - name: ship\n    kind: merge\n    worker: claude\n    needs: [review]\n    outcomes:\n      - done\n      - conflict: {back to: build}\n" + anUnblockStep

	if _, err := settings.Load(projectWithSettings(t, text)); err != nil {
		t.Fatal(err)
	}
}

// TestFailedWithABackToRuleIsRefused proves that a failed Run never sends the Task back.
func TestFailedWithABackToRuleIsRefused(t *testing.T) {
	message := loadError(t, projectWithSettings(t, withReviewOutcomes("      - done\n      - failed: {back to: build}\n")))

	testproject.AssertContains(t, message, "steps[2].outcomes[1]: the rule of failed is always stop")
}

// TestARuleMapWithAnUnknownKeyIsRefused proves that a typo in the back to key does not load.
func TestARuleMapWithAnUnknownKeyIsRefused(t *testing.T) {
	message := loadError(t, projectWithSettings(t, withReviewOutcomes("      - done\n      - changes-needed: {back: build}\n")))

	testproject.AssertContains(t, message, "line 22: a rule that is a map has one key, back to, with a Step name")
}

// TestThePlainRuleBackIsRefused proves that the rule back always names its Step.
func TestThePlainRuleBackIsRefused(t *testing.T) {
	message := loadError(t, projectWithSettings(t, withReviewOutcomes("      - done\n      - changes-needed: back\n")))

	testproject.AssertContains(t, message, `steps[2].outcomes[1]: unknown rule "back"`)
}

// TestABackToRuleWithAMaximumReadsTheMaximum proves that the max key sets how many times the rule sends the Task back.
func TestABackToRuleWithAMaximumReadsTheMaximum(t *testing.T) {
	loaded, err := settings.Load(projectWithSettings(t, withReviewOutcomes("      - done\n      - changes-needed: {back to: build, max: 3}\n")))
	if err != nil {
		t.Fatal(err)
	}

	if maximum := loaded.BackToMaximum("review", "changes-needed"); maximum != 3 {
		t.Fatalf("maximum = %d", maximum)
	}
}

// TestABackToRuleWithNoMaximumUsesTheDefault proves that a back to rule without max sends the Task back the default number of times.
func TestABackToRuleWithNoMaximumUsesTheDefault(t *testing.T) {
	loaded, err := settings.Load(projectWithSettings(t, withReviewOutcomes("      - done\n      - changes-needed: {back to: build}\n")))
	if err != nil {
		t.Fatal(err)
	}

	if maximum := loaded.BackToMaximum("review", "changes-needed"); maximum != settings.DefaultBackToMax {
		t.Fatalf("maximum = %d, want %d", maximum, settings.DefaultBackToMax)
	}
}

// TestABackToMaximumBelowOneIsRefused proves that a back to rule cannot allow zero rounds.
func TestABackToMaximumBelowOneIsRefused(t *testing.T) {
	message := loadError(t, projectWithSettings(t, withReviewOutcomes("      - done\n      - changes-needed: {back to: build, max: 0}\n")))

	testproject.AssertContains(t, message, "max is a whole number of 1 or more")
}

// TestTheUnblockStepIsNotTheFirstStepEvenWithNoNeeds proves that a new Task starts with a Step that orka does not start at a maximum.
func TestTheUnblockStepIsNotTheFirstStepEvenWithNoNeeds(t *testing.T) {
	loaded := settings.Settings{Steps: []settings.Step{{Name: "unblock", Kind: "unblock"}, {Name: "build", Kind: "build"}}}

	if first, found := loaded.FirstStep(); !found || first.Name != "build" {
		t.Fatalf("first = %+v, found = %v", first, found)
	}
}

const withMergeQueue = "version: 1\nsource:\n  kind: github\n  repo: owner/project\nworkers:\n  queue:\n    kind: merge-queue\n" +
	"steps:\n  - name: merge\n    worker: queue\n"

// TestAMergeQueueStepWithNoKindLoads proves the settings of the Merge Queue that the docs show.
func TestAMergeQueueStepWithNoKindLoads(t *testing.T) {
	loaded, err := settings.Load(projectWithSettings(t, withMergeQueue))

	if err != nil || !loaded.MergeQueueStep("merge") || !loaded.HasMergeQueue() {
		t.Fatalf("Load = %v; merge queue Step = %v", err, loaded.MergeQueueStep("merge"))
	}
}

// TestAMergeQueueWithAMarkdownSourceIsRefused proves that the Merge Queue needs GitHub pull requests.
func TestAMergeQueueWithAMarkdownSourceIsRefused(t *testing.T) {
	message := loadError(t, projectWithSettings(t, strings.Replace(withMergeQueue, "  kind: github\n  repo: owner/project\n", "  kind: markdown\n", 1)))

	testproject.AssertContains(t, message, "workers.queue: the merge queue merges GitHub pull requests, so it needs source kind: github")
}

// TestAMergeQueueStepWithAKindIsRefused proves that the Merge Queue Step has no Step Kind.
func TestAMergeQueueStepWithAKindIsRefused(t *testing.T) {
	message := loadError(t, projectWithSettings(t, strings.Replace(withMergeQueue, "    worker: queue\n", "    worker: queue\n    kind: merge\n", 1)))

	testproject.AssertContains(t, message, "steps[0].kind is not for a Step whose Worker is the merge queue")
}

// TestAMergeQueueWithACommandIsRefused proves that orka runs the Merge Queue itself.
func TestAMergeQueueWithACommandIsRefused(t *testing.T) {
	message := loadError(t, projectWithSettings(t, strings.Replace(withMergeQueue, "    kind: merge-queue\n", "    kind: merge-queue\n    command: x\n", 1)))

	testproject.AssertContains(t, message, "workers.queue: the merge queue takes no command, harness or person")
}

// workersWithPerson gives Settings with an agent Worker "agent" whose person value is person, and a program Worker "script".
func workersWithPerson(person bool) settings.Settings {
	return settings.Settings{Workers: map[string]settings.Worker{
		"agent":  {Kind: "agent", Harness: "claude-code", Person: &person},
		"script": {Kind: "program", Command: "./do.sh"},
	}}
}

// TestTheHITLTaskModeAddsAPersonToAnAgentThatWorksAlone proves that HITL wins over person: false.
func TestTheHITLTaskModeAddsAPersonToAnAgentThatWorksAlone(t *testing.T) {
	if !workersWithPerson(false).PersonJoins("agent", task.HITL) {
		t.Fatal("no person joins a HITL Task")
	}
}

// TestTheAFKTaskModeLetsAnAgentWithAPersonWorkAlone proves that AFK wins over person: true.
func TestTheAFKTaskModeLetsAnAgentWithAPersonWorkAlone(t *testing.T) {
	if workersWithPerson(true).PersonJoins("agent", task.AFK) {
		t.Fatal("a person joins an AFK Task")
	}
}

// TestATaskWithNoTaskModeUsesThePersonValueOfTheWorker proves that a Task with no Task Mode changes nothing.
func TestATaskWithNoTaskModeUsesThePersonValueOfTheWorker(t *testing.T) {
	if !workersWithPerson(true).PersonJoins("agent", task.NoMode) || workersWithPerson(false).PersonJoins("agent", task.NoMode) {
		t.Fatal("PersonJoins does not follow the person value of the Worker")
	}
}

// TestTheHITLTaskModeAddsNoPersonToAProgramWorker proves that the Task Mode changes only agent Workers.
func TestTheHITLTaskModeAddsNoPersonToAProgramWorker(t *testing.T) {
	if workersWithPerson(true).PersonJoins("script", task.HITL) {
		t.Fatal("a person joins a program Worker")
	}
}

// TestAStepWithALabelConditionLoads proves that a Step can name the Task Label that it needs.
func TestAStepWithALabelConditionLoads(t *testing.T) {
	loaded, err := settings.Load(projectWithSettings(t, withTriage+"    only_with_label: orka:review\n"))

	if err != nil {
		t.Fatal(err)
	}
	if got := loaded.Steps[1].OnlyWithLabel; got == nil || *got != "orka:review" {
		t.Fatalf("only_with_label = %v", got)
	}
}

// TestALabelConditionThatIsNotAnOrdinaryLabelIsRefused proves that the settings check names each label that orka cannot read.
func TestALabelConditionThatIsNotAnOrdinaryLabelIsRefused(t *testing.T) {
	cases := map[string]struct{ value, want string }{
		"empty":             {`""`, "steps[1].only_with_label: orka cannot read an empty label"},
		"space at the end":  {`"orka:triage "`, `steps[1].only_with_label "orka:triage ": remove the space at the start or end`},
		"too long":          {`"` + strings.Repeat("a", 51) + `"`, "steps[1].only_with_label: a label has at most 50 characters"},
		"control character": {`"a\tb"`, "steps[1].only_with_label: a label has no control characters"},
		"in progress label": {"Orka:In Progress", `orka writes this label itself, so use another label`},
		"waiting label":     {`"orka:waiting: human"`, `orka writes this label itself, so use another label`},
		"waiting reason":    {`"orka:waiting: cannot rebase"`, `orka writes this label itself, so use another label`},
		"skip label":        {"orka:skip", `orka writes this label itself, so use another label`},
		"not done label":    {`"orka:not done: punted"`, `orka writes this label itself, so use another label`},
	}
	for name, given := range cases {
		message := loadError(t, projectWithSettings(t, withTriage+"    only_with_label: "+given.value+"\n"))

		if !strings.Contains(message, given.want) {
			t.Errorf("%s: message = %q, want it to contain %q", name, message, given.want)
		}
	}
}

// TestALabelConditionThatIsAListIsRefused proves that one Step names one label.
func TestALabelConditionThatIsAListIsRefused(t *testing.T) {
	message := loadError(t, projectWithSettings(t, withTriage+"    only_with_label: [a, b]\n"))

	testproject.AssertContains(t, message, "line 14: cannot unmarshal !!seq into string")
}

// TestALabelConditionOnTheRebaseStepIsRefused proves that a conflict, and not the flow, starts the rebase Step.
func TestALabelConditionOnTheRebaseStepIsRefused(t *testing.T) {
	message := loadError(t, projectWithSettings(t, withRebase+"    only_with_label: orka:rebase\n"))

	testproject.AssertContains(t, message, "steps[2].only_with_label: orka starts a rebase Step on its own, so it has no label")
}

// TestAStepThatListsTheSkippedOutcomeIsRefused proves that only orka writes the Outcome skipped.
func TestAStepThatListsTheSkippedOutcomeIsRefused(t *testing.T) {
	message := loadError(t, projectWithSettings(t, withOutcomes("      - done\n      - skipped\n")))

	testproject.AssertContains(t, message, "steps[0].outcomes: skipped is only for orka to write when a Step does not run")
}
