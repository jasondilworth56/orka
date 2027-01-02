package merge_test

import (
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jasondilworth56/orka/internal/github"
	"github.com/jasondilworth56/orka/internal/merge"
	"github.com/jasondilworth56/orka/internal/settings"
	"github.com/jasondilworth56/orka/internal/task"
	"github.com/jasondilworth56/orka/internal/taskbranch"
	"github.com/jasondilworth56/orka/internal/testproject"
	"github.com/jasondilworth56/orka/internal/testtools/fakegithub"
	"github.com/jasondilworth56/orka/internal/worker"
	"github.com/jasondilworth56/orka/internal/worktree"
)

const (
	taskBranch = "orka/7-fix"
	runID      = "7/merge-1"
	pullNumber = 3
)

// scene is a project with a Task Branch, its origin, a fake GitHub with its pull request, and a merger for it.
type scene struct {
	project string
	origin  string
	server  *fakegithub.Server
	merger  merge.Merger
	// agentCalls is the file where the fake agent writes a line each time it starts.
	agentCalls string
}

// newScene makes a scene where the Task Branch changes a.txt, and main then changes baseFile, if it is not empty.
// The fake agent runs agentScript.
func newScene(t *testing.T, baseFile, agentScript string) scene {
	t.Helper()
	isolateGit(t)
	origin := t.TempDir()
	testproject.Git(t, origin, "init", "--quiet", "--bare", "--initial-branch=main")
	project := t.TempDir()
	testproject.Git(t, project, "init", "--quiet", "--initial-branch=main")
	commitFile(t, project, "a.txt", "start\n")
	testproject.Git(t, project, "remote", "add", "origin", origin)
	testproject.Git(t, project, "push", "--quiet", "origin", "main")
	testproject.Git(t, project, "switch", "--quiet", "--create", taskBranch)
	commitFile(t, project, "a.txt", "task\n")
	testproject.Git(t, project, "push", "--quiet", "origin", taskBranch)
	testproject.Git(t, project, "switch", "--quiet", "main")
	if baseFile != "" {
		commitFile(t, project, baseFile, "base\n")
		testproject.Git(t, project, "push", "--quiet", "origin", "main")
	}

	server := fakegithub.New()
	t.Cleanup(server.Close)
	server.GitFolder = origin
	server.AddPullRequest(fakegithub.PullRequest{Number: pullNumber, Head: taskBranch, Base: "main"})
	client, err := github.NewClientFor(server.URL, "test-token")
	if err != nil {
		t.Fatal(err)
	}
	agentCalls := filepath.Join(t.TempDir(), "calls")
	claude := testproject.FakeClaude(t, "echo started >> '"+agentCalls+"'\n"+agentScript)
	merger := merge.Merger{
		Pulls: github.Pulls{Client: client, Repo: fakegithub.Repo}, ProjectFolder: project, RunID: runID, TaskBranch: taskBranch,
		Agent: worker.Headless{Claude: claude, AllowedTools: merge.AllowedTools, Limit: 30 * time.Second},
		Poll:  10 * time.Millisecond, Limit: 10 * time.Second, Output: io.Discard,
	}
	return scene{project: project, origin: origin, server: server, merger: merger, agentCalls: agentCalls}
}

// isolateGit keeps the person's own git config, such as commit signing, away from the test, and gives git a name.
func isolateGit(t *testing.T) {
	t.Helper()
	empty := filepath.Join(t.TempDir(), "gitconfig")
	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", empty)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	for _, variable := range []string{"GIT_AUTHOR_NAME", "GIT_COMMITTER_NAME"} {
		t.Setenv(variable, "orka")
	}
	for _, variable := range []string{"GIT_AUTHOR_EMAIL", "GIT_COMMITTER_EMAIL"} {
		t.Setenv(variable, "orka@example.com")
	}
}

// commitFile writes a file in the project and commits it.
func commitFile(t *testing.T, project, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(project, name), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	testproject.Git(t, project, "add", name)
	testproject.Git(t, project, "commit", "--quiet", "--message", "change "+name)
}

// agentStarts gives how many times the fake agent started.
func (current scene) agentStarts() int {
	content, err := os.ReadFile(current.agentCalls)
	if err != nil {
		return 0
	}
	return strings.Count(string(content), "started\n")
}

// requestCount gives how many requests to the fake GitHub start with the method and path.
func (current scene) requestCount(prefix string) int {
	count := 0
	for _, request := range current.server.Requests() {
		if strings.HasPrefix(request, prefix) {
			count++
		}
	}
	return count
}

// TestAnUpToDateGreenPullRequestMergesWithAMergeCommitAndNoAgent proves the easy path: one look, one merge.
func TestAnUpToDateGreenPullRequestMergesWithAMergeCommitAndNoAgent(t *testing.T) {
	current := newScene(t, "", "")

	link, err := current.merger.Merge(context.Background())

	pull := current.server.GetPullRequest(pullNumber)
	if err != nil || !strings.HasSuffix(link, "/pull/3") || !pull.Merged || pull.MergeMethod != "merge" || current.agentStarts() != 0 {
		t.Fatalf("Merge = %q, %v; pull = %+v; agent starts = %d", link, err, pull, current.agentStarts())
	}
}

// TestABehindPullRequestIsUpdatedWaitsForItsChecksAndMergesWithNoAgent proves that orka updates the branch through
// GitHub and waits for CI on the new commit.
func TestABehindPullRequestIsUpdatedWaitsForItsChecksAndMergesWithNoAgent(t *testing.T) {
	current := newScene(t, "b.txt", "")

	_, err := current.merger.Merge(context.Background())

	updates := current.requestCount("PUT /repos/owner/project/pulls/3/update-branch")
	checkReads := current.requestCount("GET /repos/owner/project/commits/")
	if err != nil || !current.server.GetPullRequest(pullNumber).Merged || updates != 1 || checkReads < 2 || current.agentStarts() != 0 {
		t.Fatalf("Merge error %v; updates = %d, check reads = %d, agent starts = %d", err, updates, checkReads, current.agentStarts())
	}
}

// TestAConflictStartsOneAgentAndThenThePullRequestMerges proves that orka pushes the agent's merge and goes on.
func TestAConflictStartsOneAgentAndThenThePullRequestMerges(t *testing.T) {
	current := newScene(t, "a.txt", "printf 'base\\ntask\\n' > a.txt && git add a.txt && git commit --quiet --no-edit")
	baseBefore := originCommit(t, current.origin, "main")

	_, err := current.merger.Merge(context.Background())

	if err != nil || !current.server.GetPullRequest(pullNumber).Merged || current.agentStarts() != 1 {
		t.Fatalf("Merge error %v; pull = %+v; agent starts = %d", err, current.server.GetPullRequest(pullNumber), current.agentStarts())
	}
	testproject.Git(t, current.origin, "merge-base", "--is-ancestor", baseBefore, taskBranch)
	if worktree.Exists(current.project, runID) {
		t.Fatal("the Worktree of the conflict is still there")
	}
}

// TestAnAgentThatLeavesAConflictFailsTheMerge proves that orka checks the agent's work before it pushes.
func TestAnAgentThatLeavesAConflictFailsTheMerge(t *testing.T) {
	current := newScene(t, "a.txt", "true")
	before := originCommit(t, current.origin, taskBranch)

	_, err := current.merger.Merge(context.Background())

	if err == nil || !strings.Contains(err.Error(), "did not resolve the conflicts in a.txt") || current.server.GetPullRequest(pullNumber).Merged {
		t.Fatalf("Merge error = %v", err)
	}
	if originCommit(t, current.origin, taskBranch) != before || worktree.Exists(current.project, runID) {
		t.Fatal("orka pushed the Task Branch or kept the Worktree after the agent failed")
	}
}

// originCommit gives the commit of a branch on origin.
func originCommit(t *testing.T, origin, branch string) string {
	t.Helper()
	output, err := exec.Command("git", "-C", origin, "rev-parse", branch).Output()
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(output))
}

// TestAFailedCheckFailsTheMergeWithTheNameOfTheCheck proves that a failed check stops the merge with its reason.
func TestAFailedCheckFailsTheMergeWithTheNameOfTheCheck(t *testing.T) {
	current := newScene(t, "", "")
	current.server.AddPullRequest(fakegithub.PullRequest{Number: pullNumber, Head: taskBranch, Base: "main", FailedCheck: "lint"})

	_, err := current.merger.Merge(context.Background())

	if err == nil || !strings.Contains(err.Error(), "lint (failure)") || current.server.GetPullRequest(pullNumber).Merged {
		t.Fatalf("Merge error = %v", err)
	}
}

// TestATaskBranchThatGitHubUpdatedBeforeACheckFailedCanBeRebasedAndPushed proves the way back from a failed merge: the
// update of the branch puts a merge commit on origin, and the later rebase accepts it.
func TestATaskBranchThatGitHubUpdatedBeforeACheckFailedCanBeRebasedAndPushed(t *testing.T) {
	current := newScene(t, "base.txt", "")
	current.server.AddPullRequest(fakegithub.PullRequest{Number: pullNumber, Head: taskBranch, Base: "main", FailedCheck: "lint"})
	if _, err := current.merger.Merge(context.Background()); err == nil || current.requestCount("PUT /repos/owner/project/pulls/3/update-branch") == 0 {
		t.Fatalf("Merge error = %v, want a failed check after an update of the branch", err)
	}
	commitFile(t, current.project, "later.txt", "later\n")
	testproject.Git(t, current.project, "push", "--quiet", "origin", "main")

	name, moved, err := taskbranch.Rebase(current.project, "main", settings.Source{Kind: "github"}, task.Task{ID: "7"})
	if err != nil || name != taskBranch || !moved {
		t.Fatalf("Rebase = %q, %v, %v", name, moved, err)
	}
	if err := taskbranch.PushRebased(current.project, name); err != nil {
		t.Fatal(err)
	}

	if origin, local := originCommit(t, current.origin, name), originCommit(t, current.project, name); origin != local {
		t.Fatalf("origin has %s, and the rebased %s is %s", origin, name, local)
	}
}

// TestAMergeThatGitHubRefusesBecauseTheBaseMovedIsTriedAgain proves that orka goes round again after a refusal.
func TestAMergeThatGitHubRefusesBecauseTheBaseMovedIsTriedAgain(t *testing.T) {
	current := newScene(t, "", "")
	current.server.AddPullRequest(fakegithub.PullRequest{Number: pullNumber, Head: taskBranch, Base: "main", RefuseMerges: 1})

	_, err := current.merger.Merge(context.Background())

	if err != nil || !current.server.GetPullRequest(pullNumber).Merged || current.requestCount("PUT /repos/owner/project/pulls/3/merge") != 2 {
		t.Fatalf("Merge error = %v; requests = %q", err, current.server.Requests())
	}
}

// TestAnAlreadyMergedPullRequestGivesItsLinkWithNoMerge proves that a second Run after a merge is done at once.
func TestAnAlreadyMergedPullRequestGivesItsLinkWithNoMerge(t *testing.T) {
	current := newScene(t, "", "")
	current.server.AddPullRequest(fakegithub.PullRequest{Number: pullNumber, Head: taskBranch, Base: "main", State: "closed", Merged: true})

	link, err := current.merger.Merge(context.Background())

	if err != nil || !strings.HasSuffix(link, "/pull/3") || slices.ContainsFunc(current.server.Requests(), func(request string) bool { return strings.HasPrefix(request, "PUT") }) {
		t.Fatalf("Merge = %q, %v; requests = %q", link, err, current.server.Requests())
	}
}

// TestARepoThatAllowsOnlySquashMergesGetsASquashMerge proves that orka uses the merge method that the repo allows.
func TestARepoThatAllowsOnlySquashMergesGetsASquashMerge(t *testing.T) {
	current := newScene(t, "", "")
	current.server.MergeMethods = []string{"squash", "rebase"}

	_, err := current.merger.Merge(context.Background())

	if pull := current.server.GetPullRequest(pullNumber); err != nil || pull.MergeMethod != "squash" {
		t.Fatalf("Merge error = %v; pull = %+v", err, pull)
	}
}

// TestAfterAnUpdateOrkaWaitsForTheChecksOfTheNewCommitToStart proves that a new commit with no checks yet does not
// merge at once, because CI has not started on it.
func TestAfterAnUpdateOrkaWaitsForTheChecksOfTheNewCommitToStart(t *testing.T) {
	current := newScene(t, "b.txt", "")
	current.server.AddPullRequest(fakegithub.PullRequest{Number: pullNumber, Head: taskBranch, Base: "main", LateChecks: true})

	_, err := current.merger.Merge(context.Background())

	checkReads := current.requestCount("GET /repos/owner/project/commits/")
	if err != nil || !current.server.GetPullRequest(pullNumber).Merged || checkReads != 2 {
		t.Fatalf("Merge error %v; check reads = %d; requests = %q", err, checkReads, current.server.Requests())
	}
}

// TestAPullRequestWithNoChecksThatOrkaDidNotUpdateMerges proves that a repo with no CI still merges.
func TestAPullRequestWithNoChecksThatOrkaDidNotUpdateMerges(t *testing.T) {
	current := newScene(t, "", "")
	current.server.AddPullRequest(fakegithub.PullRequest{Number: pullNumber, Head: taskBranch, Base: "main", ChecksMissing: 1 << 30})

	_, err := current.merger.Merge(context.Background())

	if err != nil || !current.server.GetPullRequest(pullNumber).Merged {
		t.Fatalf("Merge error %v", err)
	}
}
