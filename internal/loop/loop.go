// Package loop checks the Source at a fixed interval, starts and settles Runs, and sends an Event for each change.
// It draws nothing.
package loop

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/jasondilworth56/orka/internal/event"
	"github.com/jasondilworth56/orka/internal/merge"
	"github.com/jasondilworth56/orka/internal/modelchooser"
	"github.com/jasondilworth56/orka/internal/prompt"
	"github.com/jasondilworth56/orka/internal/settings"
	"github.com/jasondilworth56/orka/internal/source"
	"github.com/jasondilworth56/orka/internal/task"
	"github.com/jasondilworth56/orka/internal/worker"
)

// MaxOpenRuns stops a pushed branch with many Ready Tasks from starting a process for each one at once.
const MaxOpenRuns = 4

// MaxAloneTime is how long an agent with no person can work before orka ends its Run.
// Such an agent can wait for ever on a permission prompt that nobody sees.
const MaxAloneTime = 2 * time.Hour

// Config is what the loop needs from the command line.
type Config struct {
	Settings      settings.Settings
	ProjectFolder string
	// Kill closes when orka must end every process group at once, such as on a second Ctrl-C.
	Kill <-chan struct{}
	// Drain closes when the person starts a drain. A nil Drain never closes.
	Drain <-chan struct{}
	// Prompts are the prompts of the Step Kinds, read when orka started.
	Prompts prompt.Prompts
	// Programs gives the full path of the program of each Harness that an agent Step uses, by Harness name.
	Programs map[string]string
	// Orka is the full path of this orka, for agent Runs.
	Orka string
	// BaseBranch is the Base Branch, which each agent Run starts from.
	BaseBranch string
	// Chooser is the Model Chooser. It is nil when Routing is off, and then each Harness uses its default model.
	Chooser *modelchooser.Chooser
	// CacheFolder holds the cached lists of the models of each Harness.
	CacheFolder string
	// Merger is the merger that the Merge Queue copies for each Run. The loop gives the copy the Run and its Task Branch.
	Merger merge.Merger
}

// looper holds what one call of Run keeps while it runs.
type looper struct {
	taskSource source.Source
	config     Config
	processes  map[string]worker.Handle
	exits      chan worker.Exit
	memory     passMemory
	// earlierCopyEnded is true once the Runs that an earlier copy left Running are ended.
	earlierCopyEnded bool
	earlierCopyError string
	// waitingRunsFound is true once this copy has put each Waiting agent Run of an earlier copy in runsToContinue.
	waitingRunsFound bool
	// runsToContinue holds the ID of each Waiting agent Run that still waits for its new session, because its Task
	// could not be read.
	runsToContinue map[string]bool
	// draining is true once the person starts a drain, so no pass starts a Run.
	draining bool
	// drained is true once a drain has no agent or program Run open, so Run can return.
	drained bool
	// unwrittenFailures holds each failure that orka could not write, by Run ID, so a later pass tries it again
	// and the Run does not stay open for ever.
	unwrittenFailures map[string]failureEnding
	// merging is the Run whose pull request the Merge Queue works on, or "" when it works on none.
	merging      string
	stopMerge    context.CancelFunc
	mergeResults chan mergeResult
	// personJoins holds whether a person joins each agent Run that this copy started, by Run ID. The alone-time limit
	// reads it, not the Run Record, because the agent can write its own Run Record.
	personJoins map[string]bool
}

// Run ends the Runs of an earlier copy, then makes one pass at once and one pass each interval until ctx ends.
// When ctx ends, it stops each process that it started and marks its Run Failed, except a Waiting agent Run. It closes events when it returns.
// It returns true when a drain ends because no agent or program Run is open, and false when ctx ends first.
func Run(ctx context.Context, taskSource source.Source, config Config, events chan<- event.Event) bool {
	defer close(events)
	ticker := time.NewTicker(config.Settings.Interval)
	defer ticker.Stop()

	loop := &looper{
		taskSource:  taskSource,
		config:      config,
		processes:   map[string]worker.Handle{},
		personJoins: map[string]bool{},
		exits:       make(chan worker.Exit, MaxOpenRuns),
		// The merge goroutine can then end after the loop stopped waiting for it.
		mergeResults: make(chan mergeResult, 1),
	}
	defer loop.killOnPanic()

	drain := config.Drain
	var pending []event.Event
waiting:
	// The context check comes first, so no pass starts a Run after Ctrl-C.
	// The Events of an exit go out before the pass, which can wait on the Source for a while.
	for ctx.Err() == nil && send(ctx, events, pending) && send(ctx, events, loop.pass(ctx, time.Now())) {
		if loop.drained {
			break
		}
		select {
		case <-ticker.C:
			pending = nil
		case exit := <-loop.exits:
			pending = loop.processEnded(exit, time.Now())
		case result := <-loop.mergeResults:
			pending = loop.mergeEnded(result, time.Now())
		case <-drain:
			drain = nil
			loop.draining = true
			pending = []event.Event{{Time: time.Now(), Kind: event.DrainStarted, Message: "orka starts no new Runs and exits when its agent and program Runs end"}}
		case <-ctx.Done():
			break waiting
		}
	}
	loop.stopMergeQueue()
	// The printer reads until the channel closes, so these sends cannot block for ever.
	for _, change := range loop.stopAll(time.Now()) {
		events <- change
	}
	return loop.drained
}

// send sends each Event, and reports false if ctx ended first.
func send(ctx context.Context, events chan<- event.Event, changes []event.Event) bool {
	for _, change := range changes {
		select {
		case events <- change:
		case <-ctx.Done():
			return false
		}
	}
	return ctx.Err() == nil
}

// stopAll stops every process that this copy started, all at the same time, and marks each Run Failed. A Waiting agent
// Run stays open, so the next start can give it a new session.
// If Kill closes while they stop, every group gets SIGKILL at once.
func (loop *looper) stopAll(now time.Time) []event.Event {
	var stopping sync.WaitGroup
	for id, process := range loop.processes {
		stopping.Go(func() {
			process.Stop()
			worker.RemovePrompt(loop.config.ProjectFolder, id)
		})
	}
	stopped := make(chan struct{})
	go func() {
		stopping.Wait()
		close(stopped)
	}()
	select {
	case <-stopped:
	case <-loop.config.Kill:
		for _, process := range loop.processes {
			process.Kill()
		}
		<-stopped
	}

	var changes []event.Event
	for _, id := range slices.Sorted(maps.Keys(loop.processes)) {
		changes = append(changes, loop.failUnlessWaiting(id, now)...)
	}
	loop.processes = map[string]worker.Handle{}
	return append(changes, loop.saveHandles(now)...)
}

// killOnPanic sends SIGKILL to every process group if the loop panics, so no Worker outlives orka.
func (loop *looper) killOnPanic() {
	if recovered := recover(); recovered != nil {
		for _, process := range loop.processes {
			process.Kill()
		}
		panic(recovered)
	}
}

// sortedIDs returns every Task ID in either map, in order.
func sortedIDs(previous, current map[string]task.Task) []string {
	ids := slices.Collect(maps.Keys(current))
	for id := range previous {
		if _, isThere := current[id]; !isThere {
			ids = append(ids, id)
		}
	}
	slices.SortFunc(ids, task.CompareIDs)
	return ids
}

// startedFirst returns the Task IDs of a map in start order: the In Progress Tasks first, so that started work gets a free
// place before a Ready Task, then by Priority and number.
func startedFirst(tasks map[string]task.Task) []string {
	ids := slices.Collect(maps.Keys(tasks))
	slices.SortFunc(ids, func(first, second string) int {
		return cmp.Or(cmp.Compare(startedRank(tasks[first]), startedRank(tasks[second])), task.CompareStartOrder(tasks[first], tasks[second]))
	})
	return ids
}

// startedRank gives an In Progress Task the place before every other Task in the start order.
func startedRank(candidate task.Task) int {
	if candidate.State == task.InProgress {
		return 0
	}
	return 1
}

// sortedTaskIDs returns the Task IDs of a map in order.
func sortedTaskIDs(tasks map[string]task.Task) []string {
	ids := slices.Collect(maps.Keys(tasks))
	slices.SortFunc(ids, task.CompareIDs)
	return ids
}
