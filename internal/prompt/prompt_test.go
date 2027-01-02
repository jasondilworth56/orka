package prompt_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jasondilworth56/orka/internal/prompt"
	"github.com/jasondilworth56/orka/internal/task"
	"github.com/jasondilworth56/orka/internal/testproject"
)

var fixLogin = task.Task{ID: "fix-login", Title: "Fix the login"}

var doneOrFailed = []string{"done", "failed"}

// writeOverride writes .orka/prompts/<kind>.md in the project.
func writeOverride(t *testing.T, project, kind, content string) {
	t.Helper()
	folder := filepath.Join(project, ".orka", "prompts")
	if err := os.MkdirAll(folder, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, kind+".md"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// build loads the prompts of the project for the build kind and builds one prompt.
func build(t *testing.T, project string, input prompt.Input) string {
	t.Helper()
	prompts, problems := prompt.Load(project, []string{"build", "design"})
	if len(problems) != 0 {
		t.Fatal(problems)
	}
	built, err := prompts.Build(input)
	if err != nil {
		t.Fatal(err)
	}
	return built
}

// TestThePromptHoldsTheKindTheTaskAndTheReportCommands proves what an agent with a person gets.
func TestThePromptHoldsTheKindTheTaskAndTheReportCommands(t *testing.T) {
	built := build(t, t.TempDir(), prompt.Input{Kind: "build", Task: fixLogin, Body: "The body.", Person: true, Orka: "/bin/orka", Outcomes: doneOrFailed})

	testproject.AssertContains(t, built,
		"You do the build Step",
		"Task ID: fix-login\nTitle: Fix the login\n\nThe body.\n",
		`/bin/orka report --outcome <outcome> --summary`,
		`/bin/orka question ask --text`,
		`/bin/orka question answer --text`)
}

// TestAnAgentWithAPersonIsToldToWaitForEachAnswerBeforeItReports proves that a Question in the chat alone is not enough.
func TestAnAgentWithAPersonIsToldToWaitForEachAnswerBeforeItReports(t *testing.T) {
	built := build(t, t.TempDir(), prompt.Input{Kind: "build", Task: fixLogin, Person: true, Orka: "orka", Outcomes: doneOrFailed})

	testproject.AssertContains(t, built,
		"Ask the person here, and wait for the answer.",
		"Do not only write a question in your reply or in a file.",
		"Do not report until the person has answered each Question.")
}

// TestAnAgentThatWorksAloneGivesEachChoiceInItsSummary proves that a choice with nobody to ask is still visible.
func TestAnAgentThatWorksAloneGivesEachChoiceInItsSummary(t *testing.T) {
	built := build(t, t.TempDir(), prompt.Input{Kind: "build", Task: fixLogin, Orka: "orka", Outcomes: doneOrFailed})

	testproject.AssertContains(t, built, "choose the option that you recommend, and give the choice and the reason in your summary.")
}

// TestTheDesignPromptKeepsTheWholeDesignInTheReportSummary proves that a design Run writes no design file.
func TestTheDesignPromptKeepsTheWholeDesignInTheReportSummary(t *testing.T) {
	prompts, problems := prompt.Load(t.TempDir(), []string{"design"})
	if len(problems) != 0 {
		t.Fatal(problems)
	}

	built, err := prompts.Build(prompt.Input{Kind: "design", Task: fixLogin, Orka: "orka", Outcomes: doneOrFailed})

	if err != nil {
		t.Fatal(err)
	}
	testproject.AssertContains(t, built, "do not write files.", "Put the whole design in your report summary")
	if strings.Contains(built, "write it to a file") {
		t.Fatalf("the design prompt asks for a file: %q", built)
	}
}

// TestAnAgentWithNoPersonIsToldNotToAsk proves decision 6a in the prompt.
func TestAnAgentWithNoPersonIsToldNotToAsk(t *testing.T) {
	built := build(t, t.TempDir(), prompt.Input{Kind: "build", Task: fixLogin, Orka: "orka", Outcomes: doneOrFailed})

	if strings.Contains(built, "question ask") || !strings.Contains(built, "You work alone.") {
		t.Fatalf("prompt = %q", built)
	}
}

// TestEveryStepKindHasADefaultPrompt proves that a project needs no override for any built-in Step Kind.
func TestEveryStepKindHasADefaultPrompt(t *testing.T) {
	prompts, problems := prompt.Load(t.TempDir(), prompt.Kinds)
	if len(problems) != 0 {
		t.Fatal(problems)
	}
	for _, kind := range prompt.Kinds {
		built, err := prompts.Build(prompt.Input{Kind: kind, Task: fixLogin, Orka: "orka", Outcomes: doneOrFailed})
		if err != nil || !strings.HasPrefix(built, "You do the "+strings.ReplaceAll(kind, "-", " ")+" Step") {
			t.Errorf("%s: prompt = %q, %v", kind, built, err)
		}
	}
}

// TestAnOverrideReplacesTheDefaultPrompt proves ADR 0018.
func TestAnOverrideReplacesTheDefaultPrompt(t *testing.T) {
	project := t.TempDir()
	writeOverride(t, project, "build", "Use the house style.\n")

	built := build(t, project, prompt.Input{Kind: "build", Task: fixLogin, Orka: "orka", Outcomes: doneOrFailed})

	if !strings.HasPrefix(built, "Use the house style.\n\n## The Task") {
		t.Fatalf("prompt = %q", built)
	}
}

// TestAnOverrideIsReadOnlyWhenOrkaStarts proves that a later change to the file cannot reach an agent unchecked.
func TestAnOverrideIsReadOnlyWhenOrkaStarts(t *testing.T) {
	project := t.TempDir()
	writeOverride(t, project, "build", "First.\n")
	prompts, problems := prompt.Load(project, []string{"build", "design"})
	if len(problems) != 0 {
		t.Fatal(problems)
	}
	writeOverride(t, project, "build", "Second.\n")

	built, err := prompts.Build(prompt.Input{Kind: "build", Task: fixLogin, Orka: "orka", Outcomes: doneOrFailed})

	if err != nil || !strings.HasPrefix(built, "First.") {
		t.Fatalf("prompt = %q, %v", built, err)
	}
}

// TestAnOverrideThatOrkaCannotUseIsRefused proves the start-up check of ADR 0018.
func TestAnOverrideThatOrkaCannotUseIsRefused(t *testing.T) {
	cases := map[string]func(project string){
		"empty":     func(project string) { writeOverride(t, project, "build", "  \n") },
		"not UTF-8": func(project string) { writeOverride(t, project, "build", "\xff\xfe") },
		"symlink": func(project string) {
			writeOverride(t, project, "review", "x")
			if err := os.Symlink("review.md", filepath.Join(project, ".orka", "prompts", "build.md")); err != nil {
				t.Fatal(err)
			}
		},
	}
	for name, makeOverride := range cases {
		project := t.TempDir()
		makeOverride(project)

		if _, problems := prompt.Load(project, []string{"build", "design"}); len(problems) != 1 {
			t.Errorf("%s: problems = %v", name, problems)
		}
	}
}

// TestControlCharactersFromTheTaskAreRemoved proves that a Task cannot send escape sequences to the person's terminal.
func TestControlCharactersFromTheTaskAreRemoved(t *testing.T) {
	hostile := task.Task{ID: "fix-login", Title: "a\x1b]52;c;eA==\x07b"}

	built := build(t, t.TempDir(), prompt.Input{Kind: "build", Task: hostile, Body: "line\u009bone\n\tindented\x00", Orka: "orka", Outcomes: doneOrFailed})

	if strings.ContainsAny(built, "\x1b\x07\x00\u009b") || !strings.Contains(built, "Title: a]52;c;eA==b") || !strings.Contains(built, "lineone\n\tindented") {
		t.Fatalf("prompt = %q", built)
	}
}

// TestThePromptGivesTheThreeBranchesAndLeavesStyleToTheRules proves that orka names the Run Branch, the Task Branch and
// the Base Branch, and gives no commit style of its own.
func TestThePromptGivesTheThreeBranchesAndLeavesStyleToTheRules(t *testing.T) {
	built := build(t, t.TempDir(), prompt.Input{Kind: "build", Task: fixLogin, Orka: "orka", Outcomes: doneOrFailed, BaseBranch: "staging",
		TaskBranch: "orka/7-fix-login", RunBranch: "orka-runs/7/build-1"})

	testproject.AssertContains(t, built, "## Where to start",
		"You work in a Worktree of the Run Branch orka-runs/7/build-1. It starts from the Task Branch orka/7-fix-login, which starts from the Base Branch, staging.",
		"Commit all of your changes before you report.", "Follow your own rules and the repository's rules")
	if strings.Contains(built, "commit your work") {
		t.Fatalf("the prompt says how to commit: %q", built)
	}
}

// TestThePromptTellsTheAgentNotToPush proves that only orka pushes, so origin never sees a Run Branch.
func TestThePromptTellsTheAgentNotToPush(t *testing.T) {
	built := build(t, t.TempDir(), prompt.Input{Kind: "build", Task: fixLogin, Orka: "orka", Outcomes: doneOrFailed, BaseBranch: "main",
		TaskBranch: "orka/7-fix-login", RunBranch: "orka-runs/7/build-1"})

	testproject.AssertContains(t, built, "do not push.", "orka puts your commits on the Task Branch, pushes it")
}

// TestThePromptTellsTheAgentThatARewriteMustKeepLaterJoins proves that an agent learns the rule before orka report refuses it.
func TestThePromptTellsTheAgentThatARewriteMustKeepLaterJoins(t *testing.T) {
	built := build(t, t.TempDir(), prompt.Input{Kind: "build", Task: fixLogin, Orka: "orka", Outcomes: doneOrFailed, BaseBranch: "main",
		TaskBranch: "orka/7-fix-login", RunBranch: "orka-runs/7/build-1"})

	testproject.AssertContains(t, built, "keep each commit that joined the Task Branch after you started")
}

// TestThePromptNamesEachOutcomeOfTheStepInOrder proves that the agent learns the Step's list from its prompt.
func TestThePromptNamesEachOutcomeOfTheStepInOrder(t *testing.T) {
	built := build(t, t.TempDir(), prompt.Input{Kind: "build", Task: fixLogin, Orka: "orka", Outcomes: []string{"approved", "changes-needed", "blocked", "failed"}})

	testproject.AssertContains(t, built, "End the Run with one of these Outcomes: approved, changes-needed, blocked or failed.")
}

// TestAPromptWithNoOutcomesIsRefused proves that an agent never gets a prompt that cannot tell it how to end.
func TestAPromptWithNoOutcomesIsRefused(t *testing.T) {
	prompts, problems := prompt.Load(t.TempDir(), []string{"build"})
	if len(problems) != 0 {
		t.Fatal(problems)
	}

	if _, err := prompts.Build(prompt.Input{Kind: "build", Task: fixLogin, Orka: "orka"}); err == nil {
		t.Fatal("Build gave no error")
	}
}

// TestAnAgentIsToldNotToOpenAPullRequestWhenAPullRequestStepOpensIt proves that only the pull request Step opens it.
func TestAnAgentIsToldNotToOpenAPullRequestWhenAPullRequestStepOpensIt(t *testing.T) {
	built := build(t, t.TempDir(), prompt.Input{Kind: "build", Task: fixLogin, Orka: "orka", BaseBranch: "main", TaskBranch: "orka/7-fix-login", RunBranch: "orka-runs/7/build-1",
		Outcomes: doneOrFailed, PullRequestStep: true})

	testproject.AssertContains(t, built, "Do not open a pull request. The pull request Step of this Task opens it.")
	if strings.Contains(built, "rules for commits and pull requests") {
		t.Fatalf("the prompt leaves pull requests to the rules: %q", built)
	}
}

// TestThePullRequestAgentIsToldToFollowThePullRequestRules proves that the pull request Step is not told to leave its own work.
func TestThePullRequestAgentIsToldToFollowThePullRequestRules(t *testing.T) {
	prompts, problems := prompt.Load(t.TempDir(), []string{"pull-request"})
	if len(problems) != 0 {
		t.Fatal(problems)
	}

	built, err := prompts.Build(prompt.Input{Kind: "pull-request", Task: fixLogin, Orka: "orka", BaseBranch: "main", TaskBranch: "orka/7-fix-login", RunBranch: "orka-runs/7/build-1",
		Outcomes: doneOrFailed, PullRequestStep: true})

	if err != nil {
		t.Fatal(err)
	}
	testproject.AssertContains(t, built, "You do the pull request Step", "Follow your own rules and the repository's rules for commits and pull requests.")
	if strings.Contains(built, "Do not open a pull request.") {
		t.Fatalf("the pull request agent is told not to open one: %q", built)
	}
}

// TestTheRebasePromptGivesTheTaskBranchAndTheRefToRebaseOn proves that a rebase agent knows what to rebase, and on what.
func TestTheRebasePromptGivesTheTaskBranchAndTheRefToRebaseOn(t *testing.T) {
	prompts, problems := prompt.Load(t.TempDir(), []string{"rebase"})
	if len(problems) != 0 {
		t.Fatal(problems)
	}

	built, err := prompts.Build(prompt.Input{Kind: "rebase", Task: fixLogin, Orka: "orka", BaseBranch: "main", TaskBranch: "orka/7-fix-login",
		RebaseOnto: "origin/main", Outcomes: []string{"resolved", "cannot-resolve", "failed"}})

	if err != nil {
		t.Fatal(err)
	}
	testproject.AssertContains(t, built, "You do the rebase Step",
		"You work in a Worktree of the Task Branch orka/7-fix-login. orka could not rebase it on origin/main",
		"do not push.", "orka pushes the Task Branch and removes the Worktree.")
	if strings.Contains(built, "Run Branch") {
		t.Fatalf("the rebase prompt names a Run Branch: %q", built)
	}
}

// TestAnAgentIsToldHowToReadEarlierRunsOnlyWhenTheyExist proves that a Run with no earlier Runs gets no extra text.
func TestAnAgentIsToldHowToReadEarlierRunsOnlyWhenTheyExist(t *testing.T) {
	with := build(t, t.TempDir(), prompt.Input{Kind: "build", Task: fixLogin, Orka: "/bin/orka", Outcomes: doneOrFailed, EarlierRuns: true})
	without := build(t, t.TempDir(), prompt.Input{Kind: "build", Task: fixLogin, Orka: "/bin/orka", Outcomes: doneOrFailed})

	testproject.AssertContains(t, with, "## Earlier Runs", "    /bin/orka runs\n")
	if strings.Contains(without, "Earlier Runs") || strings.Contains(without, "orka runs") {
		t.Fatalf("a Run with no earlier Runs got text about them:\n%s", without)
	}
}

// TestADesignAgentIsToldHowToSplitATaskThatIsTooLarge proves that only the design Step Kind gets the text about a split.
func TestADesignAgentIsToldHowToSplitATaskThatIsTooLarge(t *testing.T) {
	design := build(t, t.TempDir(), prompt.Input{Kind: "design", Task: fixLogin, Orka: "/bin/orka", Outcomes: doneOrFailed})
	buildPrompt := build(t, t.TempDir(), prompt.Input{Kind: "build", Task: fixLogin, Orka: "/bin/orka", Outcomes: doneOrFailed})

	testproject.AssertContains(t, design, "## If the Task is too large", "`/bin/orka task create --title <title> --body <body>`", "Then report done.")
	if strings.Contains(buildPrompt, "task create") {
		t.Fatalf("a build prompt got text about a split:\n%s", buildPrompt)
	}
}

// TestAnAgentAfterABackToRuleIsToldToActOnEachFinding proves that the prompt asks for a reason for each finding that changes no code.
func TestAnAgentAfterABackToRuleIsToldToActOnEachFinding(t *testing.T) {
	built := build(t, t.TempDir(), prompt.Input{Kind: "build", Task: fixLogin, Orka: "/bin/orka", Outcomes: doneOrFailed, EarlierRuns: true, SentBack: true})

	testproject.AssertContains(t, built, "Act on each finding", "say why in your summary", "/bin/orka runs")
}

// TestAContinuedRunIsToldItsQuestionsAndToAskTheOpenOneAgainWithoutRecordingIt proves what a new session of a Waiting Run gets.
func TestAContinuedRunIsToldItsQuestionsAndToAskTheOpenOneAgainWithoutRecordingIt(t *testing.T) {
	questions := []prompt.PastQuestion{
		{Text: "Which store?", Options: []string{"file", "table"}, Answer: "table"},
		{Text: "Which name?", Options: []string{"a", "b"}},
	}

	built := build(t, t.TempDir(), prompt.Input{Kind: "build", Task: fixLogin, Person: true, Orka: "orka", Outcomes: doneOrFailed, Questions: questions})

	testproject.AssertContains(t, built,
		"## This Run continues",
		"Your work so far is in this Worktree, committed and uncommitted.",
		"1. Which store?\n   Options: file, table\n   Answer: table\n",
		"2. Which name?\n   Options: a, b\n   No answer yet.\n",
		"Do not run orka question ask for it. When the person answers, run orka question answer.")
}

// TestANewRunIsNotToldThatItContinues proves that only a new session of an earlier Run gets the continued text.
func TestANewRunIsNotToldThatItContinues(t *testing.T) {
	built := build(t, t.TempDir(), prompt.Input{Kind: "build", Task: fixLogin, Person: true, Orka: "orka", Outcomes: doneOrFailed})

	if strings.Contains(built, "This Run continues") {
		t.Fatalf("a new Run got the continued text:\n%s", built)
	}
}
