package main

import (
	"io"
	"os"
	"path/filepath"
	"regexp"
	"testing"

	orkarun "github.com/jasondilworth56/orka/internal/run"
	"github.com/jasondilworth56/orka/internal/settings"
	"github.com/jasondilworth56/orka/internal/testproject"
	"github.com/jasondilworth56/orka/internal/worker"
)

// TestTheBoardKeyWritesTheSameRunRecordAsOrkaReport proves that the board's key is only a front for orka report.
func TestTheBoardKeyWritesTheSameRunRecordAsOrkaReport(t *testing.T) {
	const humanSettings = "version: 1\nsource:\n  kind: markdown\nworkers:\n  human:\n    kind: human\nsteps:\n  - name: merge\n    worker: human\n"
	const waitingRecord = "---\nversion: 1\nworker: human\nstate: waiting\nstarted: 2026-12-28T10:00:00Z\n---\n"
	folders := map[string]string{}
	for _, name := range []string{"command", "board"} {
		folder := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix it\nstate: in progress\n---\n"})
		testproject.WriteSettings(t, folder, humanSettings)
		testproject.WriteRunRecord(t, folder, "fix", "merge-1.md", waitingRecord)
		folders[name] = folder
	}

	t.Setenv(worker.RunVariable, "")
	if err := os.Unsetenv(worker.RunVariable); err != nil {
		t.Fatal(err)
	}
	t.Setenv(worker.ProjectVariable, folders["command"])
	if code := report([]string{"--run", "fix/merge-1", "--outcome", "failed"}, io.Discard, io.Discard); code != 0 {
		t.Fatalf("orka report exited with %d", code)
	}
	loaded, err := settings.Load(folders["board"])
	if err != nil {
		t.Fatal(err)
	}
	if err := boardReport(folders["board"], loaded)("fix/merge-1", orkarun.OutcomeFailed); err != nil {
		t.Fatal(err)
	}

	fromCommand, fromBoard := runRecordWithoutEnd(t, folders["command"]), runRecordWithoutEnd(t, folders["board"])
	testproject.AssertContains(t, fromCommand, "state: done\n", "outcome: failed\n")
	if fromBoard != fromCommand {
		t.Fatalf("the board wrote\n%s\norka report wrote\n%s", fromBoard, fromCommand)
	}
}

// endedLine matches the time that a Run ended, which two reports cannot share.
var endedLine = regexp.MustCompile(`(?m)^ended: .*\n`)

// runRecordWithoutEnd reads the Run Record of fix/merge-1 in a project, with its end time taken out.
func runRecordWithoutEnd(t *testing.T, folder string) string {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(folder, ".tasks", ".runs", "fix", "merge-1.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !endedLine.Match(content) {
		t.Fatalf("the Run Record has no end time:\n%s", content)
	}
	return endedLine.ReplaceAllString(string(content), "")
}
