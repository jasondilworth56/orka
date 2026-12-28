package loop_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jasondilworth56/orka/internal/event"
	"github.com/jasondilworth56/orka/internal/loop"
	"github.com/jasondilworth56/orka/internal/markdown"
	"github.com/jasondilworth56/orka/internal/settings"
	"github.com/jasondilworth56/orka/internal/testproject"
)

const testInterval = 20 * time.Millisecond

// running starts the loop on a real Markdown Source and returns its Events. The loop stops when the test ends.
func running(t *testing.T, project string) <-chan event.Event {
	t.Helper()
	markdownSource, err := markdown.Open(project)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	events := make(chan event.Event)
	done := make(chan struct{})
	go func() {
		defer close(done)
		loop.Run(ctx, markdownSource, loop.Config{Settings: settings.Settings{Interval: testInterval}, ProjectFolder: project}, events)
	}()
	t.Cleanup(func() {
		cancel()
		for range events {
		}
		<-done
	})
	return events
}

// next waits for the next Event, and fails the test if none comes within a second.
func next(t *testing.T, events <-chan event.Event) event.Event {
	t.Helper()
	select {
	case received := <-events:
		return received
	case <-time.After(time.Second):
		t.Fatal("no Event within a second")
	}
	return event.Event{}
}

// assertQuiet fails the test if an Event comes within five intervals.
func assertQuiet(t *testing.T, events <-chan event.Event) {
	t.Helper()
	select {
	case received := <-events:
		t.Fatalf("unexpected Event %+v", received)
	case <-time.After(5 * testInterval):
	}
}

// TestTheFirstPassSendsTaskFoundForEachTask proves that orka shows every Task when it starts.
func TestTheFirstPassSendsTaskFoundForEachTask(t *testing.T) {
	events := running(t, testproject.WithTasks(t, map[string]string{"a.md": "---\ntitle: A\n---\n", "b.md": "---\ntitle: B\n---\n"}))

	first, second := next(t, events), next(t, events)

	if first.Kind != event.TaskFound || first.Task.ID != "a" || second.Kind != event.TaskFound || second.Task.ID != "b" {
		t.Fatalf("Events = %+v, %+v", first, second)
	}
}

// TestATaskThatDoesNotChangeSendsNoMoreEvents proves that later passes send only changes.
func TestATaskThatDoesNotChangeSendsNoMoreEvents(t *testing.T) {
	events := running(t, testproject.WithTasks(t, map[string]string{"a.md": "---\ntitle: A\n---\n"}))
	next(t, events)

	assertQuiet(t, events)
}

// TestANewStateSendsTaskChanged proves that a person sees a Task move to another Task State.
func TestANewStateSendsTaskChanged(t *testing.T) {
	project := testproject.WithTasks(t, map[string]string{"a.md": "---\ntitle: A\n---\n"})
	events := running(t, project)
	next(t, events)

	testproject.WriteTask(t, project, "a.md", "---\ntitle: A\nstate: done\n---\n")

	if changed := next(t, events); changed.Kind != event.TaskChanged || changed.Task.State != "done" {
		t.Fatalf("Event = %+v", changed)
	}
}

// TestANewTitleSendsTaskChanged proves that a renamed Task is shown again.
func TestANewTitleSendsTaskChanged(t *testing.T) {
	project := testproject.WithTasks(t, map[string]string{"a.md": "---\ntitle: A\n---\n"})
	events := running(t, project)
	next(t, events)

	testproject.WriteTask(t, project, "a.md", "---\ntitle: Better A\n---\n")

	if changed := next(t, events); changed.Kind != event.TaskChanged || changed.Task.Title != "Better A" {
		t.Fatalf("Event = %+v", changed)
	}
}

// TestANewBodyAloneSendsNoEvent proves that only the title and the Task State are shown as changes.
func TestANewBodyAloneSendsNoEvent(t *testing.T) {
	project := testproject.WithTasks(t, map[string]string{"a.md": "---\ntitle: A\n---\nOld\n"})
	events := running(t, project)
	next(t, events)

	testproject.WriteTask(t, project, "a.md", "---\ntitle: A\n---\nNew\n")

	assertQuiet(t, events)
}

// TestADeletedTaskFileSendsTaskGone proves that a person sees a Task leave the Source.
func TestADeletedTaskFileSendsTaskGone(t *testing.T) {
	project := testproject.WithTasks(t, map[string]string{"a.md": "---\ntitle: A\n---\n"})
	events := running(t, project)
	next(t, events)

	if err := os.Remove(filepath.Join(project, ".tasks", "a.md")); err != nil {
		t.Fatal(err)
	}

	if gone := next(t, events); gone.Kind != event.TaskGone || gone.Task.ID != "a" {
		t.Fatalf("Event = %+v", gone)
	}
}

// TestABrokenTaskFileKeepsItsTaskAndSendsTaskFileNotRead proves that a half-written file is not a deleted Task.
func TestABrokenTaskFileKeepsItsTaskAndSendsTaskFileNotRead(t *testing.T) {
	project := testproject.WithTasks(t, map[string]string{"a.md": "---\ntitle: A\nstate: done\n---\n"})
	events := running(t, project)
	next(t, events)

	testproject.WriteTask(t, project, "a.md", "")
	notRead := next(t, events)
	testproject.WriteTask(t, project, "a.md", "---\ntitle: A\nstate: done\n---\n")

	if notRead.Kind != event.TaskFileNotRead || notRead.Ref != ".tasks/a.md" || notRead.Message == "" {
		t.Fatalf("Event = %+v", notRead)
	}
	assertQuiet(t, events)
}

// TestTheSameBrokenFileIsReportedOnce proves that a bad file does not repeat its Event on every pass.
func TestTheSameBrokenFileIsReportedOnce(t *testing.T) {
	events := running(t, testproject.WithTasks(t, map[string]string{"a.md": "no frontmatter\n"}))
	next(t, events)

	assertQuiet(t, events)
}

// TestADifferentErrorInTheSameFileIsReportedAgain proves that a person sees each new problem.
func TestADifferentErrorInTheSameFileIsReportedAgain(t *testing.T) {
	project := testproject.WithTasks(t, map[string]string{"a.md": "no frontmatter\n"})
	events := running(t, project)
	next(t, events)

	testproject.WriteTask(t, project, "a.md", "---\nstat: done\n---\n")

	if again := next(t, events); again.Kind != event.TaskFileNotRead {
		t.Fatalf("Event = %+v", again)
	}
}

// TestALostTasksFolderSendsSourceNotReadAndKeepsTheTasks proves that a deleted folder does not look like deleted Tasks.
func TestALostTasksFolderSendsSourceNotReadAndKeepsTheTasks(t *testing.T) {
	project := testproject.WithTasks(t, map[string]string{"a.md": "---\ntitle: A\n---\n"})
	events := running(t, project)
	next(t, events)
	tasksFolder := filepath.Join(project, ".tasks")
	if err := os.Rename(tasksFolder, tasksFolder+"-away"); err != nil {
		t.Fatal(err)
	}

	notRead := next(t, events)
	if err := os.Rename(tasksFolder+"-away", tasksFolder); err != nil {
		t.Fatal(err)
	}

	if notRead.Kind != event.SourceNotRead || notRead.Message == "" {
		t.Fatalf("Event = %+v", notRead)
	}
	assertQuiet(t, events)
}

// TestRunClosesTheChannelWhenTheContextEnds proves that the printer knows when to stop.
func TestRunClosesTheChannelWhenTheContextEnds(t *testing.T) {
	markdownSource, err := markdown.Open(testproject.WithTasks(t, map[string]string{"a.md": "---\n---\n"}))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	events := make(chan event.Event)
	go loop.Run(ctx, markdownSource, loop.Config{Settings: settings.Settings{Interval: testInterval}}, events)

	// Nobody reads the TaskFound Event, so the loop must stop while it waits to send.
	cancel()

	select {
	case _, open := <-events:
		if open {
			// The send and the cancel can race. One Event is allowed, then the channel must close.
			if _, open = <-events; open {
				t.Fatal("the channel is still open")
			}
		}
	case <-time.After(time.Second):
		t.Fatal("the channel did not close within a second")
	}
}
