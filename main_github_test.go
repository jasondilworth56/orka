package main_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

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

// TestAGitHubRepoThatOrkaCannotReachIsRefused proves the start-up check of a GitHub Source.
func TestAGitHubRepoThatOrkaCannotReachIsRefused(t *testing.T) {
	withFakeGitHub(t)
	settingsText := strings.Replace(githubSettings("true"), fakegithub.Repo, "owner/missing", 1)

	if message := refusal(t, project(t, settingsText, nil)); !strings.Contains(message, "cannot reach the GitHub repo owner/missing") {
		t.Fatalf("stderr = %q", message)
	}
}
