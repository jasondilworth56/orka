// Package event holds the Events that the loop sends. They are plain data, so any screen can draw them.
package event

import (
	"time"

	"github.com/jasondilworth56/orka/internal/run"
	"github.com/jasondilworth56/orka/internal/task"
)

// Kind says what changed.
type Kind string

const (
	TaskFound     Kind = "task found"
	TaskChanged   Kind = "task changed"
	TaskGone      Kind = "task gone"
	TaskNotRead   Kind = "task not read"
	SourceNotRead Kind = "source not read"

	// RunFound is for each open Run that the first pass reads, so a screen can show Runs that an earlier copy started.
	RunFound Kind = "run found"
	// RunKnown is for each ended Run that the first pass reads, so a screen can show the history of a Task.
	RunKnown   Kind = "run known"
	RunStarted Kind = "run started"
	// RunContinued is for a Waiting agent Run that orka gave a new session at start-up, because the earlier copy closed its tab.
	RunContinued Kind = "run continued"
	RunEnded     Kind = "run ended"
	// StepSkipped is for a Step that orka did not run for a Task, because the Task lacks the label that the Step needs.
	// Its Run is the Done Run with the Outcome skipped.
	StepSkipped      Kind = "step skipped"
	RunRecordNotRead Kind = "run record not read"
	SourceNotWritten Kind = "source not written"
	// TaskHasNoRun is for an In Progress Task that has no Run, so nothing will move it.
	TaskHasNoRun Kind = "task has no run"
	// WorktreeKept is for the Worktree of an ended Run that orka could not remove, such as one with changes that are not committed.
	// The next agent Run of its Task cannot start until a person deals with it.
	WorktreeKept Kind = "worktree kept"
	// JoinFailed is for a Done Run whose commits orka could not put on the Task Branch. Its Task waits until a person deals with it.
	JoinFailed Kind = "join failed"
	// TaskBranchNotPushed is for a Task Branch that orka joined a Run onto or rebased, but could not push to origin.
	TaskBranchNotPushed Kind = "task branch not pushed"
	// RebaseFailed is for a Task Branch that orka could not rebase on the Base Branch, and that no rebase Run can take.
	// Its Task waits until a person deals with it.
	RebaseFailed Kind = "rebase failed"
	// WaitingChanged is for a Task whose Waiting Label changed. Its Message is the reason, or empty when the mark went.
	WaitingChanged Kind = "waiting changed"

	// BranchKept is for a Run Branch or Task Branch that nothing needs any more, but that orka did not delete,
	// such as one with commits that are not joined. A person decides what to do with it.
	BranchKept Kind = "branch kept"
	// FetchFailed is for a fetch of the Base Branch that failed. orka then checks the Task Branches against the refs that git has.
	FetchFailed Kind = "fetch failed"

	// Routing says at start-up whether Routing is on, in its Message.
	Routing Kind = "routing"
	// ModelNotChosen is for an agent Run that the Model Chooser could not pick a model for. The Run starts with the default model.
	ModelNotChosen Kind = "model not chosen"
	// TabNotNamed is for an agent Run whose Rex tab orka could not name. The Run goes on, and the tab keeps its default name.
	TabNotNamed Kind = "tab not named"
	// SecretsInGit warns at start-up that git can see secrets.yaml.
	SecretsInGit Kind = "secrets in git"
	// DrainStarted is for the moment that the person starts a drain. From then, orka starts no Run.
	DrainStarted Kind = "drain started"

	QuestionAsked    Kind = "question asked"
	QuestionAnswered Kind = "question answered"
)

// Event is a report from the loop that something changed.
type Event struct {
	Time time.Time
	Kind Kind
	// Task is the Task that changed, for the Task Kinds.
	Task task.Task
	// Run is the Run that started or ended, or that a Question belongs to.
	Run run.Run
	// Question is the Question that was asked or answered, for QuestionAsked and QuestionAnswered.
	Question run.Question
	// Ref is the place in the Source that the Message is about, such as a file path or a Task ID.
	Ref string
	// Message is the reason for the Kinds that report a problem.
	Message string
}
