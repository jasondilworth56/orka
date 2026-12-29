package main_test

import (
	"strings"
	"testing"

	"github.com/jasondilworth56/orka/internal/testproject"
)

const humanSettings = "version: 1\nsource:\n  kind: markdown\nworkers:\n  human:\n    kind: human\nsteps:\n  - name: merge\n    worker: human\n"

const waitingHumanRecord = "---\nversion: 1\nworker: human\nstate: waiting\nstarted: 2026-12-28T10:00:00Z\n---\n"

// TestAPersonEndsAHumanRunWithOrkaReportAndItsTaskIsDone proves the whole path of a Task through a human Step.
func TestAPersonEndsAHumanRunWithOrkaReportAndItsTaskIsDone(t *testing.T) {
	folder := project(t, strings.Replace(humanSettings, "version: 1\n", "version: 1\ninterval: 5s\n", 1), map[string]string{"fix.md": "---\ntitle: Fix it\n---\n"})
	orka := start(t, folder)
	orka.waitForLine(t, "Run started: fix/merge-1 (merge by human)")
	testproject.AssertContains(t, readFile(t, folder, ".tasks/.runs/fix/merge-1.md"), "state: waiting\n")

	stdout, stderr, code := runReport(t, folder, nil, "--run", "fix/merge-1", "--outcome", "done", "--summary", "Merged.")

	if code != 0 || stdout != "orka: Run fix/merge-1 ended with the outcome done\n" {
		t.Fatalf("report = %q, %q, %d", stdout, stderr, code)
	}
	orka.waitForLine(t, "Run ended: fix/merge-1 (Done: done) Merged.")
	orka.waitForLine(t, "Task changed: fix (Done) Fix it")
}

// TestOrkaWaitingListsTheHumanRunsThatWaitWithNoLoop proves that a person on another machine can see what waits for them.
func TestOrkaWaitingListsTheHumanRunsThatWaitWithNoLoop(t *testing.T) {
	folder := project(t, humanSettings, map[string]string{
		"fix.md":  "---\ntitle: Fix it\nstate: in progress\n---\n",
		"done.md": "---\ntitle: Old work\nstate: done\n---\n",
	})
	testproject.WriteRunRecord(t, folder, "fix", "merge-1.md", waitingHumanRecord)
	testproject.WriteRunRecord(t, folder, "done", "merge-1.md", strings.Replace(waitingHumanRecord, "state: waiting\n", "state: done\noutcome: done\n", 1))

	stdout, stderr, code := runOrka(t, folder, nil, "waiting")

	if code != 0 || stderr != "" {
		t.Fatalf("waiting = %q, %q, %d", stdout, stderr, code)
	}
	lines := strings.Split(strings.TrimSpace(stdout), "\n")
	if len(lines) != 2 || !strings.HasPrefix(lines[0], "fix/merge-1  Fix it  (waiting since ") || !strings.Contains(lines[1], "orka report --run") {
		t.Fatalf("waiting = %q", stdout)
	}
}

// TestOrkaWaitingSaysSoWhenNoHumanRunWaits proves that an empty list is not mistaken for a failure.
func TestOrkaWaitingSaysSoWhenNoHumanRunWaits(t *testing.T) {
	folder := project(t, humanSettings, map[string]string{"fix.md": "---\ntitle: Fix it\n---\n"})

	stdout, _, code := runOrka(t, folder, nil, "waiting")

	if code != 0 || stdout != "orka: no human Run waits\n" {
		t.Fatalf("waiting = %q, %d", stdout, code)
	}
}

// TestOrkaWaitingReadsTheWorkerFromTheSettingsNotTheRunRecord proves that an edited Run Record cannot list a Run that waits for an answer.
func TestOrkaWaitingReadsTheWorkerFromTheSettingsNotTheRunRecord(t *testing.T) {
	folder := project(t, settingsWithCommand("true", ""), map[string]string{"fix.md": "---\ntitle: Fix it\nstate: in progress\n---\n"})
	testproject.WriteRunRecord(t, folder, "fix", "build-1.md", waitingHumanRecord)

	stdout, _, code := runOrka(t, folder, nil, "waiting")

	if code != 0 || stdout != "orka: no human Run waits\n" {
		t.Fatalf("waiting = %q, %d", stdout, code)
	}
}

// TestAReportOnAWaitingRunOfAProgramIsRefused proves that only a human Step lets orka report end a Run with no answer.
func TestAReportOnAWaitingRunOfAProgramIsRefused(t *testing.T) {
	folder := project(t, settingsWithCommand("true", ""), map[string]string{"fix.md": "---\n---\n"})
	testproject.WriteRunRecord(t, folder, "fix", "build-1.md", waitingHumanRecord)

	_, stderr, code := runReport(t, folder, nil, "--run", "fix/build-1", "--outcome", "done")

	if code != 1 || !strings.Contains(stderr, "record the answer first with orka question answer") {
		t.Fatalf("report = %q, %d", stderr, code)
	}
}

// TestOrkaReportWithALinkEndsAWaitingHumanPullRequestRunAsDone proves that a person who opened the pull request can end its Run.
func TestOrkaReportWithALinkEndsAWaitingHumanPullRequestRunAsDone(t *testing.T) {
	pullRequestSettings := humanSettings + "  - name: pull-request\n    kind: pull-request\n    worker: human\n    needs: [merge]\n"
	folder := project(t, pullRequestSettings, map[string]string{"fix.md": "---\ntitle: Fix it\nstate: in progress\n---\n"})
	testproject.WriteRunRecord(t, folder, "fix", "pull-request-1.md", waitingHumanRecord)

	stdout, stderr, code := runReport(t, folder, nil, "--run", "fix/pull-request-1", "--outcome", "done", "--link", "https://example.com/pull/7")

	if code != 0 || stdout != "orka: Run fix/pull-request-1 ended with the outcome done\n" {
		t.Fatalf("report = %q, %q, %d", stdout, stderr, code)
	}
	testproject.AssertContains(t, readFile(t, folder, ".tasks/.runs/fix/pull-request-1.md"), "state: done\n", "outcome: done\n", "links:\n  - https://example.com/pull/7\n")
}
