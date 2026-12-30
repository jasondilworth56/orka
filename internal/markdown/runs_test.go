package markdown_test

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/jasondilworth56/orka/internal/markdown"
	"github.com/jasondilworth56/orka/internal/run"
	"github.com/jasondilworth56/orka/internal/safefile"
	"github.com/jasondilworth56/orka/internal/source"
	"github.com/jasondilworth56/orka/internal/task"
	"github.com/jasondilworth56/orka/internal/testproject"
)

var started = time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)

// openSource makes a project with one Task file and opens its Markdown Source.
func openSource(t *testing.T) (*markdown.Source, string) {
	t.Helper()
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\n---\nThe body.\n"})
	markdownSource, err := markdown.Open(project)
	if err != nil {
		t.Fatal(err)
	}
	return markdownSource, project
}

// createRun creates a Running build Run on the Task fix and fails the test on an error.
func createRun(t *testing.T, markdownSource *markdown.Source) run.Run {
	t.Helper()
	created, err := markdownSource.CreateRun(run.Run{TaskID: "fix", Step: "build", Worker: "script", State: run.Running, Started: started})
	if err != nil {
		t.Fatal(err)
	}
	return created
}

// listRuns lists the Runs and fails the test on an error for the whole Source.
func listRuns(t *testing.T, markdownSource *markdown.Source) ([]run.Run, []source.TaskError) {
	t.Helper()
	runs, taskErrors, err := markdownSource.ListRuns()
	if err != nil {
		t.Fatal(err)
	}
	return runs, taskErrors
}

// TestCreatedRunsGetTheNextNumberOfTheirStep proves how Run IDs are given.
func TestCreatedRunsGetTheNextNumberOfTheirStep(t *testing.T) {
	markdownSource, _ := openSource(t)

	first, second := createRun(t, markdownSource), createRun(t, markdownSource)

	if first.ID != "fix/build-1" || second.ID != "fix/build-2" {
		t.Fatalf("IDs = %q, %q", first.ID, second.ID)
	}
}

// TestARunComesBackFromItsRunRecordAsItWasWritten proves that the Run Record holds every field of a Run.
func TestARunComesBackFromItsRunRecordAsItWasWritten(t *testing.T) {
	markdownSource, _ := openSource(t)
	created := createRun(t, markdownSource)
	ended := started.Add(time.Minute)
	err := markdownSource.UpdateRun(created.ID, func(changed *run.Run) error {
		changed.State, changed.Outcome, changed.Ended = run.Done, run.OutcomeDone, ended
		changed.Summary, changed.Links, changed.Failure = "Line one.\nLine two.", []string{"https://example.com/a"}, "no"
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	runs, taskErrors := listRuns(t, markdownSource)

	if len(taskErrors) != 0 || len(runs) != 1 {
		t.Fatalf("runs = %+v, taskErrors = %v", runs, taskErrors)
	}
	got := runs[0]
	if got.ID != "fix/build-1" || got.TaskID != "fix" || got.Step != "build" || got.Worker != "script" ||
		got.State != run.Done || got.Outcome != run.OutcomeDone || !got.Started.Equal(started) || !got.Ended.Equal(ended) ||
		got.Summary != "Line one.\nLine two." || len(got.Links) != 1 || got.Failure != "no" {
		t.Fatalf("run = %+v", got)
	}
}

// TestTextFromAWorkerCannotAddAFieldToTheRunRecord proves that report text is written as data, not as YAML.
func TestTextFromAWorkerCannotAddAFieldToTheRunRecord(t *testing.T) {
	markdownSource, _ := openSource(t)
	created := createRun(t, markdownSource)
	hostile := "x\nversion: 2\nstate: done\n---\nbody"
	if err := markdownSource.UpdateRun(created.ID, func(changed *run.Run) error {
		changed.Links, changed.Summary = []string{hostile}, "---\nversion: 2\n---"
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	runs, taskErrors := listRuns(t, markdownSource)

	if len(taskErrors) != 0 || len(runs) != 1 || runs[0].State != run.Running || runs[0].Links[0] != hostile {
		t.Fatalf("runs = %+v, taskErrors = %v", runs, taskErrors)
	}
}

// TestAFailedChangeWritesNothing proves that UpdateRun leaves the Run Record alone when the check in change fails.
func TestAFailedChangeWritesNothing(t *testing.T) {
	markdownSource, _ := openSource(t)
	created := createRun(t, markdownSource)
	refused := errors.New("refused")

	err := markdownSource.UpdateRun(created.ID, func(changed *run.Run) error {
		changed.State = run.Failed
		return refused
	})

	runs, _ := listRuns(t, markdownSource)
	if !errors.Is(err, refused) || runs[0].State != run.Running {
		t.Fatalf("err = %v, state = %s", err, runs[0].State)
	}
}

// TestUpdatesAtTheSameTimeDoNotLoseAChange proves that the lock lets each writer see the change before it.
func TestUpdatesAtTheSameTimeDoNotLoseAChange(t *testing.T) {
	markdownSource, _ := openSource(t)
	created := createRun(t, markdownSource)

	var writers sync.WaitGroup
	for index := range 20 {
		writers.Go(func() {
			if err := markdownSource.UpdateRun(created.ID, func(changed *run.Run) error {
				changed.Links = append(changed.Links, "https://example.com/"+strconv.Itoa(index))
				return nil
			}); err != nil {
				t.Error(err)
			}
		})
	}
	writers.Wait()

	runs, _ := listRuns(t, markdownSource)
	if len(runs[0].Links) != 20 {
		t.Fatalf("links = %d, want 20", len(runs[0].Links))
	}
}

// TestARunIDThatLeavesTheRunsFolderIsRefused proves that orka report cannot point orka at another file.
func TestARunIDThatLeavesTheRunsFolderIsRefused(t *testing.T) {
	markdownSource, _ := openSource(t)

	err := markdownSource.UpdateRun("../fix/build-1", func(*run.Run) error { return nil })

	if err == nil {
		t.Fatal("UpdateRun accepted a Run ID with ..")
	}
}

// TestARunRecordFromANewerOrkaSaysToUpgrade proves the format version rule of ADR 0041.
func TestARunRecordFromANewerOrkaSaysToUpgrade(t *testing.T) {
	markdownSource, project := openSource(t)
	testproject.WriteRunRecord(t, project, "fix", "build-1.md", "---\nversion: 3\nnew_field: x\n---\n")

	_, taskErrors := listRuns(t, markdownSource)

	if len(taskErrors) != 1 || taskErrors[0].ID != "fix" {
		t.Fatalf("taskErrors = %v", taskErrors)
	}
	testproject.AssertContains(t, taskErrors[0].Error(), ".tasks/.runs/fix/build-1.md", "this Run Record was written by a newer orka (version 3): upgrade orka")
}

// TestARunRecordInAStateThatThisOrkaCannotMoveIsNotRead proves that queued Runs cannot sit open for ever.
func TestARunRecordInAStateThatThisOrkaCannotMoveIsNotRead(t *testing.T) {
	markdownSource, project := openSource(t)
	testproject.WriteRunRecord(t, project, "fix", "build-1.md", "---\nversion: 1\nworker: script\nstate: queued\nstarted: 2026-12-28T10:00:00Z\n---\n")

	_, taskErrors := listRuns(t, markdownSource)

	if len(taskErrors) != 1 || taskErrors[0].ID != "fix" {
		t.Fatalf("taskErrors = %v", taskErrors)
	}
}

// TestAnyOtherFileInARunsFolderIsATaskErrorForItsTask proves that orka blocks a Task whose Runs it cannot be sure of.
func TestAnyOtherFileInARunsFolderIsATaskErrorForItsTask(t *testing.T) {
	markdownSource, project := openSource(t)
	testproject.WriteRunRecord(t, project, "fix", "build-01.md", "x")

	_, taskErrors := listRuns(t, markdownSource)

	if len(taskErrors) != 1 || taskErrors[0].ID != "fix" {
		t.Fatalf("taskErrors = %v", taskErrors)
	}
}

// TestARunRecordThatCannotBeReadStillHoldsItsNumber proves that CreateRun counts files, not the Runs that it read.
func TestARunRecordThatCannotBeReadStillHoldsItsNumber(t *testing.T) {
	markdownSource, project := openSource(t)
	testproject.WriteRunRecord(t, project, "fix", "build-3.md", "not a record")

	created := createRun(t, markdownSource)

	if created.ID != "fix/build-4" {
		t.Fatalf("ID = %q", created.ID)
	}
}

// TestAProjectWithNoRunsFolderHasNoRuns proves that a new project needs no .runs folder.
func TestAProjectWithNoRunsFolderHasNoRuns(t *testing.T) {
	markdownSource, _ := openSource(t)

	runs, taskErrors := listRuns(t, markdownSource)

	if len(runs) != 0 || len(taskErrors) != 0 {
		t.Fatalf("runs = %+v, taskErrors = %v", runs, taskErrors)
	}
}

// TestARunsFolderThatIsASymlinkIsRefused proves that a pushed symlink cannot move where orka writes Run Records.
func TestARunsFolderThatIsASymlinkIsRefused(t *testing.T) {
	markdownSource, project := openSource(t)
	if err := os.Mkdir(filepath.Join(project, "elsewhere"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../elsewhere", filepath.Join(project, ".tasks", ".runs")); err != nil {
		t.Fatal(err)
	}

	_, err := markdownSource.CreateRun(run.Run{TaskID: "fix", Step: "build", Worker: "script", State: run.Running, Started: started})

	if err == nil {
		t.Fatal("CreateRun wrote through a symlink")
	}
}

// TestSettingATaskStateChangesOnlyTheStateInTheTaskFile proves that the title, the body and the rest stay.
func TestSettingATaskStateChangesOnlyTheStateInTheTaskFile(t *testing.T) {
	markdownSource, project := openSource(t)
	tasks, _ := listTasks(t, project)

	if err := markdownSource.SetTaskState(tasks[0], task.NotDone, "failed"); err != nil {
		t.Fatal(err)
	}

	content, err := os.ReadFile(filepath.Join(project, ".tasks", "fix.md"))
	if err != nil || string(content) != "---\ntitle: Fix\nstate: not done\nreason: failed\n---\nThe body.\n" {
		t.Fatalf("Task file = %q, %v", content, err)
	}
}

// TestSettingATaskStateKeepsTheModeOfTheTaskFile proves that a private Task file stays private after orka changes it.
func TestSettingATaskStateKeepsTheModeOfTheTaskFile(t *testing.T) {
	markdownSource, project := openSource(t)
	taskPath := filepath.Join(project, ".tasks", "fix.md")
	if err := os.Chmod(taskPath, 0o600); err != nil {
		t.Fatal(err)
	}
	tasks, _ := listTasks(t, project)

	if err := markdownSource.SetTaskState(tasks[0], task.InProgress, ""); err != nil {
		t.Fatal(err)
	}

	info, err := os.Stat(taskPath)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("Task file = %v, %v", info, err)
	}
}

// TestATaskThatChangedAfterTheListIsNotWritten proves that orka does not write over an edit that a person saved during a pass.
func TestATaskThatChangedAfterTheListIsNotWritten(t *testing.T) {
	markdownSource, project := openSource(t)
	tasks, _ := listTasks(t, project)
	testproject.WriteTask(t, project, "fix.md", "---\ntitle: Fix\nstate: not done\nreason: punted\n---\nThe body.\n")

	err := markdownSource.SetTaskState(tasks[0], task.InProgress, "")

	if !errors.Is(err, safefile.ErrChanged) || !strings.Contains(readTask(t, project), "punted") {
		t.Fatalf("err = %v, Task file = %q", err, readTask(t, project))
	}
}

// TestAPidInAPushedRunRecordMakesItUnreadable proves that a Run Record cannot carry a process for orka to signal.
func TestAPidInAPushedRunRecordMakesItUnreadable(t *testing.T) {
	markdownSource, project := openSource(t)
	testproject.WriteRunRecord(t, project, "fix", "build-1.md", "---\nversion: 1\nworker: script\nstate: running\nstarted: 2026-12-28T10:00:00Z\npid: 4294967297\n---\n")

	runs, taskErrors := listRuns(t, markdownSource)

	if len(runs) != 0 || len(taskErrors) != 1 {
		t.Fatalf("runs = %+v, taskErrors = %v", runs, taskErrors)
	}
}

// readTask returns the content of the Task file fix.
func readTask(t *testing.T, project string) string {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(project, ".tasks", "fix.md"))
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}

// TestALockThatAnotherProcessHoldsGivesAnErrorNotAHang proves that a flock from another local user cannot stop orka for ever.
func TestALockThatAnotherProcessHoldsGivesAnErrorNotAHang(t *testing.T) {
	markdownSource, project := openSource(t)
	created := createRun(t, markdownSource)
	folder, err := os.Open(filepath.Join(project, ".tasks", ".runs", "fix"))
	if err != nil {
		t.Fatal(err)
	}
	defer folder.Close()
	if err := syscall.Flock(int(folder.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}

	began := time.Now()
	err = markdownSource.UpdateRun(created.ID, func(*run.Run) error { return nil })

	if err == nil || !strings.Contains(err.Error(), "cannot lock") || time.Since(began) > 15*time.Second {
		t.Fatalf("err = %v after %v", err, time.Since(began))
	}
}

// TestQuestionsComeBackFromTheRunRecordAsTheyWereWritten proves that the Run Record holds each Question and its answer.
func TestQuestionsComeBackFromTheRunRecordAsTheyWereWritten(t *testing.T) {
	markdownSource, _ := openSource(t)
	created := createRun(t, markdownSource)
	asked, answered := started.Add(time.Minute), started.Add(2*time.Minute)
	questions := []run.Question{
		{Text: "Which database?", Options: []string{"postgres", "sqlite"}, Asked: asked, Answer: "sqlite", Answered: answered},
		{Text: "Which port?", Asked: answered},
	}
	if err := markdownSource.UpdateRun(created.ID, func(changed *run.Run) error {
		changed.State, changed.Questions = run.Waiting, questions
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	runs, taskErrors := listRuns(t, markdownSource)

	if len(taskErrors) != 0 || len(runs) != 1 || runs[0].State != run.Waiting || len(runs[0].Questions) != 2 {
		t.Fatalf("runs = %+v, taskErrors = %v", runs, taskErrors)
	}
	first := runs[0].Questions[0]
	if first.Text != "Which database?" || len(first.Options) != 2 || first.Answer != "sqlite" || !first.Answered.Equal(answered) || !runs[0].HasOpenQuestion() {
		t.Fatalf("questions = %+v", runs[0].Questions)
	}
}

// TestARunRecordWhoseStateAndQuestionsDisagreeIsNotRead proves that no Run can be stuck where no command moves it.
func TestARunRecordWhoseStateAndQuestionsDisagreeIsNotRead(t *testing.T) {
	head := "---\nversion: 1\nworker: claude\nstarted: 2026-12-28T10:00:00Z\n"
	open := "questions:\n  - text: Which?\n    asked: 2026-12-28T10:01:00Z\n"
	for name, record := range map[string]string{
		"running with an open Question":    head + "state: running\n" + open + "---\n",
		"an open Question before the last": head + "state: waiting\n" + open + "  - text: Next?\n    asked: 2026-12-28T10:03:00Z\n---\n",
	} {
		markdownSource, project := openSource(t)
		testproject.WriteRunRecord(t, project, "fix", "build-1.md", record)

		if runs, taskErrors := listRuns(t, markdownSource); len(runs) != 0 || len(taskErrors) != 1 {
			t.Errorf("%s: runs = %+v, taskErrors = %v", name, runs, taskErrors)
		}
	}
}

// TestARunRecordThatWouldBeTooLargeIsNotWritten proves that a write cannot make a Run Record that orka can no longer read.
func TestARunRecordThatWouldBeTooLargeIsNotWritten(t *testing.T) {
	markdownSource, _ := openSource(t)
	created := createRun(t, markdownSource)

	err := markdownSource.UpdateRun(created.ID, func(changed *run.Run) error {
		changed.Summary = strings.Repeat("x", 1<<20)
		return nil
	})

	runs, _ := listRuns(t, markdownSource)
	if err == nil || !strings.Contains(err.Error(), "the maximum is 1048576") || runs[0].Summary != "" {
		t.Fatalf("err = %v, summary length = %d", err, len(runs[0].Summary))
	}
}

// TestTaskBodyGivesTheTextAfterTheFrontmatter proves what an agent gets as the Task.
func TestTaskBodyGivesTheTextAfterTheFrontmatter(t *testing.T) {
	markdownSource, _ := openSource(t)

	body, err := markdownSource.TaskBody("fix")

	if err != nil || body != "The body.\n" {
		t.Fatalf("TaskBody = %q, %v", body, err)
	}
	if _, err := markdownSource.TaskBody("../fix"); err == nil {
		t.Fatal("TaskBody accepted a path")
	}
}
