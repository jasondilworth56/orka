package modelchooser_test

import (
	"context"
	"strings"
	"testing"

	"github.com/jasondilworth56/orka/internal/modelchooser"
	"github.com/jasondilworth56/orka/internal/testtools/fakeopenrouter"
)

// typoFix is a small Task for a Harness with three models.
var typoFix = modelchooser.Input{TaskTitle: "Fix a typo", TaskBody: "The README says teh.", Step: "build", StepKind: "build", Models: []string{"haiku", "sonnet", "opus"}}

// fakeChooser gives a Chooser that asks a fake OpenRouter, whose decision model answers with pick.
func fakeChooser(t *testing.T, pick string) (modelchooser.Chooser, *fakeopenrouter.Server) {
	t.Helper()
	server := fakeopenrouter.New()
	t.Cleanup(server.Close)
	server.Pick(pick)
	return modelchooser.Chooser{BaseURL: server.URL, Key: fakeopenrouter.Key}, server
}

// TestTheChooserGivesTheModelThatTheDecisionModelPicks proves the path of one choice through OpenRouter.
func TestTheChooserGivesTheModelThatTheDecisionModelPicks(t *testing.T) {
	chooser, _ := fakeChooser(t, "haiku")

	model, err := chooser.Choose(context.Background(), typoFix)

	if err != nil || model != "haiku" {
		t.Fatalf("model = %q, %v", model, err)
	}
}

// TestTheDecisionModelReadsTheTaskTheStepAndTheModels proves that the decision model gets what ADR 0014 says it needs.
func TestTheDecisionModelReadsTheTaskTheStepAndTheModels(t *testing.T) {
	chooser, server := fakeChooser(t, "haiku")

	if _, err := chooser.Choose(context.Background(), typoFix); err != nil {
		t.Fatal(err)
	}

	questions := server.Questions()
	if len(questions) != 1 {
		t.Fatalf("questions = %q", questions)
	}
	for _, want := range []string{"Fix a typo", "The README says teh.", "Step: build", "haiku, sonnet, opus"} {
		if !strings.Contains(questions[0], want) {
			t.Errorf("the question has no %q:\n%s", want, questions[0])
		}
	}
}

// TestAPickInQuotesWithAFullStopIsStillThePick proves that the Chooser reads a name as a model often writes it.
func TestAPickInQuotesWithAFullStopIsStillThePick(t *testing.T) {
	chooser, _ := fakeChooser(t, " `opus`.\n")

	model, err := chooser.Choose(context.Background(), typoFix)

	if err != nil || model != "opus" {
		t.Fatalf("model = %q, %v", model, err)
	}
}

// TestAPickWithAReasonAfterItIsStillThePick proves that the Chooser reads the name when the decision model explains its pick.
func TestAPickWithAReasonAfterItIsStillThePick(t *testing.T) {
	chooser, _ := fakeChooser(t, "opus\n\nThis is a design task that requires:\n1. Understanding")

	model, err := chooser.Choose(context.Background(), typoFix)

	if err != nil || model != "opus" {
		t.Fatalf("model = %q, %v", model, err)
	}
}

// TestAPickThatIsNotAModelOfTheHarnessIsRefused proves that a Task text cannot make the Harness run a model that it does not have.
func TestAPickThatIsNotAModelOfTheHarnessIsRefused(t *testing.T) {
	chooser, _ := fakeChooser(t, "gpt-5")

	if model, err := chooser.Choose(context.Background(), typoFix); err == nil {
		t.Fatalf("model = %q, want an error", model)
	}
}

// TestAKeyThatOpenRouterRefusesIsAnError proves that a refused key gives no model.
func TestAKeyThatOpenRouterRefusesIsAnError(t *testing.T) {
	chooser, _ := fakeChooser(t, "haiku")
	chooser.Key = "sk-or-v1-wrong"

	_, err := chooser.Choose(context.Background(), typoFix)

	if err == nil || !strings.Contains(err.Error(), "HTTP 401") {
		t.Fatalf("err = %v", err)
	}
}

// TestTheDecisionModelReadsTheSummaryOfTheRunThatSentTheTaskBack proves that a Run after a "back to" rule tells the decision model what the earlier Run found.
func TestTheDecisionModelReadsTheSummaryOfTheRunThatSentTheTaskBack(t *testing.T) {
	chooser, server := fakeChooser(t, "sonnet")
	input := typoFix
	input.SentBackOutcome, input.SentBackSummary = "changes-needed", "The test for teh does not run."

	if _, err := chooser.Choose(context.Background(), input); err != nil {
		t.Fatal(err)
	}

	questions := server.Questions()
	if len(questions) != 1 {
		t.Fatalf("questions = %q", questions)
	}
	for _, want := range []string{"changes-needed", "The test for teh does not run.", "act on the findings"} {
		if !strings.Contains(questions[0], want) {
			t.Errorf("the question has no %q:\n%s", want, questions[0])
		}
	}
}

// TestARunThatIsNotAfterABackToRuleGetsTheSameQuestionAsBefore proves that the sent back text is left out when no Run sent the Task back.
func TestARunThatIsNotAfterABackToRuleGetsTheSameQuestionAsBefore(t *testing.T) {
	chooser, server := fakeChooser(t, "haiku")

	if _, err := chooser.Choose(context.Background(), typoFix); err != nil {
		t.Fatal(err)
	}

	want := "Models: haiku, sonnet, opus\nStep: build (kind: build)\nTask title: Fix a typo\nTask:\nThe README says teh."
	if questions := server.Questions(); len(questions) != 1 || questions[0] != want {
		t.Fatalf("questions = %q, want %q", questions, want)
	}
}

// TestALongSummaryOfTheRunThatSentTheTaskBackIsCut proves that the summary cannot make the question large.
func TestALongSummaryOfTheRunThatSentTheTaskBackIsCut(t *testing.T) {
	chooser, server := fakeChooser(t, "haiku")
	input := typoFix
	input.SentBackOutcome, input.SentBackSummary = "changes-needed", strings.Repeat("finding ", 5000)

	if _, err := chooser.Choose(context.Background(), input); err != nil {
		t.Fatal(err)
	}

	question := server.Questions()[0]
	if len(question) > 3000 || !strings.Contains(question, "[The rest of the summary is cut.]") {
		t.Fatalf("question has %d bytes:\n%.300s", len(question), question)
	}
}
