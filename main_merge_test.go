package main_test

import (
	"strings"
	"testing"

	"github.com/jasondilworth56/orka/internal/testproject"
	"github.com/jasondilworth56/orka/internal/testtools/fakegithub"
)

// mergeQueueSettings gives settings for the fake repo with one merge Step that the Merge Queue does.
const mergeQueueSettings = "version: 1\ninterval: 5s\nsource:\n  kind: github\n  repo: " + fakegithub.Repo +
	"\nworkers:\n  queue:\n    kind: merge-queue\nsteps:\n  - name: merge\n    worker: queue\n"

// mergeQueueProject makes a project whose Task 7 has a Task Branch, with a fake GitHub that holds its pull request.
func mergeQueueProject(t *testing.T, pull fakegithub.PullRequest) (*fakegithub.Server, string) {
	t.Helper()
	server := withFakeGitHub(t)
	server.AddIssue(fakegithub.Issue{Number: 7, Title: "Fix it"})
	folder := project(t, mergeQueueSettings, nil)
	testproject.GitRepo(t, folder)
	testproject.Git(t, folder, "branch", "orka/7-fix-it")
	origin := t.TempDir()
	testproject.Git(t, origin, "clone", "--quiet", "--bare", folder, ".")
	server.GitFolder = origin
	pull.Number, pull.Head, pull.Base = 3, "orka/7-fix-it", "main"
	server.AddPullRequest(pull)
	return server, folder
}

// TestTheMergeQueueMergesAnUpToDateGreenPullRequestWithNoAgent proves the Merge Queue in orka, from the Run to the Run Record.
func TestTheMergeQueueMergesAnUpToDateGreenPullRequestWithNoAgent(t *testing.T) {
	server, folder := mergeQueueProject(t, fakegithub.PullRequest{})
	orka := start(t, folder)

	orka.waitForLine(t, "Run started: 7/merge-1 (merge by queue)")
	ended := orka.waitForLine(t, "Run ended: 7/merge-1")
	orka.waitForLine(t, "Task changed: 7 (Done) Fix it")

	if !strings.Contains(ended, "(Done: done) Merged "+server.URL+"/owner/project/pull/3") || !server.GetPullRequest(3).Merged {
		t.Fatalf("ended = %q, pull = %+v", ended, server.GetPullRequest(3))
	}
	testproject.AssertContains(t, server.Comments(7)[0].Body, "links:", "/owner/project/pull/3")
}

// TestAFailedCheckEndsTheMergeQueueRunFailedInTheRunRecord proves that the reason reaches the Run Record on GitHub.
func TestAFailedCheckEndsTheMergeQueueRunFailedInTheRunRecord(t *testing.T) {
	server, folder := mergeQueueProject(t, fakegithub.PullRequest{FailedCheck: "lint"})
	orka := start(t, folder)

	ended := orka.waitForLine(t, "Run ended: 7/merge-1")

	if !strings.Contains(ended, "(Done: failed) a check of the pull request") || !strings.Contains(ended, "lint (failure)") || server.GetPullRequest(3).Merged {
		t.Fatalf("ended = %q", ended)
	}
}
