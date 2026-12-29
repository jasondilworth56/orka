package loop

import (
	"errors"
	"fmt"
	"time"

	"github.com/jasondilworth56/orka/internal/event"
	"github.com/jasondilworth56/orka/internal/prompt"
	"github.com/jasondilworth56/orka/internal/run"
	"github.com/jasondilworth56/orka/internal/settings"
	"github.com/jasondilworth56/orka/internal/task"
	"github.com/jasondilworth56/orka/internal/taskbranch"
	"github.com/jasondilworth56/orka/internal/worktree"
)

// rebaseFirst rebases the Task Branch of an In Progress Task on the latest Base Branch before its next Steps start, and
// gives the Steps to start. A clean rebase needs no Run. A conflict gives the rebase Step in place of the Steps.
// orka pushes a rebased Task Branch with a lease, and pushes it again on a later pass if origin still has the old one.
// orka rebases only when no Run of the Task is going (ADR 0026), so a Task with an open Run gets its Steps as they are.
// A Task whose Task Branch orka cannot rebase, and that no rebase Run can take, starts nothing.
func (loop *looper) rebaseFirst(candidate task.Task, runs []run.Run, steps []settings.Step, now time.Time) ([]settings.Step, []event.Event) {
	if len(steps) == 0 || candidate.State != task.InProgress || len(loop.config.Settings.AgentKinds()) == 0 ||
		hasOpenRun(runs) || loop.holdsProcessOf(candidate.ID) {
		return steps, nil
	}
	project := loop.config.ProjectFolder
	name, moved, err := taskbranch.Rebase(project, loop.config.BaseBranch, loop.config.Settings.Source, candidate)
	if errors.Is(err, taskbranch.ErrConflict) {
		if rebaseStep, found := loop.config.Settings.RebaseStep(); found {
			delete(loop.memory.rebaseErrors, candidate.ID)
			return []settings.Step{rebaseStep}, nil
		}
		err = fmt.Errorf("%w: add a rebase Step to the settings, or rebase the Task Branch by hand", err)
	}
	if err != nil {
		return nil, loop.rebaseProblem(candidate.ID, err, now)
	}
	delete(loop.memory.rebaseErrors, candidate.ID)
	if !moved && !taskbranch.Unpushed(project, name) {
		return steps, nil
	}
	if err := taskbranch.PushRebased(project, name); err != nil {
		return steps, []event.Event{{Time: now, Kind: event.TaskBranchNotPushed, Ref: name, Message: err.Error()}}
	}
	return steps, nil
}

// rebaseProblem gives the Event of a Task Branch that orka cannot rebase, unless orka sent the same one before.
func (loop *looper) rebaseProblem(taskID string, err error, now time.Time) []event.Event {
	message := err.Error()
	if loop.memory.rebaseErrors[taskID] == message {
		return nil
	}
	if loop.memory.rebaseErrors == nil {
		loop.memory.rebaseErrors = map[string]string{}
	}
	loop.memory.rebaseErrors[taskID] = message
	return []event.Event{{Time: now, Kind: event.RebaseFailed, Ref: taskID,
		Message: "orka cannot rebase the Task Branch on the Base Branch, so the Task waits: " + message}}
}

// holdsProcessOf reports whether this copy holds a process or tab of a Run of the Task.
// A Worker can report and then go on working, so its Run can end before its process does.
func (loop *looper) holdsProcessOf(taskID string) bool {
	for id := range loop.processes {
		if owner, _, _, err := run.ParseID(id); err == nil && owner == taskID {
			return true
		}
	}
	return false
}

// hasOpenRebaseRun reports whether a Run of the rebase Step has not ended.
func (loop *looper) hasOpenRebaseRun(runs []run.Run) bool {
	for _, checked := range runs {
		if !checked.State.Ended() && loop.config.Settings.StepKind(checked.Step) == prompt.Rebase {
			return true
		}
	}
	return false
}

// finishRebaseRuns removes the Worktree of each agent rebase Run that has ended and has no tab, in order of Run ID.
// If the Run resolved the conflict, orka then pushes the rebased Task Branch. A Worktree that orka cannot remove
// blocks its Task, as in finishRunBranches.
func (loop *looper) finishRebaseRuns(current map[string]task.Task, runsByTask map[string][]run.Run, blocked map[string]bool, now time.Time) []event.Event {
	project := loop.config.ProjectFolder
	var changes []event.Event
	for _, id := range sortedRunIDs(runsByTask) {
		ended := findRun(runsByTask, id)
		_, held := loop.processes[id]
		if held || !ended.State.Ended() || loop.config.Settings.StepKind(ended.Step) != prompt.Rebase || !worktree.Exists(project, id) {
			continue
		}
		err := worktree.Remove(project, id)
		changes = append(changes, loop.runBranchResult(ended, event.WorktreeKept, err, blocked, now)...)
		if err != nil || !goesOn(loop.config.Settings, ended) {
			continue
		}
		taskBranch, err := taskbranch.Ensure(project, loop.config.BaseBranch, loop.config.Settings.Source, ownerOf(current, ended.TaskID))
		if err == nil {
			err = taskbranch.PushRebased(project, taskBranch)
		}
		if err != nil {
			changes = append(changes, event.Event{Time: now, Kind: event.TaskBranchNotPushed, Ref: taskBranch, Message: err.Error()})
		}
	}
	return changes
}
