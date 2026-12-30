// Package merge merges the pull request of a Task Branch on GitHub. It needs an agent only for a conflict.
package merge

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/jasondilworth56/orka/internal/github"
	"github.com/jasondilworth56/orka/internal/worker"
)

// maxRefusals is how many times GitHub can refuse a merge or an update of the branch before the Run fails.
const maxRefusals = 5

// Merger merges the pull request of one Task Branch.
type Merger struct {
	Pulls         github.Pulls
	ProjectFolder string
	// RunID names the Worktree where the agent resolves a conflict.
	RunID      string
	TaskBranch string
	// Agent resolves a conflict. The merger gives it its Folder.
	Agent worker.Headless
	// Poll is the wait between two looks at the pull request, and Limit is the longest time that the merge can take.
	Poll   time.Duration
	Limit  time.Duration
	Output io.Writer
}

// progress is what the merger remembers from one look at the pull request to the next.
type progress struct {
	method   string
	refusals int
	resolved bool
	// updatedFrom is the head commit that orka asked GitHub to update, until a look shows the new head.
	updatedFrom string
	// updatedTo is the head commit that orka's last update of the branch made.
	updatedTo string
}

// Merge updates, waits for and merges the pull request until it is merged, and gives its link.
// When ctx ends, Merge stops and gives the error of ctx.
func (merger Merger) Merge(ctx context.Context) (string, error) {
	deadline := time.Now().Add(merger.Limit)
	state := &progress{}
	for {
		link, err := merger.try(ctx, state)
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		pause := merger.Poll
		var limited *github.RateLimitError
		switch {
		case errors.As(err, &limited):
			pause = time.Until(limited.Until)
		case err != nil:
			return "", err
		case link != "":
			return link, nil
		}
		if time.Now().Add(pause).After(deadline) {
			return "", fmt.Errorf("the pull request of %s did not merge in %s", merger.TaskBranch, merger.Limit)
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(pause):
		}
	}
}

// try looks at the pull request once and does the next thing that it needs. It gives the link when the pull request is
// merged, or no link and no error when the merger must wait and look again.
func (merger Merger) try(ctx context.Context, state *progress) (string, error) {
	pull, found, err := merger.Pulls.Find(merger.TaskBranch)
	switch {
	case err != nil:
		return "", err
	case !found:
		return "", fmt.Errorf("no pull request has the Task Branch %s as its head", merger.TaskBranch)
	case pull.Merged():
		return pull.HTMLURL, nil
	case pull.State != "open":
		return "", fmt.Errorf("the pull request %s is closed and not merged", pull.HTMLURL)
	case pull.Draft:
		return "", fmt.Errorf("the pull request %s is a draft", pull.HTMLURL)
	case pull.HasConflicts() && state.resolved:
		return "", fmt.Errorf("the pull request %s has conflicts again after the agent resolved them once", pull.HTMLURL)
	case pull.HasConflicts():
		state.resolved = true
		merger.say("the pull request has conflicts: an agent resolves them")
		return "", merger.resolveConflicts(ctx, pull.Base.Ref)
	case pull.Mergeable == nil:
		return "", nil
	}

	behind, err := merger.Pulls.BehindBy(pull.Base.Ref, pull.Head.SHA)
	if err != nil {
		return "", err
	}
	if behind > 0 {
		merger.say(fmt.Sprintf("the branch is %d commits behind %s: GitHub updates it", behind, pull.Base.Ref))
		state.updatedFrom = pull.Head.SHA
		return "", merger.refusable(state, merger.Pulls.UpdateBranch(pull.Number, pull.Head.SHA))
	}
	if state.updatedFrom != "" && pull.Head.SHA != state.updatedFrom {
		state.updatedFrom, state.updatedTo = "", pull.Head.SHA
	}

	checks, err := merger.Pulls.CheckRuns(pull.Head.SHA)
	if err != nil {
		return "", err
	}
	// GitHub shows no checks on a new commit until CI starts. A head that orka did not make can have no CI at all.
	if len(checks) == 0 && pull.Head.SHA == state.updatedTo {
		merger.say("the updated branch has no checks yet: orka waits for CI to start")
		return "", nil
	}
	if failed := failedChecks(checks); len(failed) > 0 {
		return "", fmt.Errorf("a check of the pull request %s failed: %s", pull.HTMLURL, strings.Join(failed, ", "))
	}
	if running := runningChecks(checks); running > 0 {
		merger.say(fmt.Sprintf("%d checks are still running: orka waits", running))
		return "", nil
	}

	if state.method == "" {
		if state.method, err = merger.Pulls.MergeMethod(); err != nil {
			return "", err
		}
	}
	if err := merger.Pulls.Merge(pull.Number, pull.Head.SHA, state.method); err != nil {
		return "", merger.refusable(state, err)
	}
	merger.say("merged " + pull.HTMLURL)
	return pull.HTMLURL, nil
}

// refusable lets the merger look again after GitHub refused, until GitHub has refused maxRefusals times.
func (merger Merger) refusable(state *progress, err error) error {
	if !errors.Is(err, github.ErrRefused) {
		return err
	}
	state.refusals++
	if state.refusals >= maxRefusals {
		return fmt.Errorf("%w (%d times)", err, state.refusals)
	}
	merger.say(err.Error() + ": orka looks again")
	return nil
}

// failedChecks gives the name of each completed check that did not pass.
func failedChecks(checks []github.CheckRun) []string {
	var failed []string
	for _, check := range checks {
		if check.Status == "completed" && !check.Passed() {
			failed = append(failed, check.Name+" ("+check.Conclusion+")")
		}
	}
	return failed
}

// runningChecks counts the checks that have not completed.
func runningChecks(checks []github.CheckRun) int {
	running := 0
	for _, check := range checks {
		if check.Status != "completed" {
			running++
		}
	}
	return running
}

// say writes one line on what the merger does, for the log of the Run.
func (merger Merger) say(line string) {
	_, _ = fmt.Fprintln(merger.Output, "merge queue: "+line)
}
