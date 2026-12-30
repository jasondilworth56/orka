package worker_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jasondilworth56/orka/internal/harness"
	"github.com/jasondilworth56/orka/internal/testproject"
	"github.com/jasondilworth56/orka/internal/worker"
)

// startAgent starts a fake agent for the Run fix/build-1 and returns its tab and its exits.
func startAgent(t *testing.T, project, script string) (*worker.Tab, chan worker.Exit) {
	t.Helper()
	exits := make(chan worker.Exit, 1)
	agent := worker.Agent{ProjectFolder: project, Folder: project, Harness: harness.ClaudeCode, Program: testproject.FakeClaude(t, script), Orka: "/usr/local/bin/orka"}
	tab, err := agent.Start("fix/build-1", "Do the Task.", exits)
	if err != nil {
		t.Fatal(err)
	}
	return tab, exits
}

// TestAnAgentStartsInATabWithItsRunItsProjectAndItsPrompt proves what Claude Code gets from orka.
func TestAnAgentStartsInATabWithItsRunItsProjectAndItsPrompt(t *testing.T) {
	testproject.FakeRex(t)
	project := t.TempDir()

	_, exits := startAgent(t, project, `printf '%s\n' "$ORKA_RUN" "$ORKA_PROJECT" "$(pwd -P)" "$@" > "$ORKA_PROJECT/seen"`)
	exit := waitForExit(t, exits)

	seen, err := os.ReadFile(filepath.Join(project, "seen"))
	realProject, _ := filepath.EvalSymlinks(project)
	promptPath := filepath.Join(project, ".orka", "run-prompts", "fix", "build-1.md")
	want := strings.Join([]string{"fix/build-1", project, realProject, "--allowedTools",
		"Bash(/usr/local/bin/orka report *)", "Bash(/usr/local/bin/orka question *)",
		"Bash(/usr/local/bin/orka runs)", "Bash(/usr/local/bin/orka runs *)", "--",
		"Read the file " + promptPath + " and do what it says. It is your whole task in this session.", ""}, "\n")
	if err != nil || string(seen) != want {
		t.Fatalf("seen = %q, %v\nwant %q", seen, err, want)
	}
	if exit.Describe() != "the agent exited with code 0 and gave no report" {
		t.Fatalf("Describe = %q", exit.Describe())
	}
}

// TestAnOpenCodeAgentStartsWithItsPromptAndItsPermissionRules proves what OpenCode gets from orka.
func TestAnOpenCodeAgentStartsWithItsPromptAndItsPermissionRules(t *testing.T) {
	testproject.FakeRex(t)
	project := t.TempDir()
	exits := make(chan worker.Exit, 1)
	opencode := testproject.FakeHarness(t, "opencode", `printf '%s\n' "$OPENCODE_CONFIG_CONTENT" "$@" > "$ORKA_PROJECT/seen"`)
	agent := worker.Agent{ProjectFolder: project, Folder: project, Harness: harness.OpenCode, Program: opencode, Orka: "/usr/local/bin/orka"}
	if _, err := agent.Start("fix/build-1", "Do the Task.", exits); err != nil {
		t.Fatal(err)
	}
	waitForExit(t, exits)

	seen, err := os.ReadFile(filepath.Join(project, "seen"))
	promptPath := filepath.Join(project, ".orka", "run-prompts", "fix", "build-1.md")
	rules := `{"permission":{"bash":{"/usr/local/bin/orka question *":"allow","/usr/local/bin/orka report *":"allow",` +
		`"/usr/local/bin/orka runs":"allow","/usr/local/bin/orka runs *":"allow"},"external_directory":{"` + project + `/.orka/run-prompts/**":"allow"}}}`
	want := strings.Join([]string{rules, "--prompt", "Read the file " + promptPath + " and do what it says. It is your whole task in this session.", ""}, "\n")
	if err != nil || string(seen) != want {
		t.Fatalf("seen = %q, %v\nwant %q", seen, err, want)
	}
}

// TestAPiAgentStartsWithItsModelAndItsPromptAndWithNoAllowedTools proves what Pi gets from orka.
func TestAPiAgentStartsWithItsModelAndItsPromptAndWithNoAllowedTools(t *testing.T) {
	testproject.FakeRex(t)
	project := t.TempDir()
	exits := make(chan worker.Exit, 1)
	fakePi := testproject.FakeHarness(t, "pi", `printf '%s\n' "$@" > "$ORKA_PROJECT/seen"`)
	agent := worker.Agent{ProjectFolder: project, Folder: project, Harness: harness.Pi, Program: fakePi, Orka: "/usr/local/bin/orka", Model: "openrouter/some-model"}
	if _, err := agent.Start("fix/build-1", "Do the Task.", exits); err != nil {
		t.Fatal(err)
	}
	waitForExit(t, exits)

	seen, err := os.ReadFile(filepath.Join(project, "seen"))
	promptPath := filepath.Join(project, ".orka", "run-prompts", "fix", "build-1.md")
	want := strings.Join([]string{"--model", "openrouter/some-model", "--",
		"Read the file " + promptPath + " and do what it says. It is your whole task in this session.", ""}, "\n")
	if err != nil || string(seen) != want {
		t.Fatalf("seen = %q, %v\nwant %q", seen, err, want)
	}
}

// TestThePromptFileIsPrivateAndHoldsThePrompt proves that the prompt does not go in the argv and other users cannot read it.
func TestThePromptFileIsPrivateAndHoldsThePrompt(t *testing.T) {
	testproject.FakeRex(t)
	project := t.TempDir()

	startAgent(t, project, "sleep 30")

	promptPath := filepath.Join(project, ".orka", "run-prompts", "fix", "build-1.md")
	content, err := os.ReadFile(promptPath)
	info, statErr := os.Stat(promptPath)
	if err != nil || string(content) != "Do the Task." || statErr != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("prompt file = %q, %v, %v", content, err, info)
	}
	worker.RemovePrompt(project, "fix/build-1")
	if _, err := os.Stat(promptPath); !os.IsNotExist(err) {
		t.Fatalf("the prompt file is still there: %v", err)
	}
}

// TestATabThatAPersonClosesSendsAnExit proves that orka sees a tab that ends with no report.
func TestATabThatAPersonClosesSendsAnExit(t *testing.T) {
	testproject.FakeRex(t)
	tab, exits := startAgent(t, t.TempDir(), "sleep 30")

	if err := worker.CloseBlock(tab.Block()); err != nil {
		t.Fatal(err)
	}

	if exit := waitForExit(t, exits); exit.Describe() != "the tab of the agent closed, and the agent gave no report" {
		t.Fatalf("Describe = %q", exit.Describe())
	}
}

// TestStopClosesTheTabAndSendsNoExit proves that orka's own stop is not reported as an end with no report.
func TestStopClosesTheTabAndSendsNoExit(t *testing.T) {
	testproject.FakeRex(t)
	project := t.TempDir()
	tab, exits := startAgent(t, project, "sleep 30")

	tab.Stop()

	select {
	case exit := <-exits:
		t.Fatalf("an Exit came after Stop: %+v", exit)
	case <-time.After(200 * time.Millisecond):
	}
	if tabs, err := worker.FindTabs(project); err != nil || len(tabs) != 0 {
		t.Fatalf("tabs = %v, %v", tabs, err)
	}
}

// TestFindTabsFindsOnlyTheTabsOfThisProject proves that orka cannot close a tab of another project or a person.
func TestFindTabsFindsOnlyTheTabsOfThisProject(t *testing.T) {
	testproject.FakeRex(t)
	project, other := t.TempDir(), t.TempDir()
	tab, _ := startAgent(t, project, "sleep 30")
	startAgent(t, other, "sleep 30")

	tabs, err := worker.FindTabs(project)

	if err != nil || len(tabs) != 1 || tabs["fix/build-1"] != tab.Block() {
		t.Fatalf("tabs = %v, %v", tabs, err)
	}
}

// TestCaptureGivesWhatTheAgentPrinted proves that a failure can keep the last lines of the tab.
func TestCaptureGivesWhatTheAgentPrinted(t *testing.T) {
	testproject.FakeRex(t)
	tab, exits := startAgent(t, t.TempDir(), "echo trust this folder?; exit 1")
	waitForExit(t, exits)

	if captured := worker.Capture(tab.Block()); captured != "trust this folder?" {
		t.Fatalf("Capture = %q", captured)
	}
}

// TestCheckRexFailsWhenRexHasNoServer proves the start-up check of an agent Step.
func TestCheckRexFailsWhenRexHasNoServer(t *testing.T) {
	state := testproject.FakeRex(t)
	if err := worker.CheckRex(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(state, "down"), nil, 0o600); err != nil {
		t.Fatal(err)
	}

	if err := worker.CheckRex(); err == nil || !strings.Contains(err.Error(), "rex cannot reach its server") {
		t.Fatalf("CheckRex = %v", err)
	}
}

// TestCaptureCutsLongLines proves that an agent cannot fill a failure with one huge line.
func TestCaptureCutsLongLines(t *testing.T) {
	testproject.FakeRex(t)
	tab, exits := startAgent(t, t.TempDir(), `printf '%5000s\n' x; exit 1`)
	waitForExit(t, exits)

	if captured := worker.Capture(tab.Block()); len(captured) > 210 {
		t.Fatalf("Capture gave %d bytes", len(captured))
	}
}

// TestATabIsNamedAfterItsStepTaskAndRun proves the name that a person sees on the tab of the Run 26/build-1.
func TestATabIsNamedAfterItsStepTaskAndRun(t *testing.T) {
	state := testproject.FakeRex(t)
	project := t.TempDir()
	exits := make(chan worker.Exit, 1)
	agent := worker.Agent{ProjectFolder: project, Folder: project, Harness: harness.ClaudeCode, Program: testproject.FakeClaude(t, "sleep 30"), Orka: "/usr/local/bin/orka"}
	tab, err := agent.Start("26/build-1", "Do the Task.", exits)
	if err != nil {
		t.Fatal(err)
	}

	if err := tab.NameAfterRun("26/build-1"); err != nil {
		t.Fatal(err)
	}

	name, err := os.ReadFile(filepath.Join(state, strings.TrimPrefix(tab.Block(), "block:")+".window"))
	if err != nil || string(name) != "build for Task 26 (Run 1)" {
		t.Fatalf("name = %q, %v", name, err)
	}
	if tabs, err := worker.FindTabs(project); err != nil || tabs["26/build-1"] != tab.Block() {
		t.Fatalf("tabs = %v, %v", tabs, err)
	}
}
