package loop

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"time"

	"github.com/jasondilworth56/orka/internal/event"
	"github.com/jasondilworth56/orka/internal/run"
	"github.com/jasondilworth56/orka/internal/task"
	"github.com/jasondilworth56/orka/internal/taskbranch"
	"github.com/jasondilworth56/orka/internal/worker"
)

// mergeResult is the end of the work of the Merge Queue on the pull request of one Run.
type mergeResult struct {
	runID string
	link  string
	err   error
}

// runMergeQueue starts the merge of the first Run in the Merge Queue when the queue works on no pull request.
// If the Run that it works on has ended in another way, such as when stopStaleRuns stopped it, it stops that merge.
func (loop *looper) runMergeQueue(current map[string]task.Task, runsByTask map[string][]run.Run, blocked map[string]bool, now time.Time) []event.Event {
	if loop.merging != "" {
		if findRun(runsByTask, loop.merging).State.Ended() {
			loop.stopMerge()
		}
		return nil
	}
	queued := loop.queuedRuns(current, runsByTask, blocked)
	if len(queued) == 0 {
		return nil
	}
	next := queued[0]
	merger := loop.config.Merger
	branch, err := taskbranch.Find(loop.config.ProjectFolder, loop.config.Settings.Source, next.TaskID)
	switch {
	case merger.Pulls.Client == nil:
		err = errors.New("orka has no GitHub sign-in for the merge queue")
	case err == nil && branch == "":
		err = fmt.Errorf("the Task %s has no Task Branch", next.TaskID)
	}
	if err != nil {
		return loop.mergeEnded(mergeResult{runID: next.ID, err: err}, now)
	}
	merger.ProjectFolder, merger.RunID, merger.TaskBranch, merger.Output = loop.config.ProjectFolder, next.ID, branch, io.Discard
	var log *os.File
	if loop.config.Settings.Debug {
		if log, err = worker.OpenLog(loop.config.ProjectFolder, next.ID); err == nil {
			merger.Output = log
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	loop.merging, loop.stopMerge = next.ID, cancel
	go func() {
		link, err := merger.Merge(ctx)
		if log != nil {
			_ = log.Close()
		}
		loop.mergeResults <- mergeResult{runID: next.ID, link: link, err: err}
	}()
	return nil
}

// queuedRuns gives the open Runs of the Merge Queue, in the order of the queue: by the Priority of the Task, then by start time.
func (loop *looper) queuedRuns(current map[string]task.Task, runsByTask map[string][]run.Run, blocked map[string]bool) []run.Run {
	var queued []run.Run
	for taskID, runs := range runsByTask {
		if _, known := current[taskID]; !known || blocked[taskID] {
			continue
		}
		for _, candidate := range runs {
			if candidate.State == run.Running && loop.config.Settings.MergeQueueStep(candidate.Step) {
				queued = append(queued, candidate)
			}
		}
	}
	slices.SortFunc(queued, func(first, second run.Run) int {
		return cmp.Or(task.ComparePriority(current[first.TaskID].Priority, current[second.TaskID].Priority),
			first.Started.Compare(second.Started), cmp.Compare(first.ID, second.ID))
	})
	return queued
}

// mergeEnded writes the end of a merge to the Run Record, as orka report does: done with the link of the pull request,
// or failed with the reason. A merge that orka stopped writes nothing, so the Run stays in the queue.
func (loop *looper) mergeEnded(result mergeResult, now time.Time) []event.Event {
	if result.runID == loop.merging {
		loop.merging, loop.stopMerge = "", nil
	}
	if errors.Is(result.err, context.Canceled) {
		return nil
	}
	outcome, summary, links := run.OutcomeDone, "Merged "+result.link, []string{result.link}
	if result.err != nil {
		outcome, summary, links = run.OutcomeFailed, result.err.Error(), nil
	}
	var ended run.Run
	err := loop.taskSource.UpdateRun(result.runID, func(changed *run.Run) error {
		if changed.State.Ended() || changed.Outcome != "" {
			return errAlreadyEnded
		}
		changed.State, changed.Outcome, changed.Summary, changed.Links, changed.Ended = run.Done, outcome, summary, links, now
		ended = *changed
		return nil
	})
	switch {
	case errors.Is(err, errAlreadyEnded):
		return nil
	case err != nil:
		// The Run stays Running, so the queue takes it again, and a merged pull request then gives its link at once.
		return []event.Event{{Time: now, Kind: event.SourceNotWritten, Message: fmt.Sprintf("cannot end Run %s of the merge queue: %v", result.runID, err)}}
	}
	if _, known := loop.memory.runs[ended.ID]; known {
		loop.memory.runs[ended.ID] = ended
	}
	return []event.Event{{Time: now, Kind: event.RunEnded, Run: ended}}
}

// stopMergeQueue stops the merge that the Merge Queue works on, and waits for it to end unless Kill closes first.
// Its Run stays Running, so the next copy of orka takes it again.
func (loop *looper) stopMergeQueue() {
	if loop.merging == "" {
		return
	}
	loop.stopMerge()
	select {
	case <-loop.mergeResults:
	case <-loop.config.Kill:
	}
	loop.merging, loop.stopMerge = "", nil
}
