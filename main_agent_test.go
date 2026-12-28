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
	return "version: 1\ninterval: 5s\nsource:\n  kind: markdown\nworkers:\n  claude:\n    kind: agent\n    harness: claude-code\n    person: " + person +
		"\nsteps:\n  - name: build\n    kind: build\n    worker: claude\n"
}

// withFakeAgent puts a fake rex, a fake claude that runs script, and this orka first on PATH for the test.
func withFakeAgent(t *testing.T, script string) string {
	t.Helper()
	state := testproject.FakeRex(t)
	claude := testproject.FakeClaude(t, script)
	t.Setenv("PATH", filepath.Dir(claude)+string(os.PathListSeparator)+filepath.Dir(orkaBinary)+string(os.PathListSeparator)+os.Getenv("PATH"))
	return state
}

// TestARealAgentStepTakesATaskToDoneWithAQuestionOnTheWay proves the goal of slice 3, with fakes for Rex and Claude Code.
func TestARealAgentStepTakesATaskToDoneWithAQuestionOnTheWay(t *testing.T) {
	withFakeAgent(t, `orka question ask --text "Which database?" --option postgres --option sqlite &&
orka question answer --text sqlite &&
orka report --outcome done --summary "Agent done."
sleep 30`)
	folder := project(t, agentSettings("true"), map[string]string{"fix.md": "---\ntitle: Fix it\n---\nUse a cache.\n"})
	orka := start(t, folder)

	orka.waitForLine(t, "Run started: fix/build-1 (build by claude)")
	orka.waitForLine(t, "Question asked: fix/build-1: Which database? (postgres | sqlite)")
	orka.waitForLine(t, "Question answered: fix/build-1: sqlite")
	orka.waitForLine(t, "Run ended: fix/build-1 (Done: done) Agent done.")
	orka.waitForLine(t, "Task changed: fix (Done) Fix it")

	record := readFile(t, folder, ".tasks/.runs/fix/build-1.md")
	testproject.AssertContains(t, record, "text: Which database?", "answer: sqlite", "state: done")
}

// TestAnAgentWithNoPersonCannotAskAQuestion proves decision 6a in orka question.
func TestAnAgentWithNoPersonCannotAskAQuestion(t *testing.T) {
	withFakeAgent(t, `orka question ask --text "Which?" > "$ORKA_PROJECT/ask.out" 2>&1; sleep 30`)
	folder := project(t, agentSettings("false"), map[string]string{"fix.md": "---\n---\n"})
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
	settingsText := strings.Replace(agentSettings("true"), "harness: claude-code", "harness: pi", 1)

	if message := refusal(t, project(t, settingsText, nil)); !strings.Contains(message, `unknown workers.claude.harness "pi": use claude-code`) {
		t.Fatalf("stderr = %q", message)
	}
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

// TestAnEmptyOrkaRunDoesNotTurnTheCheckOff proves that ORKA_RUN= cannot let an agent change another Run.
func TestAnEmptyOrkaRunDoesNotTurnTheCheckOff(t *testing.T) {
	folder := project(t, validSettings, map[string]string{"fix.md": "---\n---\n"})
	testproject.WriteRunRecord(t, folder, "fix", "build-1.md", runningRecord)

	_, stderr, code := runReport(t, folder, []string{"ORKA_RUN="}, "--run", "fix/build-1", "--outcome", "done")

	if code != 1 || !strings.Contains(stderr, `this command runs in the Run "", so it cannot change the Run fix/build-1`) {
		t.Fatalf("report = %q, %d", stderr, code)
	}
}

// TestAskReadsWhetherAPersonJoinsFromTheSettingsNotTheRunRecord proves that an agent cannot edit its Run Record to ask a Question.
func TestAskReadsWhetherAPersonJoinsFromTheSettingsNotTheRunRecord(t *testing.T) {
	settingsText := strings.Replace(agentSettings("false"), "steps:", "  pair:\n    kind: agent\n    harness: claude-code\n    person: true\nsteps:", 1)
	folder := project(t, settingsText, map[string]string{"fix.md": "---\n---\n"})
	testproject.WriteRunRecord(t, folder, "fix", "build-1.md", strings.Replace(runningRecord, "worker: script", "worker: pair", 1))

	_, stderr, code := runOrka(t, folder, []string{"ORKA_RUN=fix/build-1"}, "question", "ask", "--text", "Which?")

	if code != 1 || !strings.Contains(stderr, "works alone, so nobody can answer a Question") {
		t.Fatalf("question = %q, %d", stderr, code)
	}
}
