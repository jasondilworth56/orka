package main_test

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jasondilworth56/orka/internal/testproject"
	"github.com/jasondilworth56/orka/internal/testtools/fakegithub"
)

// withFakeGitHub starts a fake GitHub, and points orka at it with a token, for the test.
func withFakeGitHub(t *testing.T) *fakegithub.Server {
	t.Helper()
	server := fakegithub.New()
	t.Cleanup(server.Close)
	t.Setenv("GITHUB_API_URL", server.URL)
	t.Setenv("GITHUB_TOKEN", "test-token")
	t.Setenv("GH_TOKEN", "")
	t.Setenv("PATH", filepath.Dir(orkaBinary)+string(os.PathListSeparator)+os.Getenv("PATH"))
	return server
}

// githubSettings gives settings for the fake repo with one build Step that runs command.
func githubSettings(command string) string {
	return "version: 1\ninterval: 5s\nsource:\n  kind: github\n  repo: " + fakegithub.Repo +
		"\nworkers:\n  script:\n    kind: program\n    command: '" + command + "'\nsteps:\n  - name: build\n    worker: script\n"
}

// designSettings gives settings with a design Step and a build Step, for a Source of the given kind.
// The design Step has an agent Worker, because only an agent Step can have the design Step Kind.
func designSettings(sourceText string) string {
	return "version: 1\ninterval: 5s\nsource:\n" + sourceText + "workers:\n  claude:\n    kind: agent\n    harness: claude-code\n    person: false\n" +
		"  script:\n    kind: program\n    command: 'true'\nsteps:\n  - name: design\n    kind: design\n    worker: claude\n" +
		"  - name: build\n    worker: script\n    needs: [design]\n"
}

// githubSource and markdownSource give the source part of designSettings.
func githubSource() string   { return "  kind: github\n  repo: " + fakegithub.Repo + "\n" }
func markdownSource() string { return "  kind: markdown\n" }

// TestAnIssueGoesThroughOneStepToDoneOnGitHub proves the goal of slice 4 with a fake GitHub.
func TestAnIssueGoesThroughOneStepToDoneOnGitHub(t *testing.T) {
	server := withFakeGitHub(t)
	server.AddIssue(fakegithub.Issue{Number: 7, Title: "Fix it", Body: "The body."})
	folder := project(t, githubSettings(`orka report --outcome done --summary "Done on GitHub."`), nil)
	orka := start(t, folder)

	orka.waitForLine(t, "Task changed: 7 (In Progress) Fix it")
	orka.waitForLine(t, "Run started: 7/build-1 (build by script)")
	orka.waitForLine(t, "Run ended: 7/build-1 (Done: done) Done on GitHub.")
	orka.waitForLine(t, "Task changed: 7 (Done) Fix it")

	issue := server.GetIssue(7)
	comments := server.Comments(7)
	if issue.State != "closed" || issue.StateReason != "completed" || len(issue.Labels) != 0 || len(comments) != 1 {
		t.Fatalf("issue = %+v, comments = %d", issue, len(comments))
	}
	testproject.AssertContains(t, comments[0].Body, "**orka Run 7/build-1**", "Done on GitHub.", "<!-- orka-run")
}

// TestAnIssueWithBothTheHITLAndTheAFKLabelStartsNoRun proves that orka does not guess between two Task Modes, and says why.
func TestAnIssueWithBothTheHITLAndTheAFKLabelStartsNoRun(t *testing.T) {
	server := withFakeGitHub(t)
	server.AddIssue(fakegithub.Issue{Number: 7, Title: "Both", Labels: []string{"HITL", "AFK"}})
	server.AddIssue(fakegithub.Issue{Number: 8, Title: "Neither"})
	folder := project(t, githubSettings(`orka report --outcome done`), nil)
	orka := start(t, folder)

	orka.waitForLine(t, "Task not read: issue 7: the issue has both the HITL and the AFK label: remove one")
	orka.waitForLine(t, "Run ended: 8/build-1 (Done: done)")

	if comments := server.Comments(7); len(comments) != 0 {
		t.Fatalf("issue 7 has %d comments, want no Run", len(comments))
	}
}

// TestTaskCreateOpensAnIssue proves orka task create on a GitHub Source.
func TestTaskCreateOpensAnIssue(t *testing.T) {
	server := withFakeGitHub(t)
	folder := project(t, githubSettings("true"), nil)

	stdout, stderr, code := runOrka(t, folder, nil, "task", "create", "--title", "Add a cache", "--body", "Use sqlite.")

	if code != 0 || stdout != "orka: created Task 1\n" || server.GetIssue(1).Title != "Add a cache" {
		t.Fatalf("task create = %q, %q, %d", stdout, stderr, code)
	}
}

// TestTaskCreateWritesATaskFileOnAMarkdownSource proves orka task create on a Markdown Source.
func TestTaskCreateWritesATaskFileOnAMarkdownSource(t *testing.T) {
	folder := project(t, validSettings, nil)

	stdout, _, code := runOrka(t, folder, nil, "task", "create", "--title", "Add a cache!", "--body", "Use sqlite.")

	content, err := os.ReadFile(filepath.Join(folder, ".tasks", "add-a-cache.md"))
	if code != 0 || stdout != "orka: created Task add-a-cache\n" || err != nil || string(content) != "---\ntitle: Add a cache!\n---\nUse sqlite.\n" {
		t.Fatalf("task create = %q, %d, file = %q, %v", stdout, code, content, err)
	}
}

// TestTaskCreateInARunMakesASubIssueOfTheRunsTask proves that a Task that an agent makes is a child of the Task of its Run.
func TestTaskCreateInARunMakesASubIssueOfTheRunsTask(t *testing.T) {
	server := withFakeGitHub(t)
	server.AddIssue(fakegithub.Issue{Number: 7, Title: "Big", Labels: []string{"orka:in progress"}})
	folder := project(t, designSettings(githubSource()), nil)

	_, stderr, code := runOrka(t, folder, []string{"ORKA_RUN=7/design-1"}, "task", "create", "--title", "Add a cache")

	if code != 0 {
		t.Fatalf("task create = %q, %d", stderr, code)
	}
	if parent := server.GetIssue(8).Parent; parent != 7 {
		t.Fatalf("parent = %d, want 7", parent)
	}
}

// TestTaskCreateInARunWritesTheParentOnAMarkdownSource proves that a Markdown Source keeps the same link.
func TestTaskCreateInARunWritesTheParentOnAMarkdownSource(t *testing.T) {
	folder := project(t, designSettings(markdownSource()), nil)

	_, stderr, code := runOrka(t, folder, []string{"ORKA_RUN=big/design-1"}, "task", "create", "--title", "Add a cache")

	if content := readFile(t, folder, ".tasks/add-a-cache.md"); code != 0 || content != "---\ntitle: Add a cache\nparent: big\n---\n" {
		t.Fatalf("task create = %q, %d, file = %q", stderr, code, content)
	}
}

// TestTaskCreateInARunOfAnotherStepMakesATaskWithNoParent proves that a triage or build agent that files a Task does not hide its own Task.
func TestTaskCreateInARunOfAnotherStepMakesATaskWithNoParent(t *testing.T) {
	folder := project(t, designSettings(markdownSource()), nil)

	_, stderr, code := runOrka(t, folder, []string{"ORKA_RUN=big/build-1"}, "task", "create", "--title", "Add a cache")

	if content := readFile(t, folder, ".tasks/add-a-cache.md"); code != 0 || content != "---\ntitle: Add a cache\n---\n" {
		t.Fatalf("task create = %q, %d, file = %q", stderr, code, content)
	}
}

// TestTaskCreateRefusesAnOrkaRunThatIsNotARunID proves that an agent cannot name any Task as the parent.
func TestTaskCreateRefusesAnOrkaRunThatIsNotARunID(t *testing.T) {
	folder := project(t, validSettings, nil)

	_, stderr, code := runOrka(t, folder, []string{"ORKA_RUN=../big"}, "task", "create", "--title", "Add a cache")

	if _, err := os.Stat(filepath.Join(folder, ".tasks", "add-a-cache.md")); code != 1 || !strings.Contains(stderr, "is not a Run ID") || err == nil {
		t.Fatalf("task create = %q, %d, stat = %v", stderr, code, err)
	}
}

// TestAGitHubRepoThatOrkaCannotReachIsRefused proves the start-up check of a GitHub Source.
func TestAGitHubRepoThatOrkaCannotReachIsRefused(t *testing.T) {
	withFakeGitHub(t)
	settingsText := strings.Replace(githubSettings("true"), fakegithub.Repo, "owner/missing", 1)

	if message := refusal(t, project(t, settingsText, nil)); !strings.Contains(message, "cannot reach the GitHub repo owner/missing") {
		t.Fatalf("stderr = %q", message)
	}
}

// signInAsApp installs the app on the fake GitHub, and runs orka sign-in github-app with its key, in a new User Settings folder.
func signInAsApp(t *testing.T, server *fakegithub.Server) {
	t.Helper()
	t.Setenv("ORKA_HOME", filepath.Join(t.TempDir(), "orka"))
	keyPath := filepath.Join(t.TempDir(), "orka.private-key.pem")
	if err := os.WriteFile(keyPath, server.InstallApp(), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, stderr, code := runOrka(t, t.TempDir(), nil, "sign-in", "github-app", "--id", strconv.Itoa(fakegithub.AppID), "--private-key", keyPath); code != 0 {
		t.Fatalf("sign-in github-app = %q, %d", stderr, code)
	}
}

// TestWithAGitHubAppTheRunRecordComesFromTheApp proves that orka and orka report write to GitHub as the app.
func TestWithAGitHubAppTheRunRecordComesFromTheApp(t *testing.T) {
	server := withFakeGitHub(t)
	signInAsApp(t, server)
	server.AddIssue(fakegithub.Issue{Number: 7, Title: "Fix it"})
	folder := project(t, githubSettings(`orka report --outcome done --summary "Done as the app."`), nil)
	orka := start(t, folder)

	orka.waitForLine(t, "Run ended: 7/build-1 (Done: done) Done as the app.")
	orka.waitForLine(t, "Task changed: 7 (Done) Fix it")

	comments := server.Comments(7)
	if len(comments) != 1 || comments[0].Login != fakegithub.AppLogin {
		t.Fatalf("comments = %+v", comments)
	}
}

// TestTheGitHubAppSignInRefusesAFileThatIsNotAKey proves that orka keeps nothing when the key file is wrong.
func TestTheGitHubAppSignInRefusesAFileThatIsNotAKey(t *testing.T) {
	home := filepath.Join(t.TempDir(), "orka")
	t.Setenv("ORKA_HOME", home)
	keyPath := filepath.Join(t.TempDir(), "notes.txt")
	if err := os.WriteFile(keyPath, []byte("not a key"), 0o600); err != nil {
		t.Fatal(err)
	}

	_, stderr, code := runOrka(t, t.TempDir(), nil, "sign-in", "github-app", "--id", "4242", "--private-key", keyPath)

	if _, err := os.Stat(filepath.Join(home, "secrets.yaml")); code == 0 || !strings.Contains(stderr, "RSA PRIVATE KEY") || !os.IsNotExist(err) {
		t.Fatalf("sign-in github-app = %q, %d; secrets.yaml stat = %v", stderr, code, err)
	}
}

// TestAfterTheGitHubAppSignOutOrkaUsesThePersonsToken proves that orka sign-out github-app gives back the behaviour with no app.
func TestAfterTheGitHubAppSignOutOrkaUsesThePersonsToken(t *testing.T) {
	server := withFakeGitHub(t)
	signInAsApp(t, server)
	folder := project(t, githubSettings("true"), nil)
	if _, stderr, code := runOrka(t, folder, nil, "sign-out", "github-app"); code != 0 {
		t.Fatalf("sign-out github-app = %q, %d", stderr, code)
	}

	if _, stderr, code := runOrka(t, folder, nil, "task", "create", "--title", "Add a cache"); code != 0 || server.GetIssue(1).Author != server.Login {
		t.Fatalf("task create = %q, %d; author = %q", stderr, code, server.GetIssue(1).Author)
	}
}

// TestATaskThatADesignRunSplitsGetsNoBuildRunAndDoesNotBecomeNotDone proves the goal of the split:
// the Task becomes a parent, and orka gives it no more Steps.
func TestATaskThatADesignRunSplitsGetsNoBuildRunAndDoesNotBecomeNotDone(t *testing.T) {
	server := withFakeGitHub(t)
	server.AddIssue(fakegithub.Issue{Number: 7, Title: "Big"})
	// Only the Run of Task 7 splits it, so the new Task does not split again.
	withFakeAgent(t, `case "$ORKA_RUN" in 7/*) orka task create --title Small;; esac; orka report --outcome done --summary Designed.
sleep 30`)
	folder := project(t, designSettings(githubSource()), nil)
	testproject.GitRepo(t, folder)
	orka := start(t, folder)

	orka.waitForLine(t, "Run ended: 7/design-1 (Done: done) Designed.")
	lines := orka.linesFor(12 * time.Second)

	for _, line := range lines {
		if strings.Contains(line, "7/build-1") || strings.Contains(line, "Task changed: 7 ") {
			t.Fatalf("orka did more with the parent Task: %q", line)
		}
	}
	if parent := server.GetIssue(7); parent.State != "open" || server.GetIssue(8).Parent != 7 {
		t.Fatalf("parent = %+v, child parent = %d", parent, server.GetIssue(8).Parent)
	}
}
