package loop

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/jasondilworth56/orka/internal/event"
	"github.com/jasondilworth56/orka/internal/harness"
	"github.com/jasondilworth56/orka/internal/modelchooser"
	"github.com/jasondilworth56/orka/internal/prompt"
	"github.com/jasondilworth56/orka/internal/run"
	"github.com/jasondilworth56/orka/internal/runbranch"
	"github.com/jasondilworth56/orka/internal/settings"
	"github.com/jasondilworth56/orka/internal/source"
	"github.com/jasondilworth56/orka/internal/task"
	"github.com/jasondilworth56/orka/internal/taskbranch"
	"github.com/jasondilworth56/orka/internal/worker"
	"github.com/jasondilworth56/orka/internal/worktree"
)

// errAlreadyEnded stops UpdateRun from writing a Run that a report or another writer already ended.
var errAlreadyEnded = errors.New("the Run has already ended")

// errLeftOpen stops UpdateRun from failing a Waiting agent Run when orka stops, so the next start can continue it.
var errLeftOpen = errors.New("the Run stays open for the next start")

const noRunMessage = "is In Progress, but has no Run: set its state to ready to start one"

// settle gives an In Progress Task its result, once all of its Runs have ended.
// If no Step stopped and another Step is still to do, the Task stays In Progress for startRuns.
func (loop *looper) settle(settled task.Task, runs []run.Run, now time.Time) []event.Event {
	memory := &loop.memory
	if settled.State != task.InProgress {
		delete(memory.reportedNoRun, settled.ID)
		return nil
	}
	if len(runs) == 0 {
		if memory.reportedNoRun[settled.ID] {
			return nil
		}
		if memory.reportedNoRun == nil {
			memory.reportedNoRun = map[string]bool{}
		}
		memory.reportedNoRun[settled.ID] = true
		return []event.Event{{Time: now, Kind: event.TaskHasNoRun, Ref: settled.ID, Message: noRunMessage}}
	}
	delete(memory.reportedNoRun, settled.ID)
	if hasOpenRun(runs) {
		return nil
	}

	progress := readFlow(loop.config.Settings, runs)
	state, reason := task.NotDone, progress.notDoneReason(loop.config.Settings.Steps)
	if reason == "" {
		if progress.atMaximum {
			return nil
		}
		if len(progress.startable(loop.config.Settings.Steps)) > 0 {
			return nil
		}
		state = task.Done
	}
	err := loop.taskSource.SetTaskState(settled, state, reason)
	if err == nil {
		delete(memory.settleErrors, settled.ID)
		return []event.Event{loop.taskMoved(settled, state, reason, now)}
	}
	if memory.settleErrors[settled.ID] == err.Error() {
		return nil
	}
	if memory.settleErrors == nil {
		memory.settleErrors = map[string]string{}
	}
	memory.settleErrors[settled.ID] = err.Error()
	return []event.Event{{Time: now, Kind: event.SourceNotWritten, Message: err.Error()}}
}

// taskMoved records the new Task State that orka wrote, so the Event comes now and the next pass does not send it again.
func (loop *looper) taskMoved(moved task.Task, state task.State, reason string, now time.Time) event.Event {
	moved.State, moved.NotDoneReason = state, reason
	loop.memory.tasks[moved.ID] = moved
	return event.Event{Time: now, Kind: event.TaskChanged, Task: moved}
}

// isLater reports whether candidate started after other, or at the same time with a higher number.
func isLater(candidate, other run.Run) bool {
	return candidate.Started.After(other.Started) ||
		(candidate.Started.Equal(other.Started) && runNumber(candidate) > runNumber(other))
}

// runNumber gives the number in a Run ID, or 0 if the ID breaks the rule.
func runNumber(numbered run.Run) int {
	_, _, number, _ := run.ParseID(numbered.ID)
	return number
}

// startRuns starts a Run for each Step that a Task can start now, up to the maximum of agent Runs in the settings for
// agents and MaxOpenRuns for programs. Human Runs and Merge Queue Runs have no maximum. In Progress Tasks come before Ready Tasks.
func (loop *looper) startRuns(ctx context.Context, current map[string]task.Task, runsByTask map[string][]run.Run, blocked map[string]bool, now time.Time) []event.Event {
	openAgents, openPrograms := loop.openRuns(runsByTask, true), loop.openRuns(runsByTask, false)
	maxAgents := loop.config.Settings.AgentRunMaximum()
	var changes []event.Event
	for _, id := range startedFirst(current) {
		if ctx.Err() != nil {
			break
		}
		candidate := current[id]
		if blocked[id] {
			continue
		}
		if loop.startFailedBefore(candidate) {
			continue
		}
		runs, skipChanges := loop.skipUnlabelledSteps(&candidate, runsByTask[id], now)
		changes = append(changes, skipChanges...)
		steps, rebaseChanges := loop.rebaseFirst(candidate, runs, loop.stepsToStart(candidate, runs), now)
		changes = append(changes, rebaseChanges...)
		for _, step := range steps {
			if step.SkipsTask(candidate) {
				continue
			}
			human, agent := loop.config.Settings.HumanStep(step.Name), loop.config.Settings.IsAgent(step.Worker)
			program := !agent && !human && !loop.config.Settings.MergeQueueStep(step.Name)
			if (agent && openAgents >= maxAgents) || (program && openPrograms >= MaxOpenRuns) {
				continue
			}
			started, startChanges := loop.startRun(ctx, candidate, step, now)
			changes = append(changes, startChanges...)
			if !started {
				break
			}
			candidate.State = task.InProgress
			if agent {
				openAgents++
			} else if program {
				openPrograms++
			}
		}
	}
	return changes
}

// skipUnlabelledSteps writes a skipped Run for each Step to start that needs a label that the Task lacks. It asks again
// after each skip, because the Steps that need a skipped Step can start at once. It gives the Runs with the new ones.
func (loop *looper) skipUnlabelledSteps(candidate *task.Task, runs []run.Run, now time.Time) ([]run.Run, []event.Event) {
	var changes []event.Event
	// skipStep times each skip so that it counts. This guard keeps a mistake there from writing Run Records without end.
	skippedNow := map[string]bool{}
	for {
		steps := loop.stepsToStart(*candidate, runs)
		skipping := slices.IndexFunc(steps, func(step settings.Step) bool { return step.SkipsTask(*candidate) })
		if skipping < 0 || skippedNow[steps[skipping].Name] {
			return runs, changes
		}
		skippedNow[steps[skipping].Name] = true
		skipped, skipChanges := loop.skipStep(*candidate, steps[skipping], runs, now)
		changes = append(changes, skipChanges...)
		if skipped.ID == "" {
			return runs, changes
		}
		runs = append(slices.Clone(runs), skipped)
		candidate.State = task.InProgress
	}
}

// skipStep moves a Ready Task to In Progress, then writes the Done Run with the Outcome skipped. The Run Record fixes the
// decision, so a label that a person adds later does not start the Step. It gives a Run with no ID if it could not write.
// The Task moves first: a skipped Run Record on a Ready Task does not count, and the next change to the Task would skip
// the first Step again.
func (loop *looper) skipStep(ready task.Task, step settings.Step, runs []run.Run, now time.Time) (run.Run, []event.Event) {
	var changes []event.Event
	if ready.State != task.InProgress {
		if err := loop.taskSource.SetTaskState(ready, task.InProgress, ""); err != nil {
			loop.rememberStartFailed(ready)
			return run.Run{}, []event.Event{{Time: now, Kind: event.SourceNotWritten, Message: err.Error()}}
		}
		changes = append(changes, loop.taskMoved(ready, task.InProgress, "", now))
		ready.State = task.InProgress
	}
	skippedAt := loop.skipTime(step, runs)
	skipped, err := loop.taskSource.CreateRun(run.Run{
		TaskID: ready.ID, Step: step.Name, Worker: step.Worker, State: run.Done, Outcome: run.OutcomeSkipped,
		Summary: "Skipped: the Task has no label " + *step.OnlyWithLabel + ".", Started: skippedAt, Ended: skippedAt,
	})
	if err != nil {
		loop.rememberStartFailed(ready)
		return run.Run{}, append(changes, event.Event{Time: now, Kind: event.SourceNotWritten, Message: err.Error()})
	}
	loop.memory.runs[skipped.ID] = skipped
	return skipped, append(changes, event.Event{Time: now, Kind: event.StepSkipped, Run: skipped})
}

// skipTime gives this clock, or a later time if readFlow needs one for the skipped Run to count. readFlow counts a Run
// only if it started after the latest Runs of its needs ended, the first Step started, and any Run that sent the Task
// back to it ended. Clock skew between copies of orka or a hand edit can put one of those times after this clock.
// Runs of other Steps do not matter here: a later Step that starts before they end is not a problem of the skip.
func (loop *looper) skipTime(step settings.Step, runs []run.Run) time.Time {
	earliest := time.Now()
	later := func(recorded time.Time) {
		if recorded.After(earliest) {
			earliest = recorded
		}
	}
	for _, need := range step.Needs {
		if latest, found := latestRunOf(runs, need); found {
			later(latest.Ended)
		}
	}
	if first, found := loop.config.Settings.FirstStep(); found {
		if latest, found := latestRunOf(runs, first.Name); found {
			later(latest.Started)
		}
	}
	for _, sender := range runs {
		if target, isBack := loop.config.Settings.BackToTarget(sender.Step, sender.Outcome); isBack && target == step.Name && sender.State == run.Done {
			later(sender.Ended)
		}
	}
	return earliest
}

// latestRunOf gives the latest Run of the named Step, as readFlow chooses it.
func latestRunOf(runs []run.Run, stepName string) (run.Run, bool) {
	var latest run.Run
	found := false
	for _, candidate := range runs {
		if candidate.Step == stepName && (!found || isLater(candidate, latest)) {
			latest, found = candidate, true
		}
	}
	return latest, found
}

// openRuns counts the open Runs of agents, or of programs. A Worker can report and then go on working,
// so a live process or tab counts even when its Run has ended. A human Run or a Merge Queue Run has no process, so it
// does not count.
func (loop *looper) openRuns(runsByTask map[string][]run.Run, agents bool) int {
	records := 0
	for _, runs := range runsByTask {
		for _, counted := range runs {
			noProcess := loop.config.Settings.HumanStep(counted.Step) || loop.config.Settings.MergeQueueStep(counted.Step)
			if !counted.State.Ended() && !noProcess && loop.config.Settings.IsAgent(counted.Worker) == agents {
				records++
			}
		}
	}
	live := 0
	for _, handle := range loop.processes {
		if _, isTab := handle.(*worker.Tab); isTab == agents {
			live++
		}
	}
	return max(records, live)
}

// startFailedBefore reports whether a Run of this Task failed to start while the Task looked exactly as it does now.
func (loop *looper) startFailedBefore(candidate task.Task) bool {
	before, failed := loop.memory.startFailed[candidate.ID]
	if failed && !reflect.DeepEqual(before, candidate) {
		delete(loop.memory.startFailed, candidate.ID)
		return false
	}
	return failed
}

// hasOpenRun reports whether any of the Runs has not ended.
func hasOpenRun(runs []run.Run) bool {
	for _, checked := range runs {
		if !checked.State.Ended() {
			return true
		}
	}
	return false
}

// startRun writes the Run Record, moves the Task to In Progress and starts the process, in that order.
// If a step after the Run Record fails, the Run is Failed at once, so it does not stay Running with no process.
func (loop *looper) startRun(ctx context.Context, ready task.Task, step settings.Step, now time.Time) (bool, []event.Event) {
	state := run.Running
	if loop.config.Settings.HumanStep(step.Name) {
		state = run.Waiting
	}
	model, changes := loop.chooseModel(ctx, ready, step, now)
	// After Ctrl-C, the Model Chooser fails with the ended context, which is not a reason to report.
	if ctx.Err() != nil {
		return false, nil
	}
	// The pass read the Source after now, so a Run that it needs can have ended after now. readFlow counts a Run only if it
	// started after its needs ended, and stopStaleRuns stops one that does not count.
	created, err := loop.taskSource.CreateRun(run.Run{
		TaskID: ready.ID, Step: step.Name, Worker: step.Worker, Model: model, Person: loop.config.Settings.PersonJoins(step.Worker, ready.Mode),
		State: state, Started: time.Now(),
	})
	if err != nil {
		loop.rememberStartFailed(ready)
		return false, append(changes, event.Event{Time: now, Kind: event.SourceNotWritten, Message: err.Error()})
	}
	handle, err := loop.startWorker(ready, created, step)
	if err != nil {
		loop.rememberStartFailed(ready)
		worker.RemovePrompt(loop.config.ProjectFolder, created.ID)
		return false, append(changes, loop.failOrRemember(created.ID, "orka could not start the Run: "+err.Error(), now)...)
	}
	if handle != nil {
		loop.processes[created.ID] = handle
		loop.personJoins[created.ID] = created.Person
	}
	if tab, isTab := handle.(*worker.Tab); isTab {
		changes = append(changes, nameTab(tab, created.ID, now)...)
	}
	loop.memory.runs[created.ID] = created

	if ready.State != task.InProgress {
		changes = append(changes, loop.taskMoved(ready, task.InProgress, "", now))
	}
	changes = append(changes, event.Event{Time: now, Kind: event.RunStarted, Run: created})
	return true, append(changes, loop.saveHandles(now)...)
}

// nameTab names the tab after its Run. If Rex cannot name it, an Event says so and the Run goes on.
func nameTab(tab *worker.Tab, runID string, now time.Time) []event.Event {
	if err := tab.NameAfterRun(runID); err != nil {
		return []event.Event{{Time: now, Kind: event.TabNotNamed, Ref: runID, Message: err.Error() + ": the tab keeps its default name"}}
	}
	return nil
}

// chooseModel asks the Model Chooser for the model of an agent Run, when Routing is on.
// If it cannot choose, the Run starts with the Harness's default model, and an Event says why.
func (loop *looper) chooseModel(ctx context.Context, ready task.Task, step settings.Step, now time.Time) (string, []event.Event) {
	stepWorker := loop.config.Settings.Workers[step.Worker]
	if loop.config.Chooser == nil || stepWorker.Kind != "agent" {
		return "", nil
	}
	model, err := loop.askChooser(ctx, ready, step, stepWorker.Harness, now)
	if err != nil {
		return "", []event.Event{{Time: now, Kind: event.ModelNotChosen, Ref: ready.ID, Message: err.Error() + ": the Harness uses its default model"}}
	}
	return model, nil
}

// askChooser gives the Model Chooser the Task, the Step and the cached models of the Harness, and gives its pick.
func (loop *looper) askChooser(ctx context.Context, ready task.Task, step settings.Step, harnessName string, now time.Time) (string, error) {
	models, err := harness.Models(loop.config.CacheFolder, harnessName, now)
	if err != nil {
		return "", err
	}
	body, err := loop.taskSource.TaskBody(ready.ID)
	if err != nil {
		return "", err
	}
	input := modelchooser.Input{TaskTitle: ready.Title, TaskBody: body, Step: step.Name, StepKind: step.Kind, Models: models}
	if sender, sent := loop.sentBackBy(ready.ID, step.Name); sent {
		input.SentBackOutcome, input.SentBackSummary = string(sender.Outcome), sender.Summary
	}
	return loop.config.Chooser.Choose(ctx, input)
}

// sentBackBy gives the Run that sent the Task back to the named Step, if a new Run of the Step comes after it.
func (loop *looper) sentBackBy(taskID, stepName string) (run.Run, bool) {
	var taskRuns []run.Run
	for _, other := range loop.memory.runs {
		if other.TaskID == taskID {
			taskRuns = append(taskRuns, other)
		}
	}
	return sentBackBy(loop.config.Settings, taskRuns, stepName)
}

// saveHandles writes the process group of each process that this copy started to the local PID file.
// Tabs need no file, because orka finds them by label.
func (loop *looper) saveHandles(now time.Time) []event.Event {
	pids := make(map[string]int, len(loop.processes))
	for id, handle := range loop.processes {
		if process, isProcess := handle.(*worker.Process); isProcess {
			pids[id] = process.PID()
		}
	}
	if err := worker.SavePIDs(loop.config.ProjectFolder, pids); err != nil {
		return []event.Event{{Time: now, Kind: event.SourceNotWritten, Message: err.Error()}}
	}
	return nil
}

// startWorker moves the Task to In Progress and starts its Worker: an agent in a tab, or a program.
// For a Human Worker or the Merge Queue it starts nothing and returns no Handle.
func (loop *looper) startWorker(ready task.Task, created run.Run, step settings.Step) (worker.Handle, error) {
	if ready.State != task.InProgress {
		if err := loop.taskSource.SetTaskState(ready, task.InProgress, ""); err != nil {
			return nil, err
		}
	}
	if loop.config.Settings.HumanStep(step.Name) || loop.config.Settings.MergeQueueStep(step.Name) {
		return nil, nil
	}
	if loop.config.Settings.IsAgent(created.Worker) {
		return loop.startAgent(ready, created, step)
	}
	return loop.startProgram(created)
}

// startAgent finds or makes the Task Branch, builds the prompt, makes the Run Branch, and opens the agent's tab in a new
// Worktree of the Run Branch. A rebase Run has no Run Branch: its Worktree checks out the Task Branch, which it rebases.
func (loop *looper) startAgent(ready task.Task, created run.Run, step settings.Step) (worker.Handle, error) {
	input, err := loop.agentInput(ready, created, step)
	if err != nil {
		return nil, err
	}
	text, err := loop.config.Prompts.Build(input)
	if err != nil {
		return nil, err
	}
	project, taskBranch, checkout := loop.config.ProjectFolder, input.TaskBranch, input.TaskBranch
	if input.RunBranch != "" {
		if _, err := runbranch.Make(project, created.ID, taskBranch); err != nil {
			return nil, err
		}
		checkout = input.RunBranch
	}
	folder, err := worktree.Add(project, created.ID, checkout)
	if err != nil {
		_ = runbranch.Delete(project, created.ID, taskBranch)
		return nil, err
	}
	tab, err := loop.openAgentTab(created, folder, text)
	if err != nil {
		_ = worktree.Remove(project, created.ID)
		_ = runbranch.Delete(project, created.ID, taskBranch)
		return nil, err
	}
	return tab, nil
}

// agentInput finds or makes the Task Branch, and gives what the prompt of an agent Run needs.
func (loop *looper) agentInput(ready task.Task, created run.Run, step settings.Step) (prompt.Input, error) {
	body, err := loop.taskSource.TaskBody(ready.ID)
	if err != nil {
		return prompt.Input{}, err
	}
	project := loop.config.ProjectFolder
	taskBranch, err := taskbranch.Ensure(project, loop.config.BaseBranch, loop.config.Settings.Source, ready)
	if err != nil {
		return prompt.Input{}, err
	}
	input := prompt.Input{
		Kind: step.Kind, Task: ready, Body: body, Person: created.Person, Orka: loop.config.Orka,
		BaseBranch: loop.config.BaseBranch, TaskBranch: taskBranch,
		Outcomes: outcomeNames(loop.config.Settings.StepOutcomes(step.Name)), PullRequestStep: loop.config.Settings.HasStepKind(prompt.PullRequest),
		EarlierRuns: len(run.EarlierRuns(slices.Collect(maps.Values(loop.memory.runs)), created)) > 0,
	}
	_, input.SentBack = loop.sentBackBy(ready.ID, step.Name)
	if step.Kind == prompt.Rebase {
		input.RebaseOnto = shortRef(taskbranch.BaseRef(project, loop.config.BaseBranch))
	} else if input.RunBranch, err = runbranch.Name(created.ID); err != nil {
		return prompt.Input{}, err
	}
	return input, nil
}

// openAgentTab writes the prompt and opens the agent's tab in the folder.
func (loop *looper) openAgentTab(opened run.Run, folder, text string) (*worker.Tab, error) {
	harnessName := loop.config.Settings.Workers[opened.Worker].Harness
	agent := worker.Agent{ProjectFolder: loop.config.ProjectFolder, Folder: folder, Harness: harnessName, Program: loop.config.Programs[harnessName],
		Orka: loop.config.Orka, Model: opened.Model}
	return agent.Start(opened.ID, text, loop.exits)
}

// continueWaitingRuns gives each Waiting agent Run that this copy holds no tab for a new session in its Worktree, with
// its Questions in the prompt. It finds those Runs once for each copy, so a Run whose new tab closes fails and gets no
// third session. A Run whose Task is blocked waits for a pass that can read the Task.
func (loop *looper) continueWaitingRuns(current map[string]task.Task, runsByTask map[string][]run.Run, blocked map[string]bool, now time.Time) []event.Event {
	if !loop.waitingRunsFound {
		loop.waitingRunsFound = true
		loop.runsToContinue = map[string]bool{}
		for _, id := range sortedRunIDs(runsByTask) {
			waiting := findRun(runsByTask, id)
			if _, held := loop.processes[id]; !held && waiting.State == run.Waiting && loop.agentStep(waiting.Step) {
				loop.runsToContinue[id] = true
			}
		}
	}
	var changes []event.Event
	for _, id := range slices.Sorted(maps.Keys(loop.runsToContinue)) {
		if taskID, _, _, _ := run.ParseID(id); blocked[taskID] {
			continue
		}
		waiting := findRun(runsByTask, id)
		delete(loop.runsToContinue, id)
		if waiting.State == run.Waiting {
			changes = append(changes, loop.continueRun(current, waiting, now)...)
		}
	}
	return changes
}

// continueRun opens a new session for a Waiting agent Run, or fails the Run if the session cannot start.
// A person stops the Run on purpose when they close its Task in the Source.
func (loop *looper) continueRun(current map[string]task.Task, waiting run.Run, now time.Time) []event.Event {
	owner, known := current[waiting.TaskID]
	switch {
	case !known:
		return loop.failOrRemember(waiting.ID, "the Task is not in the Source, so orka starts no new session", now)
	case owner.State != task.InProgress:
		return loop.failOrRemember(waiting.ID, "the Task is "+owner.State.String()+" in the Source, so orka starts no new session", now)
	case !worktree.Exists(loop.config.ProjectFolder, waiting.ID):
		return loop.failOrRemember(waiting.ID, "the Worktree of the Run is gone, so orka cannot start a new session", now)
	}
	tab, err := loop.startAgentAgain(owner, waiting)
	if err != nil {
		worker.RemovePrompt(loop.config.ProjectFolder, waiting.ID)
		return loop.failOrRemember(waiting.ID, "orka could not start a new session: "+err.Error(), now)
	}
	loop.processes[waiting.ID] = tab
	changes := nameTab(tab, waiting.ID, now)
	return append(changes, event.Event{Time: now, Kind: event.RunContinued, Run: waiting})
}

// startAgentAgain opens the tab of a new session for a Waiting agent Run, in the Worktree that the Run already has.
func (loop *looper) startAgentAgain(owner task.Task, waiting run.Run) (*worker.Tab, error) {
	step := loop.config.Settings.Steps[slices.IndexFunc(loop.config.Settings.Steps, func(step settings.Step) bool { return step.Name == waiting.Step })]
	input, err := loop.agentInput(owner, waiting, step)
	if err != nil {
		return nil, err
	}
	input.Questions = pastQuestions(waiting.Questions)
	text, err := loop.config.Prompts.Build(input)
	if err != nil {
		return nil, err
	}
	folder, err := worktree.Path(loop.config.ProjectFolder, waiting.ID)
	if err != nil {
		return nil, err
	}
	return loop.openAgentTab(waiting, folder, text)
}

// pastQuestions copies the Questions of a Run for the prompt, because prompt cannot import run.
func pastQuestions(questions []run.Question) []prompt.PastQuestion {
	past := make([]prompt.PastQuestion, len(questions))
	for index, question := range questions {
		past[index] = prompt.PastQuestion{Text: question.Text, Options: question.Options, Answer: question.Answer}
	}
	return past
}

// agentStep reports whether the Worker of the named Step is an agent. It reads the settings, not a Run Record.
func (loop *looper) agentStep(stepName string) bool {
	stepWorker, _ := loop.config.Settings.StepWorker(stepName)
	return stepWorker.Kind == "agent"
}

// shortRef gives a branch ref as git shows it to a person, such as origin/main for refs/remotes/origin/main.
func shortRef(ref string) string {
	return strings.TrimPrefix(strings.TrimPrefix(ref, "refs/remotes/"), "refs/heads/")
}

// outcomeNames gives the names of the Outcomes as plain text, because prompt cannot import run.
func outcomeNames(outcomes []run.Outcome) []string {
	names := make([]string, len(outcomes))
	for index, outcome := range outcomes {
		names[index] = string(outcome)
	}
	return names
}

// startProgram opens the log file if the settings ask for one, and starts the program.
func (loop *looper) startProgram(created run.Run) (worker.Handle, error) {
	var log *os.File
	if loop.config.Settings.Debug {
		opened, err := worker.OpenLog(loop.config.ProjectFolder, created.ID)
		if err != nil {
			return nil, err
		}
		log = opened
		defer log.Close()
	}
	program := worker.Program{Command: loop.config.Settings.Workers[created.Worker].Command, ProjectFolder: loop.config.ProjectFolder}
	return program.Start(created.ID, log, loop.exits)
}

// rememberStartFailed keeps the Task as it is now, so startRuns does not try it again on each pass.
func (loop *looper) rememberStartFailed(failed task.Task) {
	if loop.memory.startFailed == nil {
		loop.memory.startFailed = map[string]task.Task{}
	}
	loop.memory.startFailed[failed.ID] = failed
}

// processEnded marks the Run Failed if its Worker ended with no report. The pass after it settles the Task.
// For an agent, it keeps the last lines of the tab in the failure, then closes the tab.
func (loop *looper) processEnded(exit worker.Exit, now time.Time) []event.Event {
	failure := exit.Describe()
	if _, isTab := loop.processes[exit.RunID].(*worker.Tab); isTab {
		failure = loop.endTab(exit.RunID, failure)
	}
	delete(loop.processes, exit.RunID)
	changes := loop.failOrRemember(exit.RunID, failure, now)
	return append(changes, loop.saveHandles(now)...)
}

// endTab ends the tab of a Run: it keeps what the tab showed in a local file, closes the tab and deletes the prompt.
// It returns the failure with the path of that file, so the failure can say where to look. finishRunBranches deals
// with the Worktree on a later pass, when the Run has ended.
func (loop *looper) endTab(id, failure string) string {
	tab, isTab := loop.processes[id].(*worker.Tab)
	if !isTab {
		return failure
	}
	captured := worker.Capture(tab.Block())
	tab.Stop()
	delete(loop.processes, id)
	delete(loop.personJoins, id)
	worker.RemovePrompt(loop.config.ProjectFolder, id)
	if strings.TrimSpace(captured) == "" {
		return failure
	}
	capturePath, err := worker.SaveCapture(loop.config.ProjectFolder, id, captured)
	if err != nil {
		return failure
	}
	return failure + ". The last lines of the tab are in " + capturePath
}

// failOrRemember marks the Run Failed, or keeps the failure to write it on a later pass if the write fails now.
func (loop *looper) failOrRemember(id, failure string, now time.Time) []event.Event {
	changes, err := loop.failRun(id, failure, now)
	// A Run Record that is gone can never be written, so orka does not try it again.
	if err != nil && !errors.Is(err, source.ErrRunGone) {
		if loop.unwrittenFailures == nil {
			loop.unwrittenFailures = map[string]string{}
		}
		loop.unwrittenFailures[id] = failure
	}
	return changes
}

// writeUnwrittenFailures tries again each failure that orka could not write before.
func (loop *looper) writeUnwrittenFailures(now time.Time) []event.Event {
	var changes []event.Event
	for _, id := range slices.Sorted(maps.Keys(loop.unwrittenFailures)) {
		failure := loop.unwrittenFailures[id]
		delete(loop.unwrittenFailures, id)
		changes = append(changes, loop.failOrRemember(id, failure, now)...)
	}
	return changes
}

// failRunsWithNoWorker fails each open Run whose process or tab this copy does not hold, such as a Run whose Run Record
// GitHub made although orka got no reply. Only one copy runs for a Source (ADR 0006), so no other copy holds it.
// A human Run or a Merge Queue Run never has a process or tab, so it stays open.
func (loop *looper) failRunsWithNoWorker(runsByTask map[string][]run.Run, now time.Time) []event.Event {
	var changes []event.Event
	for _, id := range sortedRunIDs(runsByTask) {
		checked := findRun(runsByTask, id)
		_, held := loop.processes[id]
		_, retried := loop.unwrittenFailures[id]
		if held || retried || loop.runsToContinue[id] || checked.State.Ended() || loop.config.Settings.HumanStep(checked.Step) || loop.config.Settings.MergeQueueStep(checked.Step) {
			continue
		}
		changes = append(changes, loop.failOrRemember(id, "orka has no process or tab for this Run", now)...)
	}
	return changes
}

// sortedRunIDs gives the ID of every Run, in order.
func sortedRunIDs(runsByTask map[string][]run.Run) []string {
	var ids []string
	for _, runs := range runsByTask {
		for _, each := range runs {
			ids = append(ids, each.ID)
		}
	}
	slices.Sort(ids)
	return ids
}

// findRun gives the Run with the ID.
func findRun(runsByTask map[string][]run.Run, id string) run.Run {
	taskID, _, _, _ := run.ParseID(id)
	for _, each := range runsByTask[taskID] {
		if each.ID == id {
			return each
		}
	}
	return run.Run{}
}

// closeEndedTabs closes the tab of each agent Run that has ended, such as after its report.
// It also ends an agent Run with no person that has worked longer than MaxAloneTime.
func (loop *looper) closeEndedTabs(runsByTask map[string][]run.Run, now time.Time) []event.Event {
	var changes []event.Event
	for _, runs := range runsByTask {
		for _, checked := range runs {
			if _, isTab := loop.processes[checked.ID].(*worker.Tab); !isTab {
				continue
			}
			switch {
			case checked.State.Ended():
				loop.endTab(checked.ID, "")
			case !loop.personJoins[checked.ID] && now.Sub(checked.Started) > MaxAloneTime:
				failure := loop.endTab(checked.ID, fmt.Sprintf("the agent worked alone for %s and gave no report", MaxAloneTime))
				changes = append(changes, loop.failOrRemember(checked.ID, failure, now)...)
			}
		}
	}
	return changes
}

// stopStaleRuns stops each open Run of an In Progress Task that no longer counts, such as a Run of a Step after the
// Step that a Run sent the Task back to (ADR 0012). It marks the Run Failed in runsByTask too, so the rest of the pass
// sees it as ended.
func (loop *looper) stopStaleRuns(current map[string]task.Task, runsByTask map[string][]run.Run, blocked map[string]bool, now time.Time) []event.Event {
	var changes []event.Event
	for _, id := range sortedTaskIDs(current) {
		if blocked[id] || current[id].State != task.InProgress {
			continue
		}
		runs := runsByTask[id]
		progress := readFlow(loop.config.Settings, runs)
		failure := staleFailure(loop.config.Settings, runs)
		for index, checked := range runs {
			if checked.State.Ended() || !loop.hasStep(checked.Step) || progress.counted[checked.Step] == checked.ID {
				continue
			}
			changes = append(changes, loop.stopRun(checked.ID, failure, now)...)
			runs[index].State, runs[index].Failure, runs[index].Ended = run.Failed, failure, now
		}
	}
	return changes
}

// hasStep reports whether the settings have a Step with the name. A Run of a Step that the settings no longer name is
// not stale, so orka leaves it alone.
func (loop *looper) hasStep(stepName string) bool {
	return slices.ContainsFunc(loop.config.Settings.Steps, func(step settings.Step) bool { return step.Name == stepName })
}

// staleFailure gives the failure of a stopped Run: it names the latest Run that sent the Task back, if there is one.
func staleFailure(loaded settings.Settings, runs []run.Run) string {
	var sender run.Run
	target := ""
	for _, candidate := range runs {
		if stepName, isBack := loaded.BackToTarget(candidate.Step, candidate.Outcome); isBack && candidate.State == run.Done && candidate.Ended.After(sender.Ended) {
			sender, target = candidate, stepName
		}
	}
	if target == "" {
		return "orka stopped the Run: it belongs to an earlier time through the Steps"
	}
	return fmt.Sprintf("orka stopped the Run: Run %s sent the Task back to %s", sender.ID, target)
}

// stopRun ends the tab or process of a Run, if this copy holds one, and marks the Run Failed with the failure.
func (loop *looper) stopRun(id, failure string, now time.Time) []event.Event {
	handle, held := loop.processes[id]
	if _, isTab := handle.(*worker.Tab); isTab {
		return loop.failOrRemember(id, loop.endTab(id, failure), now)
	}
	if !held {
		return loop.failOrRemember(id, failure, now)
	}
	handle.Stop()
	delete(loop.processes, id)
	changes := loop.failOrRemember(id, failure, now)
	return append(changes, loop.saveHandles(now)...)
}

// failRun marks an open Run with no Outcome as Failed, and returns its RunEnded Event.
// It writes nothing if a report or another writer ended the Run first.
func (loop *looper) failRun(id, failure string, now time.Time) ([]event.Event, error) {
	return loop.failRunWith(id, func(run.Run) (string, error) { return failure, nil }, now)
}

// failUnlessWaiting marks the Run Failed when orka stops, unless it is a Waiting agent Run, which the next start continues.
// The check is inside UpdateRun, so a Run that an answer makes Running as orka stops is failed.
func (loop *looper) failUnlessWaiting(id string, now time.Time) []event.Event {
	changes, _ := loop.failRunWith(id, func(stopped run.Run) (string, error) {
		if stopped.State == run.Waiting && loop.agentStep(stopped.Step) {
			return "", errLeftOpen
		}
		return stopFailure(stopped.State), nil
	}, now)
	return changes
}

// runningStopFailure is the failure of a Running Run that orka stopped.
const runningStopFailure = "orka stopped while the Run was running"

// stopFailure gives the failure of a Run that orka stopped and cannot start again, by the state of the Run.
func stopFailure(state run.State) string {
	if state == run.Waiting {
		return "orka stopped while the Run waited for an answer, and only an agent Run can start again"
	}
	return runningStopFailure
}

// failRunWith marks an open Run with no Outcome as Failed, with the failure that failureOf gives for the Run as it is
// in the Source. It writes nothing if failureOf gives errLeftOpen, or if a report or another writer ended the Run first.
func (loop *looper) failRunWith(id string, failureOf func(run.Run) (string, error), now time.Time) ([]event.Event, error) {
	var failed run.Run
	err := loop.taskSource.UpdateRun(id, func(changed *run.Run) error {
		if changed.State.Ended() || changed.Outcome != "" {
			return errAlreadyEnded
		}
		failure, err := failureOf(*changed)
		if err != nil {
			return err
		}
		changed.State, changed.Failure, changed.Ended = run.Failed, failure, now
		failed = *changed
		return nil
	})
	switch {
	case errors.Is(err, errAlreadyEnded), errors.Is(err, errLeftOpen):
		return nil, nil
	case err != nil:
		return []event.Event{{Time: now, Kind: event.SourceNotWritten, Message: fmt.Sprintf("cannot mark Run %s Failed: %v", id, err)}}, err
	}
	if known, ok := loop.memory.runs[id]; ok {
		known.State = run.Failed
		loop.memory.runs[id] = known
	}
	return []event.Event{{Time: now, Kind: event.RunEnded, Run: failed}}, nil
}

// endRunsOfAnEarlierCopy ends each Run that an earlier copy of orka left open, once it can read what it needs.
// A Run with no PID in the local PID file and no tab never started, so its Task goes back to Ready.
// Any other Run's process group or tab is ended, and the Run is Failed. A human Run goes on without orka, so it stays open.
// A Waiting agent Run loses its tab, but stays open for continueWaitingRuns.
// A Merge Queue Run stays open too, so the Merge Queue takes it again.
func (loop *looper) endRunsOfAnEarlierCopy(now time.Time) []event.Event {
	runs, _, runsErr := loop.taskSource.ListRuns()
	tasks, _, tasksErr := loop.taskSource.ListTasks()
	pids, pidsErr := worker.LoadPIDs(loop.config.ProjectFolder)
	tabs, tabsErr := loop.findTabs()
	if err := errors.Join(runsErr, tasksErr, pidsErr, tabsErr); err != nil {
		if err.Error() == loop.earlierCopyError {
			return nil
		}
		loop.earlierCopyError = err.Error()
		return []event.Event{{Time: now, Kind: event.SourceNotRead, Message: "cannot end the Runs of an earlier copy yet: " + err.Error()}}
	}
	loop.earlierCopyEnded = true
	byID := make(map[string]task.Task, len(tasks))
	for _, listed := range tasks {
		byID[listed.ID] = listed
	}

	var changes []event.Event
	for _, left := range runs {
		block, hasTab := tabs[left.ID]
		if hasTab {
			// The earlier copy's tab of any Run, ended or not, has no further use.
			_ = worker.CloseBlock(block)
		}
		if hasTab || left.State.Ended() {
			worker.RemovePrompt(loop.config.ProjectFolder, left.ID)
		}
		if left.State.Ended() || loop.config.Settings.HumanStep(left.Step) || loop.config.Settings.MergeQueueStep(left.Step) || (left.State == run.Waiting && loop.agentStep(left.Step)) {
			continue
		}
		pid := pids[left.ID]
		if pid == 0 && !hasTab {
			ended, _ := loop.failRun(left.ID, "orka stopped before the process started", now)
			changes = append(changes, ended...)
			if owner, known := byID[left.TaskID]; len(ended) == 1 && ended[0].Kind == event.RunEnded && known && owner.State == task.InProgress {
				changes = append(changes, loop.backToReady(owner, now)...)
			}
			continue
		}
		if pid != 0 {
			worker.KillGroup(pid)
		}
		changes = append(changes, loop.failOrRemember(left.ID, stopFailure(left.State), now)...)
	}
	return append(changes, loop.saveHandles(now)...)
}

// findTabs gives the tabs that orka opened for this project, or none if no Step uses an agent, so a project with no agents needs no Rex.
func (loop *looper) findTabs() (map[string]string, error) {
	if len(loop.config.Settings.AgentKinds()) == 0 {
		return nil, nil
	}
	return worker.FindTabs(loop.config.ProjectFolder)
}

// backToReady moves a Task whose Run never started back to Ready, so the next pass starts a new Run.
func (loop *looper) backToReady(owner task.Task, now time.Time) []event.Event {
	if err := loop.taskSource.SetTaskState(owner, task.Ready, ""); err != nil {
		return []event.Event{{Time: now, Kind: event.SourceNotWritten, Message: err.Error()}}
	}
	return nil
}
