package main_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/jasondilworth56/orka/internal/testproject"
	"github.com/jasondilworth56/orka/internal/testtools/fakegithub"
	"github.com/jasondilworth56/orka/internal/worker"
)

const (
	designRecord = "---\nversion: 1\nworker: claude\nstate: done\noutcome: done\nstarted: 2026-12-28T10:00:00Z\nended: 2026-12-28T10:30:00Z\nlinks:\n  - https://example.com/design\n---\nThe design:\nuse a cache.\n"
	buildRecord  = "---\nversion: 1\nworker: claude\nstate: running\nstarted: 2026-12-28T11:00:00Z\n---\n"
)

// TestOrkaRunsPrintsTheOutputOfEarlierRunsFromAMarkdownSource proves that an agent reads a design Run's output from its Run Record.
func TestOrkaRunsPrintsTheOutputOfEarlierRunsFromAMarkdownSource(t *testing.T) {
	folder := project(t, validSettings, map[string]string{"fix.md": "---\ntitle: Fix it\nstate: in progress\n---\n"})
	testproject.WriteRunRecord(t, folder, "fix", "design-1.md", designRecord)
	testproject.WriteRunRecord(t, folder, "fix", "build-1.md", buildRecord)

	stdout, stderr, code := runOrka(t, folder, []string{worker.RunVariable + "=fix/build-1", worker.ProjectVariable + "=" + folder}, "runs")

	if code != 0 || stderr != "" {
		t.Fatalf("runs = %q, %q, %d", stdout, stderr, code)
	}
	testproject.AssertContains(t, stdout, "## fix/design-1 (design by claude): Done, outcome done\n", "Link: https://example.com/design\n", "The design:\nuse a cache.\n")
	if strings.Contains(stdout, "fix/build-1") {
		t.Fatalf("runs printed the Run that asked: %q", stdout)
	}
}

// TestOrkaRunsSaysSoWhenTheTaskHasNoEarlierRun proves that an empty answer is not mistaken for a failure.
func TestOrkaRunsSaysSoWhenTheTaskHasNoEarlierRun(t *testing.T) {
	folder := project(t, validSettings, map[string]string{"fix.md": "---\ntitle: Fix it\nstate: in progress\n---\n"})
	testproject.WriteRunRecord(t, folder, "fix", "build-1.md", buildRecord)

	stdout, _, code := runOrka(t, folder, []string{worker.RunVariable + "=fix/build-1"}, "runs")

	if code != 0 || stdout != "orka: no earlier Run on the Task fix\n" {
		t.Fatalf("runs = %q, %d", stdout, code)
	}
}

// TestOrkaRunsEscapesTerminalControlsInASummary proves that output from an earlier Run cannot control the terminal.
func TestOrkaRunsEscapesTerminalControlsInASummary(t *testing.T) {
	folder := project(t, validSettings, map[string]string{"fix.md": "---\ntitle: Fix it\nstate: in progress\n---\n"})
	testproject.WriteRunRecord(t, folder, "fix", "design-1.md", strings.Replace(designRecord, "The design:", "\x1b[2Jdesign:", 1))
	testproject.WriteRunRecord(t, folder, "fix", "build-1.md", buildRecord)

	stdout, _, _ := runOrka(t, folder, []string{worker.RunVariable + "=fix/build-1"}, "runs")

	if strings.Contains(stdout, "\x1b") || !strings.Contains(stdout, `\x1b[2Jdesign:`) {
		t.Fatalf("runs = %q", stdout)
	}
}

// TestOrkaRunsPrintsTheOutputOfEarlierRunsFromAGitHubSource proves that the same command reads the Run Record in an issue comment.
func TestOrkaRunsPrintsTheOutputOfEarlierRunsFromAGitHubSource(t *testing.T) {
	server := withFakeGitHub(t)
	server.AddIssue(fakegithub.Issue{Number: 7, Title: "Fix it"})
	readRuns := filepath.Join(t.TempDir(), "runs.out")
	settingsText := "version: 1\ninterval: 5s\nsource:\n  kind: github\n  repo: " + fakegithub.Repo + "\nworkers:\n" +
		"  designer:\n    kind: program\n    command: 'orka report --outcome done --summary \"The design.\"'\n" +
		"  builder:\n    kind: program\n    command: 'orka runs > " + readRuns + " && orka report --outcome done'\n" +
		"steps:\n  - name: design\n    worker: designer\n  - name: build\n    worker: builder\n    needs: [design]\n"
	folder := project(t, settingsText, nil)
	orka := start(t, folder)

	orka.waitForLine(t, "Run ended: 7/build-1 (Done: done)")

	testproject.AssertContains(t, waitForFile(t, readRuns), "## 7/design-1 (design by designer): Done, outcome done\n", "The design.\n")
}
