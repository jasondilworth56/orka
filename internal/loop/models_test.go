package loop_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jasondilworth56/orka/internal/event"
	"github.com/jasondilworth56/orka/internal/loop"
	"github.com/jasondilworth56/orka/internal/markdown"
	"github.com/jasondilworth56/orka/internal/modelchooser"
	"github.com/jasondilworth56/orka/internal/testproject"
	"github.com/jasondilworth56/orka/internal/testtools/fakeopenrouter"
)

// argsScript makes the fake claude write its arguments to args.seen in the project, then wait.
func argsScript(project string) string {
	return `echo "$@" > ` + filepath.Join(project, "args.seen") + "\nsleep 30"
}

// routedLoop starts the loop with Routing on, where the decision model of a fake OpenRouter answers with pick.
// It gives the project folder, the Source and the Events.
func routedLoop(t *testing.T, pick string) (string, *markdown.Source, <-chan event.Event) {
	t.Helper()
	testproject.FakeRex(t)
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix a typo\n---\nThe README says teh.\n"})
	testproject.GitRepo(t, project)
	server := fakeopenrouter.New()
	t.Cleanup(server.Close)
	server.Pick(pick)
	config := agentConfig(t, project, withAgent(true), argsScript(project))
	config.Chooser = &modelchooser.Chooser{BaseURL: server.URL, Key: fakeopenrouter.Key}
	config.CacheFolder = t.TempDir()
	markdownSource, events := runningLoop(t, config)
	return project, markdownSource, events
}

// TestTheRunRecordHoldsTheModelThatTheModelChooserPicked proves that orka records the model of a routed Run.
func TestTheRunRecordHoldsTheModelThatTheModelChooserPicked(t *testing.T) {
	_, markdownSource, events := routedLoop(t, "haiku")
	waitFor(t, events, event.RunStarted, anyEvent)

	runs, _, err := markdownSource.ListRuns()

	if err != nil || len(runs) != 1 || runs[0].Model != "haiku" {
		t.Fatalf("runs = %+v, %v", runs, err)
	}
}

// TestClaudeCodeRunsTheModelThatTheModelChooserPicked proves that orka passes the model to the Harness.
func TestClaudeCodeRunsTheModelThatTheModelChooserPicked(t *testing.T) {
	project, _, events := routedLoop(t, "opus")
	waitFor(t, events, event.RunStarted, anyEvent)

	args := waitForContent(t, filepath.Join(project, "args.seen"))

	if !strings.HasPrefix(args, "--model opus ") {
		t.Fatalf("args = %q", args)
	}
}

// TestARunStartsWithTheDefaultModelWhenTheModelChooserCannotPick proves that a bad pick does not stop the work.
func TestARunStartsWithTheDefaultModelWhenTheModelChooserCannotPick(t *testing.T) {
	project, _, events := routedLoop(t, "a model that the Harness does not have")

	notChosen := waitFor(t, events, event.ModelNotChosen, anyEvent)
	started := waitFor(t, events, event.RunStarted, anyEvent)
	args := waitForContent(t, filepath.Join(project, "args.seen"))

	if notChosen.Ref != "fix" || started.Run.Model != "" || strings.Contains(args, "--model") {
		t.Fatalf("notChosen = %+v, Model = %q, args = %q", notChosen, started.Run.Model, args)
	}
}

// TestWithRoutingOffClaudeCodeGetsNoModel proves that the Harness uses its default model when Routing is off.
func TestWithRoutingOffClaudeCodeGetsNoModel(t *testing.T) {
	testproject.FakeRex(t)
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\n---\n"})
	_, events := runningAgents(t, project, withAgent(true), argsScript(project))

	started := waitFor(t, events, event.RunStarted, anyEvent)
	args := waitForContent(t, filepath.Join(project, "args.seen"))

	if started.Run.Model != "" || strings.Contains(args, "--model") {
		t.Fatalf("Model = %q, args = %q", started.Run.Model, args)
	}
}

// TestCtrlCDuringTheModelChoiceStartsNoRun proves that a hung OpenRouter cannot make orka start a Run after Ctrl-C.
func TestCtrlCDuringTheModelChoiceStartsNoRun(t *testing.T) {
	testproject.FakeRex(t)
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix a typo\n---\n"})
	testproject.GitRepo(t, project)
	asked := make(chan struct{})
	var once sync.Once
	testEnded := make(chan struct{})
	hung := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, request *http.Request) {
		once.Do(func() { close(asked) })
		select {
		case <-request.Context().Done():
		case <-testEnded:
		}
	}))
	t.Cleanup(hung.Close)
	t.Cleanup(func() { close(testEnded) })
	config := agentConfig(t, project, withAgent(true), "sleep 30")
	config.Chooser = &modelchooser.Chooser{BaseURL: hung.URL, Key: fakeopenrouter.Key}
	config.CacheFolder = t.TempDir()
	markdownSource, err := markdown.Open(project)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	events := make(chan event.Event)
	go loop.Run(ctx, markdownSource, config, events)
	<-asked

	cancel()
	stopped := make(chan []event.Event)
	go func() {
		var rest []event.Event
		for received := range events {
			rest = append(rest, received)
		}
		stopped <- rest
	}()

	select {
	case rest := <-stopped:
		for _, received := range rest {
			if received.Kind == event.RunStarted {
				t.Fatalf("a Run started after Ctrl-C: %+v", received.Run)
			}
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the loop did not stop within ten seconds of Ctrl-C")
	}
	if runs, _, err := markdownSource.ListRuns(); err != nil || len(runs) != 0 {
		t.Fatalf("runs = %+v, %v", runs, err)
	}
}
