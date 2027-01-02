package main_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jasondilworth56/orka/internal/testproject"
)

// agentSettings gives valid settings with one build Step that a Claude Code agent does, with or without a person.
func agentSettings(person string) string {
	// The shortest interval, because an agent's report shows only at the next pass while its tab stays open.
	return "version: 1\ninterval: 5s\nbase_branch: main\nsource:\n  kind: markdown\nworkers:\n  claude:\n    kind: agent\n    harness: claude-code\n    person: " + person +
		"\nsteps:\n  - name: build\n    kind: build\n    worker: claude\n"
}

// withFakeAgent puts a fake rex, a fake claude that runs script, and this orka first on PATH for the test.
func withFakeAgent(t *testing.T, script string) string {
	t.Helper()
	return withFakeHarness(t, "claude", script)
}

// withFakeHarness puts a fake rex, a fake program of a Harness that runs script, and this orka first on PATH for the test.
func withFakeHarness(t *testing.T, program, script string) string {
	t.Helper()
	state := testproject.FakeRex(t)
	fake := testproject.FakeHarness(t, program, script)
	t.Setenv("PATH", filepath.Dir(fake)+string(os.PathListSeparator)+filepath.Dir(orkaBinary)+string(os.PathListSeparator)+os.Getenv("PATH"))
	return state
}

// piSettings gives agentSettings with a Pi agent in place of Claude Code.
func piSettings(person string) string {
	return strings.Replace(agentSettings(person), "harness: claude-code", "harness: pi", 1)
}

// TestARealAgentStepTakesATaskToDoneWithAQuestionOnTheWay proves the goal of slice 3, with fakes for Rex and Claude Code.
func TestARealAgentStepTakesATaskToDoneWithAQuestionOnTheWay(t *testing.T) {
	withFakeAgent(t, `orka question ask --text "Which database?" --option postgres --option sqlite &&
orka question answer --text sqlite &&
orka report --outcome done --summary "Agent done."
sleep 30`)
	folder := project(t, agentSettings("true"), map[string]string{"fix.md": "---\ntitle: Fix it\n---\nUse a cache.\n"})
	testproject.GitRepo(t, folder)
	orka := start(t, folder)

	orka.waitForLine(t, "Run started: fix/build-1 (build by claude)")
	orka.waitForLine(t, "Question asked: fix/build-1: Which database? (postgres | sqlite)")
	orka.waitForLine(t, "Question answered: fix/build-1: sqlite")
	orka.waitForLine(t, "Run ended: fix/build-1 (Done: done) Agent done.")
	orka.waitForLine(t, "Task changed: fix (Done) Fix it")

	record := readFile(t, folder, ".tasks/.runs/fix/build-1.md")
	testproject.AssertContains(t, record, "text: Which database?", "answer: sqlite", "state: done")
}

// TestAPiAgentStepTakesATaskToDoneWithAQuestionOnTheWay proves that a Pi agent can run orka question and orka report.
func TestAPiAgentStepTakesATaskToDoneWithAQuestionOnTheWay(t *testing.T) {
	withFakeHarness(t, "pi", `orka question ask --text "Which database?" --option postgres --option sqlite &&
orka question answer --text sqlite &&
orka report --outcome done --summary "Pi done."
sleep 30`)
	folder := project(t, piSettings("true"), map[string]string{"fix.md": "---\ntitle: Fix it\n---\nUse a cache.\n"})
	testproject.GitRepo(t, folder)
	orka := start(t, folder)

	orka.waitForLine(t, "Run started: fix/build-1 (build by claude)")
	orka.waitForLine(t, "Question answered: fix/build-1: sqlite")
	orka.waitForLine(t, "Run ended: fix/build-1 (Done: done) Pi done.")
	orka.waitForLine(t, "Task changed: fix (Done) Fix it")
}

// TestAnAgentWithNoPersonCannotAskAQuestion proves decision 6a in orka question.
func TestAnAgentWithNoPersonCannotAskAQuestion(t *testing.T) {
	withFakeAgent(t, `orka question ask --text "Which?" > "$ORKA_PROJECT/ask.out" 2>&1; sleep 30`)
	folder := project(t, agentSettings("false"), map[string]string{"fix.md": "---\n---\n"})
	testproject.GitRepo(t, folder)
	orka := start(t, folder)
	orka.waitForLine(t, "Run started: fix/build-1")

	output := waitForFile(t, filepath.Join(folder, "ask.out"))

	if !strings.Contains(output, "works alone, so nobody can answer a Question") {
		t.Fatalf("ask output = %q", output)
	}
}

// waitForFile waits up to fifteen seconds until a file has content, and returns it.
func waitForFile(t *testing.T, path string) string {
	t.Helper()
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if content, err := os.ReadFile(path); err == nil && len(content) > 0 {
			return string(content)
		}
	}
	t.Fatalf("%s has no content after fifteen seconds", path)
	return ""
}

// TestAReportFromAnotherRunIsRefusedInsideAWorker proves that an agent cannot end another Task's Run.
func TestAReportFromAnotherRunIsRefusedInsideAWorker(t *testing.T) {
	folder := project(t, validSettings, map[string]string{"fix.md": "---\n---\n"})
	testproject.WriteRunRecord(t, folder, "fix", "build-1.md", runningRecord)

	_, stderr, code := runReport(t, folder, []string{"ORKA_RUN=other/build-1"}, "--run", "fix/build-1", "--outcome", "done")

	if code != 1 || !strings.Contains(stderr, `this command runs in the Run "other/build-1", so it cannot change the Run fix/build-1`) {
		t.Fatalf("report = %q, %d", stderr, code)
	}
}

// TestAReportOnAWaitingRunIsRefused proves decision Bb.
func TestAReportOnAWaitingRunIsRefused(t *testing.T) {
	folder := project(t, validSettings, map[string]string{"fix.md": "---\n---\n"})
	testproject.WriteRunRecord(t, folder, "fix", "build-1.md", strings.Replace(runningRecord, "state: running\n",
		"state: waiting\nquestions:\n  - text: Which?\n    asked: 2026-12-28T10:01:00Z\n", 1))

	_, stderr, code := runReport(t, folder, []string{"ORKA_RUN=fix/build-1"}, "--outcome", "done")

	if code != 1 || !strings.Contains(stderr, "record the answer first with orka question answer") {
		t.Fatalf("report = %q, %d", stderr, code)
	}
}

// TestAQuestionOverTheLimitsIsRefused proves that a Question cannot make a Run Record that orka can no longer read.
func TestAQuestionOverTheLimitsIsRefused(t *testing.T) {
	folder := project(t, agentSettings("true"), map[string]string{"fix.md": "---\n---\n"})
	testproject.WriteRunRecord(t, folder, "fix", "build-1.md", strings.Replace(runningRecord, "worker: script", "worker: claude", 1))
	args := []string{"question", "ask", "--text", strings.Repeat("x", 3<<10)}
	for range 11 {
		args = append(args, "--option", "o")
	}

	_, stderr, code := runOrka(t, folder, []string{"ORKA_RUN=fix/build-1"}, args...)

	if code != 1 || !strings.Contains(stderr, "the maximum is 2048") || !strings.Contains(stderr, "the Question has 11 options: the maximum is 10") {
		t.Fatalf("question = %q, %d", stderr, code)
	}
}

// TestAnAgentStepIsRefusedWhenRexHasNoServer proves the start-up check of an agent Step.
func TestAnAgentStepIsRefusedWhenRexHasNoServer(t *testing.T) {
	state := withFakeAgent(t, "true")
	if err := os.WriteFile(filepath.Join(state, "down"), nil, 0o600); err != nil {
		t.Fatal(err)
	}

	if message := refusal(t, project(t, agentSettings("true"), nil)); !strings.Contains(message, "rex cannot reach its server") {
		t.Fatalf("stderr = %q", message)
	}
}

// TestAPromptOverrideThatCannotBeUsedIsRefusedAtStart proves the start-up check of ADR 0018.
func TestAPromptOverrideThatCannotBeUsedIsRefusedAtStart(t *testing.T) {
	withFakeAgent(t, "true")
	folder := project(t, agentSettings("true"), nil)
	if err := os.MkdirAll(filepath.Join(folder, ".orka", "prompts"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, ".orka", "prompts", "build.md"), []byte(" \n"), 0o600); err != nil {
		t.Fatal(err)
	}

	if message := refusal(t, folder); !strings.Contains(message, ".orka/prompts/build.md: is empty") {
		t.Fatalf("stderr = %q", message)
	}
}

// TestAnUnknownHarnessIsRefusedAtStart proves acceptance criterion 1.
func TestAnUnknownHarnessIsRefusedAtStart(t *testing.T) {
	settingsText := strings.Replace(agentSettings("true"), "harness: claude-code", "harness: codex", 1)

	if message := refusal(t, project(t, settingsText, nil)); !strings.Contains(message, `unknown workers.claude.harness "codex": use claude-code or pi or opencode`) {
		t.Fatalf("stderr = %q", message)
	}
}

// TestAnOpenCodeAgentStepIsRefusedWhenOpenCodeIsNotInstalled proves the start-up check finds the program of the Harness.
func TestAnOpenCodeAgentStepIsRefusedWhenOpenCodeIsNotInstalled(t *testing.T) {
	testproject.FakeRex(t)
	fakeRex, err := exec.LookPath("rex")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", filepath.Dir(fakeRex)+string(os.PathListSeparator)+"/usr/bin:/bin")
	settingsText := strings.Replace(agentSettings("true"), "harness: claude-code", "harness: opencode", 1)

	if message := refusal(t, project(t, settingsText, nil)); !strings.Contains(message, "cannot find opencode, which an agent Step needs") {
		t.Fatalf("stderr = %q", message)
	}
}

// withFakeOpenCode puts a fake rex, a fake opencode that runs script, and this orka on PATH, and nothing else that an agent needs.
func withFakeOpenCode(t *testing.T, script string) {
	t.Helper()
	testproject.FakeRex(t)
	fakeRex, err := exec.LookPath("rex")
	if err != nil {
		t.Fatal(err)
	}
	opencode := testproject.FakeHarness(t, "opencode", script)
	t.Setenv("PATH", filepath.Dir(fakeRex)+string(os.PathListSeparator)+filepath.Dir(opencode)+string(os.PathListSeparator)+filepath.Dir(orkaBinary)+string(os.PathListSeparator)+"/usr/bin:/bin")
}

// TestAProjectWithOnlyOpenCodeAgentsStartsWithoutClaude proves that an OpenCode agent Step needs no claude program.
func TestAProjectWithOnlyOpenCodeAgentsStartsWithoutClaude(t *testing.T) {
	withFakeOpenCode(t, "sleep 30")
	settingsText := strings.Replace(agentSettings("false"), "harness: claude-code", "harness: opencode", 1)
	folder := project(t, settingsText, map[string]string{"fix.md": "---\n---\n"})
	testproject.GitRepo(t, folder)
	orka := start(t, folder)

	orka.waitForLine(t, "Run started: fix/build-1")
}

// TestAnOpenCodeAgentStepTakesATaskToDone proves that the Harness OpenCode takes a Task from Ready to Done.
func TestAnOpenCodeAgentStepTakesATaskToDone(t *testing.T) {
	withFakeOpenCode(t, `orka report --outcome done --summary "OpenCode done." && sleep 30`)
	settingsText := strings.Replace(agentSettings("false"), "harness: claude-code", "harness: opencode", 1)
	folder := project(t, settingsText, map[string]string{"fix.md": "---\ntitle: Fix it\n---\nUse a cache.\n"})
	testproject.GitRepo(t, folder)
	orka := start(t, folder)

	orka.waitForLine(t, "Run ended: fix/build-1 (Done: done) OpenCode done.")
	orka.waitForLine(t, "Task changed: fix (Done) Fix it")
}

// TestAnAgentStepIsRefusedWhenClaudeIsNotInstalled proves the start-up check for the Harness program.
func TestAnAgentStepIsRefusedWhenClaudeIsNotInstalled(t *testing.T) {
	testproject.FakeRex(t)
	fakeRex, err := exec.LookPath("rex")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", filepath.Dir(fakeRex)+string(os.PathListSeparator)+"/usr/bin:/bin")

	if message := refusal(t, project(t, agentSettings("true"), nil)); !strings.Contains(message, "cannot find claude, which an agent Step needs") {
		t.Fatalf("stderr = %q", message)
	}
}

// TestAPiAgentStepIsRefusedWhenPiIsNotInstalled proves that the start-up check looks for the program of the Pi Harness.
func TestAPiAgentStepIsRefusedWhenPiIsNotInstalled(t *testing.T) {
	fakeClaude := testproject.FakeClaude(t, "true")
	withOnlyFakeRexAndDir(t, filepath.Dir(fakeClaude))

	if message := refusal(t, project(t, piSettings("true"), nil)); !strings.Contains(message, "cannot find pi, which an agent Step needs") {
		t.Fatalf("stderr = %q", message)
	}
}

// TestAProjectWithOnlyPiAgentsDoesNotNeedClaude proves that the start-up check looks only for the Harness programs that Steps use.
func TestAProjectWithOnlyPiAgentsDoesNotNeedClaude(t *testing.T) {
	fakePi := testproject.FakeHarness(t, "pi", "sleep 30")
	withOnlyFakeRexAndDir(t, filepath.Dir(fakePi))
	folder := project(t, piSettings("true"), map[string]string{"fix.md": "---\n---\n"})
	testproject.GitRepo(t, folder)

	orka := start(t, folder)

	orka.waitForLine(t, "Run started: fix/build-1 (build by claude)")
}

// withOnlyFakeRexAndDir sets PATH to a fake rex, the folder extra and the system folders, so no real Harness is on it.
func withOnlyFakeRexAndDir(t *testing.T, extra string) {
	t.Helper()
	testproject.FakeRex(t)
	fakeRex, err := exec.LookPath("rex")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", filepath.Dir(fakeRex)+string(os.PathListSeparator)+extra+string(os.PathListSeparator)+"/usr/bin:/bin")
}

// TestAnEmptyOrkaRunDoesNotTurnTheCheckOff proves that ORKA_RUN= cannot let an agent change another Run.
func TestAnEmptyOrkaRunDoesNotTurnTheCheckOff(t *testing.T) {
	folder := project(t, validSettings, map[string]string{"fix.md": "---\n---\n"})
	testproject.WriteRunRecord(t, folder, "fix", "build-1.md", runningRecord)

	_, stderr, code := runReport(t, folder, []string{"ORKA_RUN="}, "--run", "fix/build-1", "--outcome", "done")

	if code != 1 || !strings.Contains(stderr, `this command runs in the Run "", so it cannot change the Run fix/build-1`) {
		t.Fatalf("report = %q, %d", stderr, code)
	}
}

// TestAskReadsWhetherAPersonJoinsFromTheRunRecord pins the risk that ADR 0047 accepts: an agent that edits its Run Record can ask.
func TestAskReadsWhetherAPersonJoinsFromTheRunRecord(t *testing.T) {
	folder := project(t, agentSettings("false"), map[string]string{"fix.md": "---\n---\n"})
	record := strings.NewReplacer("version: 1", "version: 2", "worker: script", "worker: claude\nperson: true").Replace(runningRecord)
	testproject.WriteRunRecord(t, folder, "fix", "build-1.md", record)

	_, stderr, code := runOrka(t, folder, []string{"ORKA_RUN=fix/build-1"}, "question", "ask", "--text", "Which?")

	if code != 0 {
		t.Fatalf("question = %q, %d", stderr, code)
	}
}

// TestAnAFKTaskRunsAloneOnAWorkerWithAPerson proves that the Task Mode AFK wins over person: true, and that the refusal names the Run.
func TestAnAFKTaskRunsAloneOnAWorkerWithAPerson(t *testing.T) {
	withFakeAgent(t, `orka question ask --text "Which?" > "$ORKA_PROJECT/ask.out" 2>&1; sleep 30`)
	folder := project(t, agentSettings("true"), map[string]string{"fix.md": "---\nmode: afk\n---\n"})
	testproject.GitRepo(t, folder)
	orka := start(t, folder)
	orka.waitForLine(t, "Run started: fix/build-1")

	output := waitForFile(t, filepath.Join(folder, "ask.out"))

	if !strings.Contains(output, "the Run fix/build-1 works alone, so nobody can answer a Question") {
		t.Fatalf("ask output = %q", output)
	}
}

// TestAHITLTaskRunsWithAPersonAndTheRunRecordSaysSo proves that the Task Mode HITL wins over person: false, and that
// the Run Record names the Worker and records the person.
func TestAHITLTaskRunsWithAPersonAndTheRunRecordSaysSo(t *testing.T) {
	withFakeAgent(t, `orka question ask --text "Which?" &&
orka question answer --text this &&
orka report --outcome done --summary "Agent done."
sleep 30`)
	folder := project(t, agentSettings("false"), map[string]string{"fix.md": "---\nmode: hitl\n---\n"})
	testproject.GitRepo(t, folder)
	orka := start(t, folder)

	orka.waitForLine(t, "Question asked: fix/build-1: Which?")
	orka.waitForLine(t, "Run ended: fix/build-1 (Done: done) Agent done.")

	testproject.AssertContains(t, readFile(t, folder, ".tasks/.runs/fix/build-1.md"), "worker: claude\n", "person: true\n")
}

// TestTheAgentsPromptNamesItsRunBranchTheTaskBranchAndTheBaseBranch proves that every agent Run is told where its work goes.
func TestTheAgentsPromptNamesItsRunBranchTheTaskBranchAndTheBaseBranch(t *testing.T) {
	withFakeAgent(t, `prompt=$(printf '%s' "$*" | sed 's/.*Read the file \([^ ]*\) and.*/\1/'); cp "$prompt" "$ORKA_PROJECT/prompt.seen"; sleep 30`)
	folder := project(t, strings.Replace(agentSettings("true"), "base_branch: main", "base_branch: staging", 1), map[string]string{"fix.md": "---\n---\n"})
	testproject.GitRepo(t, folder)
	testproject.Git(t, folder, "branch", "staging")
	orka := start(t, folder)
	orka.waitForLine(t, "Run started: fix/build-1")

	seen := waitForFile(t, filepath.Join(folder, "prompt.seen"))

	testproject.AssertContains(t, seen,
		"You work in a Worktree of the Run Branch orka-runs/fix/build-1. It starts from the Task Branch orka/fix, which starts from the Base Branch, staging.",
		"Follow your own rules and the repository's rules for commits and pull requests.")
}

// TestTheAgentsPromptNamesTheOutcomesOfTheStepFromTheSettings proves that the agent learns the Step's own list.
func TestTheAgentsPromptNamesTheOutcomesOfTheStepFromTheSettings(t *testing.T) {
	withFakeAgent(t, `prompt=$(printf '%s' "$*" | sed 's/.*Read the file \([^ ]*\) and.*/\1/'); cp "$prompt" "$ORKA_PROJECT/prompt.seen"; sleep 30`)
	folder := project(t, agentSettings("true")+"    outcomes:\n      - approved: next\n      - blocked\n", map[string]string{"fix.md": "---\n---\n"})
	testproject.GitRepo(t, folder)
	orka := start(t, folder)
	orka.waitForLine(t, "Run started: fix/build-1")

	testproject.AssertContains(t, waitForFile(t, filepath.Join(folder, "prompt.seen")), "End the Run with one of these Outcomes: approved, blocked or failed.")
}

// TestTheBaseBranchComesFromOriginWhenTheSettingsGiveNone proves the default for a Markdown Source.
func TestTheBaseBranchComesFromOriginWhenTheSettingsGiveNone(t *testing.T) {
	withFakeAgent(t, `prompt=$(printf '%s' "$*" | sed 's/.*Read the file \([^ ]*\) and.*/\1/'); cp "$prompt" "$ORKA_PROJECT/prompt.seen"; sleep 30`)
	folder := project(t, strings.Replace(agentSettings("true"), "base_branch: main\n", "", 1), map[string]string{"fix.md": "---\n---\n"})
	testproject.GitRepo(t, folder)
	testproject.Git(t, folder, "update-ref", "refs/remotes/origin/trunk", "HEAD")
	testproject.Git(t, folder, "remote", "add", "origin", "https://github.com/owner/project.git")
	testproject.Git(t, folder, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/trunk")
	orka := start(t, folder)
	orka.waitForLine(t, "Run started: fix/build-1")

	testproject.AssertContains(t, waitForFile(t, filepath.Join(folder, "prompt.seen")), "which starts from the Base Branch, trunk.")
}

// TestABaseBranchFromGitThatIsNotASafeNameIsRefused proves that a remote cannot put a command into the agent's prompt.
func TestABaseBranchFromGitThatIsNotASafeNameIsRefused(t *testing.T) {
	withFakeAgent(t, "true")
	folder := project(t, strings.Replace(agentSettings("true"), "base_branch: main\n", "", 1), nil)
	testproject.Git(t, folder, "init", "-q")
	testproject.Git(t, folder, "remote", "add", "origin", "https://github.com/owner/project.git")
	testproject.Git(t, folder, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/$(id)")

	if message := refusal(t, folder); !strings.Contains(message, "the Base Branch: \"$(id)\" is not a branch name that orka can use") {
		t.Fatalf("stderr = %q", message)
	}
}

// TestALocalBranchWithTheSameShortNameDoesNotChangeTheBaseBranch proves that orka reads origin's full ref.
func TestALocalBranchWithTheSameShortNameDoesNotChangeTheBaseBranch(t *testing.T) {
	withFakeAgent(t, `prompt=$(printf '%s' "$*" | sed 's/.*Read the file \([^ ]*\) and.*/\1/'); cp "$prompt" "$ORKA_PROJECT/prompt.seen"; sleep 30`)
	folder := project(t, strings.Replace(agentSettings("true"), "base_branch: main\n", "", 1), map[string]string{"fix.md": "---\n---\n"})
	testproject.Git(t, folder, "init", "-q")
	// CI has no git identity, so the test commit gives its own.
	testproject.Git(t, folder, "-c", "user.name=orka test", "-c", "user.email=test@example.com", "commit", "-q", "--allow-empty", "-m", "x")
	testproject.Git(t, folder, "update-ref", "refs/remotes/origin/trunk", "HEAD")
	testproject.Git(t, folder, "branch", "origin/trunk")
	testproject.Git(t, folder, "remote", "add", "origin", "https://github.com/owner/project.git")
	testproject.Git(t, folder, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/trunk")
	orka := start(t, folder)
	orka.waitForLine(t, "Run started: fix/build-1")

	testproject.AssertContains(t, waitForFile(t, filepath.Join(folder, "prompt.seen")), "which starts from the Base Branch, trunk.")
}

// TestAnAgentStepWithNoBaseBranchIsRefused proves that orka never lets an agent guess where to start.
func TestAnAgentStepWithNoBaseBranchIsRefused(t *testing.T) {
	withFakeAgent(t, "true")
	settingsText := strings.Replace(agentSettings("true"), "base_branch: main\n", "", 1)

	if message := refusal(t, project(t, settingsText, nil)); !strings.Contains(message, "cannot find the Base Branch: set base_branch") {
		t.Fatalf("stderr = %q", message)
	}
}

// taskWithRewritingRun makes a git project whose Task fix has a commit on its Task Branch, and a Running build Run whose
// Run Branch replaced that commit with a new one on main, as an agent does when it splits a commit.
func taskWithRewritingRun(t *testing.T) string {
	t.Helper()
	folder := project(t, agentSettings("false"), map[string]string{"fix.md": "---\nstate: in progress\n---\n"})
	testproject.WriteRunRecord(t, folder, "fix", "build-2.md", strings.Replace(runningRecord, "worker: script", "worker: claude", 1))
	testproject.GitRepo(t, folder)
	testproject.Git(t, folder, "checkout", "--quiet", "-b", "orka/fix")
	commitWork(t, folder, "work.txt", "first")
	testproject.Git(t, folder, "branch", "orka-runs/fix/build-2", "orka/fix")
	testproject.Git(t, folder, "checkout", "--quiet", "orka-runs/fix/build-2")
	testproject.Git(t, folder, "reset", "--quiet", "--hard", "main")
	commitWork(t, folder, "work.txt", "split")
	testproject.Git(t, folder, "checkout", "--quiet", "main")
	return folder
}

// commitWork writes a file in the folder and commits it.
func commitWork(t *testing.T, folder, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(folder, name), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	testproject.Git(t, folder, "add", name)
	testproject.Git(t, folder, "-c", "user.name=orka", "-c", "user.email=orka@example.com", "-c", "commit.gpgsign=false",
		"commit", "--quiet", "--message", "add "+name)
}

// TestAReportOfARunThatRewroteTheTaskBranchAndLostALaterJoinIsRefused proves that an agent hears of the lost work
// while it can still get it back.
func TestAReportOfARunThatRewroteTheTaskBranchAndLostALaterJoinIsRefused(t *testing.T) {
	folder := taskWithRewritingRun(t)
	testproject.Git(t, folder, "checkout", "--quiet", "orka/fix")
	commitWork(t, folder, "docs.txt", "docs")
	testproject.Git(t, folder, "checkout", "--quiet", "main")

	_, stderr, code := runReport(t, folder, []string{"ORKA_RUN=fix/build-2"}, "--outcome", "done")

	if code != 1 || !strings.Contains(stderr, "does not hold the commits that joined after it started") || !strings.Contains(stderr, "git cherry-pick") {
		t.Fatalf("report = %q, %d", stderr, code)
	}
}

// TestAReportOfARunThatRewroteTheTaskBranchIsAcceptedWhenNothingJoinedAfterItStarted proves that a Run can follow a
// review finding that asks for smaller commits.
func TestAReportOfARunThatRewroteTheTaskBranchIsAcceptedWhenNothingJoinedAfterItStarted(t *testing.T) {
	folder := taskWithRewritingRun(t)

	_, stderr, code := runReport(t, folder, []string{"ORKA_RUN=fix/build-2"}, "--outcome", "done")

	if code != 0 {
		t.Fatalf("report = %q, %d", stderr, code)
	}
}
