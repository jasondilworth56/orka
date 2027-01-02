package loop

import (
	"slices"
	"time"

	"github.com/jasondilworth56/orka/internal/event"
	"github.com/jasondilworth56/orka/internal/run"
	"github.com/jasondilworth56/orka/internal/runbranch"
	"github.com/jasondilworth56/orka/internal/task"
	"github.com/jasondilworth56/orka/internal/taskbranch"
	"github.com/jasondilworth56/orka/internal/worktree"
)

// finishRunBranches deals with the Run Branch of each agent Run that has ended and has no tab, in order of Run ID.
// A Done Run joins its Run Branch onto the Task Branch. Then orka removes its Worktree and Run Branch, and pushes the
// Task Branch. Any other ended Run loses its Worktree but keeps its Run Branch, so its commits stay in the repo.
// A Task with a Run Branch that orka cannot finish goes into blocked, so it cannot go to Done without those commits.
// Git holds which Run Branches are left, so a join that a stopped copy did not finish happens on the next start.
func (loop *looper) finishRunBranches(current map[string]task.Task, runsByTask map[string][]run.Run, blocked map[string]bool, now time.Time) []event.Event {
	if len(loop.config.Settings.AgentKinds()) == 0 {
		return nil
	}
	ids, err := runbranch.Left(loop.config.ProjectFolder)
	if err != nil {
		return loop.runBranchProblem("", event.JoinFailed, "", err, now)
	}
	loop.forgetGoneRunBranches(ids)
	var changes []event.Event
	for _, id := range ids {
		ended := findRun(runsByTask, id)
		if _, held := loop.processes[id]; held || !ended.State.Ended() {
			continue
		}
		if !joins(ended) {
			err := loop.removeEndedWorktree(id)
			changes = append(changes, loop.runBranchResult(ended, event.WorktreeKept, err, blocked, now)...)
			continue
		}
		taskBranch, replaced, kind, err := loop.joinRunBranch(ownerOf(current, ended.TaskID), id)
		changes = append(changes, loop.runBranchResult(ended, kind, err, blocked, now)...)
		if err != nil {
			continue
		}
		if err := pushJoined(loop.config.ProjectFolder, taskBranch, replaced); err != nil {
			changes = append(changes, event.Event{Time: now, Kind: event.TaskBranchNotPushed, Ref: taskBranch, Message: err.Error()})
		}
	}
	return changes
}

// forgetGoneRunBranches drops the join problem of each Run Branch that git no longer has, such as one that a person joined by hand.
// Only a join problem goes: a rebase Run keeps its Worktree problem under its Run ID, and it has no Run Branch.
func (loop *looper) forgetGoneRunBranches(left []string) {
	for id, problem := range loop.memory.runBranchErrors {
		if id != "" && problem.kind == event.JoinFailed && !slices.Contains(left, id) {
			delete(loop.memory.runBranchErrors, id)
		}
	}
}

// joins reports whether the commits of an ended Run go onto the Task Branch. The half-done work of a failed Run does not.
func joins(ended run.Run) bool {
	return ended.State == run.Done && ended.Outcome != run.OutcomeFailed
}

// ownerOf gives the Task with the ID, or a Task with only the ID if the Source no longer lists it.
func ownerOf(current map[string]task.Task, id string) task.Task {
	if owner, known := current[id]; known {
		return owner
	}
	return task.Task{ID: id}
}

// pushJoined pushes the Task Branch after a join. A Task Branch that a rewriting Run Branch replaced needs a lease.
func pushJoined(projectFolder, taskBranch string, replaced bool) error {
	if replaced {
		return taskbranch.PushRebased(projectFolder, taskBranch)
	}
	return taskbranch.Push(projectFolder, taskBranch)
}

// removeEndedWorktree removes the Worktree of a Run that does not join, if it is still there.
func (loop *looper) removeEndedWorktree(id string) error {
	if !worktree.Exists(loop.config.ProjectFolder, id) {
		return nil
	}
	return worktree.Remove(loop.config.ProjectFolder, id)
}

// joinRunBranch joins the Run Branch of a Done Run onto the Task Branch, then removes its Worktree and Run Branch.
// It gives the Task Branch, whether the join replaced it, and the Event Kind that fits a problem.
// A Worktree that a stopped copy removed is made again.
func (loop *looper) joinRunBranch(owner task.Task, id string) (string, bool, event.Kind, error) {
	project := loop.config.ProjectFolder
	taskBranch, err := taskbranch.Ensure(project, loop.config.BaseBranch, loop.config.Settings.Source, owner)
	if err != nil {
		return "", false, event.JoinFailed, err
	}
	if !worktree.Exists(project, id) {
		runBranch, err := runbranch.Name(id)
		if err != nil {
			return "", false, event.JoinFailed, err
		}
		if _, err := worktree.Add(project, id, runBranch); err != nil {
			return "", false, event.JoinFailed, err
		}
	}
	replaced, err := runbranch.Join(project, id, taskBranch)
	if err != nil {
		return "", false, event.JoinFailed, err
	}
	if err := worktree.Remove(project, id); err != nil {
		return "", false, event.WorktreeKept, err
	}
	if err := runbranch.Delete(project, id, "refs/heads/"+taskBranch); err != nil {
		return "", false, event.JoinFailed, err
	}
	return taskBranch, replaced, "", nil
}

// runBranchResult blocks the Task of a Run Branch that orka could not finish, and names the problem once.
func (loop *looper) runBranchResult(ended run.Run, kind event.Kind, err error, blocked map[string]bool, now time.Time) []event.Event {
	if err == nil {
		delete(loop.memory.runBranchErrors, ended.ID)
		return nil
	}
	blocked[ended.TaskID] = true
	return loop.runBranchProblem(ended.ID, kind, ended.TaskID, err, now)
}

// runBranchProblem gives the Event of a problem with the Run Branch of a Run, unless orka sent the same one before.
func (loop *looper) runBranchProblem(id string, kind event.Kind, taskID string, err error, now time.Time) []event.Event {
	message := err.Error()
	if loop.memory.runBranchErrors[id].message == message {
		return nil
	}
	if loop.memory.runBranchErrors == nil {
		loop.memory.runBranchErrors = map[string]branchProblem{}
	}
	loop.memory.runBranchErrors[id] = branchProblem{taskID: taskID, kind: kind, message: message}
	if kind == event.WorktreeKept {
		relative, _ := worktree.RelativePath(id)
		return []event.Event{{Time: now, Kind: kind, Ref: relative,
			Message: "commit or remove the changes in it, so the Task can go on: " + message}}
	}
	return []event.Event{{Time: now, Kind: kind, Ref: id,
		Message: "orka cannot put the commits of the Run on the Task Branch, so Task " + taskID + " waits: " + message}}
}
