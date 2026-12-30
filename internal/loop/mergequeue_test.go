package loop_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jasondilworth56/orka/internal/event"
	"github.com/jasondilworth56/orka/internal/github"
	"github.com/jasondilworth56/orka/internal/loop"
	"github.com/jasondilworth56/orka/internal/markdown"
	"github.com/jasondilworth56/orka/internal/merge"
	"github.com/jasondilworth56/orka/internal/run"
	"github.com/jasondilworth56/orka/internal/settings"
	"github.com/jasondilworth56/orka/internal/task"
	"github.com/jasondilworth56/orka/internal/testproject"
	"github.com/jasondilworth56/orka/internal/testtools/fakegithub"
)

// withMergeQueue gives settings with one merge Step that the Merge Queue does.
func withMergeQueue() settings.Settings {
	return settings.Settings{
		Interval: testInterval,
		Workers:  map[string]settings.Worker{"queue": {Kind: settings.MergeQueue}},
		Steps:    []settings.Step{{Name: "merge", Worker: "queue"}},
	}
}

// queueProject makes a git project with the Task files, an origin, and a Task Branch on origin for each Task, which
// changes a file of its own. It gives a fake GitHub with a pull request for each Task Branch, numbered from 1 in the
// order of the IDs, and the config of a loop whose Merge Queue uses that fake GitHub.
func queueProject(t *testing.T, tasks map[string]string, ids ...string) (*fakegithub.Server, loop.Config) {
	t.Helper()
	project := testproject.WithTasks(t, tasks)
	repoWithIdentity(t, project)
	origin := t.TempDir()
	testproject.Git(t, origin, "init", "--quiet", "--bare", "--initial-branch=main")
	testproject.Git(t, project, "remote", "add", "origin", origin)
	testproject.Git(t, project, "push", "--quiet", "origin", "main")
	server := fakegithub.New()
	t.Cleanup(server.Close)
	server.GitFolder = origin
	for index, id := range ids {
		branch := "orka/" + id
		testproject.Git(t, project, "switch", "--quiet", "--create", branch)
		if err := os.WriteFile(filepath.Join(project, id+".txt"), []byte(id+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		testproject.Git(t, project, "add", id+".txt")
		testproject.Git(t, project, "commit", "--quiet", "--message", "work on "+id)
		testproject.Git(t, project, "push", "--quiet", "origin", branch)
		testproject.Git(t, project, "switch", "--quiet", "main")
		server.AddPullRequest(fakegithub.PullRequest{Number: index + 1, Head: branch, Base: "main"})
	}
	client, err := github.NewClientFor(server.URL, "test-token")
	if err != nil {
		t.Fatal(err)
	}
	merger := merge.Merger{Pulls: github.Pulls{Client: client, Repo: fakegithub.Repo}, Poll: 10 * time.Millisecond, Limit: 10 * time.Second}
	return server, loop.Config{Settings: withMergeQueue(), ProjectFolder: project, BaseBranch: "main", Merger: merger}
}

// runEnded accepts the RunEnded Event of the Run with the ID.
func runEnded(id string) func(event.Event) bool {
	return func(received event.Event) bool { return received.Run.ID == id }
}

// requestIndex gives the place of the first request to the fake GitHub that is the method and path, or -1.
func requestIndex(server *fakegithub.Server, request string) int {
	return slices.Index(server.Requests(), request)
}

// TestTwoReadyPullRequestsMergeOneAfterTheOtherAndTheSecondIsUpdatedAfterTheFirstMerges proves the order and the
// one-at-a-time rule of the Merge Queue. Task b has the higher Priority, so its pull request merges first.
func TestTwoReadyPullRequestsMergeOneAfterTheOtherAndTheSecondIsUpdatedAfterTheFirstMerges(t *testing.T) {
	server, config := queueProject(t, map[string]string{"a.md": "---\ntitle: A\n---\n", "b.md": "---\ntitle: B\npriority: high\n---\n"}, "a", "b")
	_, events := runningLoop(t, config)

	first := waitFor(t, events, event.RunEnded, func(received event.Event) bool { return received.Run.Step == "merge" })
	second := waitFor(t, events, event.RunEnded, func(received event.Event) bool { return received.Run.Step == "merge" })

	if first.Run.ID != "b/merge-1" || second.Run.ID != "a/merge-1" || first.Run.Outcome != run.OutcomeDone || second.Run.Outcome != run.OutcomeDone {
		t.Fatalf("first = %+v, second = %+v", first.Run, second.Run)
	}
	firstMerge := requestIndex(server, "PUT /repos/owner/project/pulls/2/merge")
	secondUpdate := requestIndex(server, "PUT /repos/owner/project/pulls/1/update-branch")
	secondMerge := requestIndex(server, "PUT /repos/owner/project/pulls/1/merge")
	if firstMerge < 0 || secondUpdate < firstMerge || secondMerge < secondUpdate || requestIndex(server, "PUT /repos/owner/project/pulls/2/update-branch") >= 0 {
		t.Fatalf("requests = %q", server.Requests())
	}
	if len(second.Run.Links) != 1 || !strings.HasSuffix(second.Run.Links[0], "/pull/1") || second.Run.Summary != "Merged "+second.Run.Links[0] {
		t.Fatalf("the Run Record of a/merge-1 = %+v", second.Run)
	}
}

// TestAnOpenMergeQueueRunGoesOnAfterARestart proves that orka puts a Merge Queue Run that an earlier copy left Running
// back in the queue, and does not fail it.
func TestAnOpenMergeQueueRunGoesOnAfterARestart(t *testing.T) {
	server, config := queueProject(t, map[string]string{"a.md": "---\ntitle: A\nstate: in progress\n---\n"}, "a")
	testproject.WriteRunRecord(t, config.ProjectFolder, "a", "merge-1.md", "---\nversion: 1\nworker: queue\nstate: running\nstarted: 2026-12-28T10:00:00Z\n---\n")
	_, events := runningLoop(t, config)

	ended := waitFor(t, events, event.RunEnded, runEnded("a/merge-1"))
	waitFor(t, events, event.TaskChanged, taskIs("a", task.Done))

	if ended.Run.Outcome != run.OutcomeDone || ended.Run.Failure != "" || !server.GetPullRequest(1).Merged {
		t.Fatalf("ended = %+v", ended.Run)
	}
}

// TestAFailedCheckEndsTheMergeQueueRunFailedWithTheReason proves that the Run Record says which check failed.
func TestAFailedCheckEndsTheMergeQueueRunFailedWithTheReason(t *testing.T) {
	server, config := queueProject(t, map[string]string{"a.md": "---\ntitle: A\n---\n"}, "a")
	server.AddPullRequest(fakegithub.PullRequest{Number: 1, Head: "orka/a", Base: "main", FailedCheck: "lint"})
	_, events := runningLoop(t, config)

	ended := waitFor(t, events, event.RunEnded, runEnded("a/merge-1"))

	if ended.Run.Outcome != run.OutcomeFailed || !strings.Contains(ended.Run.Summary, "lint (failure)") || server.GetPullRequest(1).Merged {
		t.Fatalf("ended = %+v", ended.Run)
	}
}

// TestADrainDoesNotWaitForAMergeQueueRun proves that orka can exit while a pull request waits for CI, and keeps its Run
// Running for the next copy.
func TestADrainDoesNotWaitForAMergeQueueRun(t *testing.T) {
	server, config := queueProject(t, map[string]string{"a.md": "---\ntitle: A\n---\n"}, "a")
	server.AddPullRequest(fakegithub.PullRequest{Number: 1, Head: "orka/a", Base: "main", ChecksPending: 1 << 30})
	markdownSource, err := markdown.Open(config.ProjectFolder)
	if err != nil {
		t.Fatal(err)
	}
	drain := make(chan struct{})
	config.Drain = drain
	events := make(chan event.Event)
	finished := make(chan bool, 1)
	go func() { finished <- loop.Run(context.Background(), markdownSource, config, events) }()
	waitFor(t, events, event.RunStarted, anyEvent)

	close(drain)

	waitForClose(t, events)
	record, err := os.ReadFile(filepath.Join(config.ProjectFolder, ".tasks", ".runs", "a", "merge-1.md"))
	if !<-finished || err != nil || !strings.Contains(string(record), "state: running") {
		t.Fatalf("drained, Run Record = %q, %v", record, err)
	}
}
