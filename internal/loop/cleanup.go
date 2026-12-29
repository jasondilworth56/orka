package loop

import (
	"time"

	"github.com/jasondilworth56/orka/internal/event"
	"github.com/jasondilworth56/orka/internal/run"
	"github.com/jasondilworth56/orka/internal/runbranch"
	"github.com/jasondilworth56/orka/internal/task"
	"github.com/jasondilworth56/orka/internal/taskbranch"
	"github.com/jasondilworth56/orka/internal/worktree"
)

// fetchGap is the shortest time between two fetches of the Base Branch, because each fetch is a network call in the loop.
const fetchGap = 5 * time.Minute

// cleanUp deletes each Run Branch and Task Branch of a finished Task whose commits are joined, and removes empty
// Worktree folders (ADR 0027). A finished Task is one that is not Ready or In Progress, or that the Source no longer
// lists. It reads the branches from git, not the Source, so it also finds the branches of Tasks that are gone.
// A branch with commits that are not joined stays, and orka names it once.
func (loop *looper) cleanUp(current map[string]task.Task, runsByTask map[string][]run.Run, blocked map[string]bool, now time.Time) []event.Event {
	if len(loop.config.Settings.AgentKinds()) == 0 {
		return nil
	}
	project := loop.config.ProjectFolder
	finished := func(taskID string) bool {
		return !blocked[taskID] && !isStarted(current, taskID) && !hasOpenRun(runsByTask[taskID]) && !loop.holdsProcessOf(taskID)
	}
	changes := loop.deleteRunBranches(finished, now)
	changes = append(changes, loop.deleteTaskBranches(current, finished, now)...)
	err := worktree.RemoveEmptyFolders(project)
	return append(changes, loop.cleanupResult(worktree.Folder, event.WorktreeKept, err, now)...)
}

// isStarted reports whether the Source lists the Task as Ready or In Progress. A new Task Branch holds no commits of its
// own, so it would look merged.
func isStarted(current map[string]task.Task, taskID string) bool {
	listed, known := current[taskID]
	return known && (listed.State == task.Ready || listed.State == task.InProgress)
}

// deleteRunBranches deletes each joined Run Branch of a finished Task whose Worktree is gone. It checks against the
// Task Branch, or against the Base Branch if the Task Branch is gone.
func (loop *looper) deleteRunBranches(finished func(string) bool, now time.Time) []event.Event {
	project := loop.config.ProjectFolder
	ids, err := runbranch.Left(project)
	if err != nil {
		return loop.cleanupResult(runbranch.Prefix, event.BranchKept, err, now)
	}
	var changes []event.Event
	for _, id := range ids {
		taskID, _, _, _ := run.ParseID(id)
		if !finished(taskID) || worktree.Exists(project, id) {
			continue
		}
		name, _ := runbranch.Name(id)
		into, err := loop.joinTarget(taskID)
		if err == nil {
			err = runbranch.Delete(project, id, into)
		}
		changes = append(changes, loop.cleanupResult(name, event.BranchKept, err, now)...)
	}
	return changes
}

// joinTarget gives the full ref that the Run Branches of the Task join: its local Task Branch, or the Base Branch.
func (loop *looper) joinTarget(taskID string) (string, error) {
	project := loop.config.ProjectFolder
	names, err := taskbranch.Left(project)
	if err != nil {
		return "", err
	}
	for _, name := range names {
		if taskbranch.TaskOf(loop.config.Settings.Source, name, []string{taskID}) == taskID {
			return "refs/heads/" + name, nil
		}
	}
	return taskbranch.BaseRef(project, loop.config.BaseBranch), nil
}

// deleteTaskBranches deletes each merged local Task Branch of a finished Task that has no Run Branch left. Only a Done
// Task's Task Branch can make orka fetch the Base Branch, because a code host merge makes it Done.
func (loop *looper) deleteTaskBranches(current map[string]task.Task, finished func(string) bool, now time.Time) []event.Event {
	project, base := loop.config.ProjectFolder, loop.config.BaseBranch
	names, err := taskbranch.Left(project)
	if err != nil {
		return loop.cleanupResult(taskbranch.Prefix, event.BranchKept, err, now)
	}
	runIDs, err := runbranch.Left(project)
	if err != nil {
		return loop.cleanupResult(runbranch.Prefix, event.BranchKept, err, now)
	}
	knownIDs := sortedTaskIDs(current)
	var changes []event.Event
	for _, name := range names {
		taskID := taskbranch.TaskOf(loop.config.Settings.Source, name, knownIDs)
		if !finished(taskID) || hasRunBranch(runIDs, taskID) {
			continue
		}
		merged, err := taskbranch.Merged(project, base, name)
		if err == nil && !merged && current[taskID].State == task.Done && loop.fetchDue(now) {
			changes = append(changes, loop.fetchBase(now)...)
			merged, err = taskbranch.Merged(project, base, name)
		}
		if err == nil && merged {
			err = taskbranch.Delete(project, base, name)
		}
		changes = append(changes, loop.cleanupResult(name, event.BranchKept, err, now)...)
	}
	return changes
}

// hasRunBranch reports whether a Run Branch of the Task is left.
func hasRunBranch(runIDs []string, taskID string) bool {
	for _, id := range runIDs {
		if owner, _, _, err := run.ParseID(id); err == nil && owner == taskID {
			return true
		}
	}
	return false
}

// fetchDue reports whether fetchGap has gone by since the last fetch of the Base Branch.
func (loop *looper) fetchDue(now time.Time) bool {
	return now.Sub(loop.memory.lastFetch) >= fetchGap
}

// fetchBase fetches the Base Branch from origin, and names a failure once.
func (loop *looper) fetchBase(now time.Time) []event.Event {
	loop.memory.lastFetch = now
	err := taskbranch.FetchBase(loop.config.ProjectFolder, loop.config.BaseBranch)
	return loop.cleanupResult("origin/"+loop.config.BaseBranch, event.FetchFailed, err, now)
}

// cleanupResult gives the Event of a cleanup problem with the thing at ref, unless orka sent the same one before.
func (loop *looper) cleanupResult(ref string, kind event.Kind, err error, now time.Time) []event.Event {
	if err == nil {
		delete(loop.memory.cleanupErrors, ref)
		return nil
	}
	message := err.Error()
	if loop.memory.cleanupErrors[ref] == message {
		return nil
	}
	if loop.memory.cleanupErrors == nil {
		loop.memory.cleanupErrors = map[string]string{}
	}
	loop.memory.cleanupErrors[ref] = message
	return []event.Event{{Time: now, Kind: kind, Ref: ref, Message: cleanupAdvice[kind] + message}}
}

// cleanupAdvice tells a person what a cleanup problem means for them.
var cleanupAdvice = map[event.Kind]string{
	event.BranchKept:   "orka keeps the branch, so a person can decide what to do with it: ",
	event.FetchFailed:  "orka checks the Task Branches against the Base Branch that git has: ",
	event.WorktreeKept: "orka cannot remove the empty Worktree folders: ",
}
