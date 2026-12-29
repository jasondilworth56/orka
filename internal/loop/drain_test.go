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

// drainingWith starts the loop with a Drain channel on a Markdown Source. The test closes drain to start the drain.
// The channel finished gets what Run returns, after the Events close.
func drainingWith(t *testing.T, project string, loaded settings.Settings) (<-chan event.Event, chan struct{}, <-chan bool) {
	t.Helper()
	markdownSource, err := markdown.Open(project)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	drain := make(chan struct{})
	events := make(chan event.Event)
	finished := make(chan bool, 1)
	config := loop.Config{Settings: loaded, ProjectFolder: project, Drain: drain}
	go func() { finished <- loop.Run(ctx, markdownSource, config, events) }()
	t.Cleanup(func() {
		cancel()
		for range events {
		}
	})
	return events, drain, finished
}

// releasedProgram gives settings with one program Step that runs until the release file exists, and the path of that file.
func releasedProgram(t *testing.T) (settings.Settings, string) {
	t.Helper()
	release := filepath.Join(t.TempDir(), "release")
	return withStep("until [ -f " + release + " ]; do sleep 0.05; done"), release
}

// assertStillRunning fails the test if the Events close within ten intervals, which means that the loop stopped.
func assertStillRunning(t *testing.T, events <-chan event.Event) {
	t.Helper()
	deadline := time.After(10 * testInterval)
	for {
		select {
		case _, open := <-events:
			if !open {
				t.Fatal("the loop stopped while an agent or program Run was open")
			}
		case <-deadline:
			return
		}
	}
}

// waitForClose fails the test if the Events do not close within ten seconds, which means that the loop did not exit.
func waitForClose(t *testing.T, events <-chan event.Event) {
	t.Helper()
	deadline := time.After(10 * time.Second)
	for {
		select {
		case _, open := <-events:
			if !open {
				return
			}
		case <-deadline:
			t.Fatal("the loop did not exit within ten seconds of its last open Run ending")
		}
	}
}

// TestNoRunStartsOnceTheDrainHasStarted proves that a Task that appears during a drain gets no Run.
func TestNoRunStartsOnceTheDrainHasStarted(t *testing.T) {
	project := testproject.WithTasks(t, map[string]string{"first.md": "---\n---\n"})
	loaded, _ := releasedProgram(t)
	events, drain, _ := drainingWith(t, project, loaded)
	waitFor(t, events, event.RunStarted, anyEvent)
	close(drain)
	waitFor(t, events, event.DrainStarted, anyEvent)
	testproject.WriteTask(t, project, "second.md", "---\n---\n")

	for _, received := range collectFor(events, 20*testInterval) {
		if received.Kind == event.RunStarted {
			t.Fatalf("a Run started during the drain: %+v", received.Run)
		}
	}
}

// TestTheLoopExitsWhenTheLastOpenProgramRunEnds proves that a drain waits for an open program Run and then returns.
func TestTheLoopExitsWhenTheLastOpenProgramRunEnds(t *testing.T) {
	project := testproject.WithTasks(t, map[string]string{"first.md": "---\n---\n"})
	loaded, release := releasedProgram(t)
	events, drain, finished := drainingWith(t, project, loaded)
	waitFor(t, events, event.RunStarted, anyEvent)
	close(drain)
	waitFor(t, events, event.DrainStarted, anyEvent)
	assertStillRunning(t, events)

	if err := os.WriteFile(release, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	waitForClose(t, events)
	if !<-finished {
		t.Fatal("Run returned false, so the loop says that it did not drain")
	}
}

// TestAHumanRunDoesNotKeepADrainOpen proves that a drain ends while a human Run still waits for a person.
func TestAHumanRunDoesNotKeepADrainOpen(t *testing.T) {
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix\n---\n"})
	events, drain, finished := drainingWith(t, project, withHumanStep())
	waitFor(t, events, event.RunStarted, anyEvent)
	close(drain)

	waitForClose(t, events)
	if !<-finished {
		t.Fatal("Run returned false, so the loop says that it did not drain")
	}
}
