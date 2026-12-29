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
	"github.com/jasondilworth56/orka/internal/run"
	"github.com/jasondilworth56/orka/internal/settings"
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

// withAReviewThatSendsTheTaskBack gives settings with a build Step and a review Step, both done by an agent. The
// Outcome changes-needed of review goes back to build.
func withAReviewThatSendsTheTaskBack() settings.Settings {
	loaded := withAgent(true)
	loaded.Steps = []settings.Step{
		{Name: "build", Kind: "build", Worker: "claude"},
		{Name: "review", Kind: "review", Worker: "claude", Needs: []string{"build"}, Outcomes: settings.StepOutcomes{
			{Name: "done", Rule: settings.RuleNext},
			{Name: "changes-needed", Rule: settings.RuleBack, BackTo: "build"},
		}},
	}
	return loaded
}

// TestARunAfterABackToRuleGivesTheModelChooserAndTheAgentTheFindings proves that the second build Run is chosen and prompted
// with the summary of the review that sent the Task back, and that the Runs before it are not.
func TestARunAfterABackToRuleGivesTheModelChooserAndTheAgentTheFindings(t *testing.T) {
	testproject.FakeRex(t)
	project := testproject.WithTasks(t, map[string]string{"fix.md": "---\ntitle: Fix a typo\n---\nThe README says teh.\n"})
	testproject.GitRepo(t, project)
	server := fakeopenrouter.New()
	t.Cleanup(server.Close)
	server.Pick("haiku")
	config := agentConfig(t, project, withAReviewThatSendsTheTaskBack(), "sleep 30")
	config.Chooser = &modelchooser.Chooser{BaseURL: server.URL, Key: fakeopenrouter.Key}
	config.CacheFolder = t.TempDir()
	markdownSource, events := runningLoop(t, config)
	firstBuild := waitFor(t, events, event.RunStarted, runIs("fix/build-1"))
	firstBuildPrompt := readRunPrompt(t, project, firstBuild.Run.ID)
	reportDone(t, markdownSource, firstBuild.Run.ID)
	review := waitFor(t, events, event.RunStarted, runIs("fix/review-1"))
	if err := markdownSource.UpdateRun(review.Run.ID, func(changed *run.Run) error {
		changed.State, changed.Outcome, changed.Ended, changed.Summary = run.Done, "changes-needed", time.Now(), "Finding one: the typo is still in the CHANGELOG."
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	waitFor(t, events, event.RunStarted, runIs("fix/build-2"))

	questions := server.Questions()
	if len(questions) != 3 {
		t.Fatalf("questions = %q", questions)
	}
	testproject.AssertContains(t, questions[2], "Finding one: the typo is still in the CHANGELOG.", "changes-needed")
	for _, before := range questions[:2] {
		if strings.Contains(before, "Finding one") || strings.Contains(before, "back to") {
			t.Errorf("a Run before the back to rule got the sent back text:\n%s", before)
		}
	}
	testproject.AssertContains(t, readRunPrompt(t, project, "fix/build-2"), "Act on each finding")
	if strings.Contains(firstBuildPrompt, "Act on each finding") {
		t.Error("the first build Run got the text for a Run after a back to rule")
	}
}
