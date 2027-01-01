package runrecord_test

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/jasondilworth56/orka/internal/run"
	"github.com/jasondilworth56/orka/internal/runrecord"
)

var hostile = "a -- b --> c --!> d\n- e: f\n---\n<!-- g @org/team"

// sample gives a Run whose texts hold everything that could end an HTML comment or add a YAML field.
func sample() run.Run {
	started := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)
	return run.Run{
		ID: "46/build-1", TaskID: "46", Step: "build", Worker: "claude-code-agent", State: run.Done, Outcome: run.OutcomeDone,
		Summary: hostile, Failure: hostile, Links: []string{"https://example.com/a-b"}, Started: started, Ended: started.Add(time.Minute),
		Questions: []run.Question{{Text: hostile, Options: []string{hostile, "x-y"}, Asked: started, Answer: hostile, Answered: started}},
	}
}

// TestTheNoDashesStyleHasNoDashAtAll proves that no text from a Worker can end the HTML comment that holds the fields.
func TestTheNoDashesStyleHasNoDashAtAll(t *testing.T) {
	encoded, err := runrecord.Encode(sample(), runrecord.NoDashes)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.ContainsAny(encoded, "-@") {
		t.Fatalf("encoded holds a dash or an at sign:\n%s", encoded)
	}
}

// TestTheNoDashesStyleComesBackAsItWasWritten proves the round trip, with the Run ID and the summary in the fields.
func TestTheNoDashesStyleComesBackAsItWasWritten(t *testing.T) {
	written := sample()
	encoded, err := runrecord.Encode(written, runrecord.NoDashes)
	if err != nil {
		t.Fatal(err)
	}

	read, err := runrecord.Decode(encoded, "", runrecord.PeekID(encoded))

	if err != nil {
		t.Fatal(err)
	}
	if read.ID != written.ID || read.Summary != hostile || read.Failure != hostile || read.Worker != written.Worker ||
		read.Questions[0].Text != hostile || read.Questions[0].Options[0] != hostile || read.Links[0] != written.Links[0] ||
		!read.Started.Equal(written.Started) || !read.Ended.Equal(written.Ended) {
		t.Fatalf("read = %+v", read)
	}
}

// TestThePlainStyleKeepsTheSummaryOutOfTheFields proves that a Run Record file is as before: the summary is the body.
func TestThePlainStyleKeepsTheSummaryOutOfTheFields(t *testing.T) {
	encoded, err := runrecord.Encode(sample(), runrecord.Plain)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "summary:") || strings.Contains(string(encoded), "id:") {
		t.Fatalf("encoded = %s", encoded)
	}

	read, err := runrecord.Decode(encoded, "The body.\n", "46/build-1")

	if err != nil || read.Summary != "The body." {
		t.Fatalf("read = %+v, %v", read, err)
	}
}

// TestARecordWhoseIDIsNotItsPlaceIsRefused proves that a comment on one issue cannot claim a Run of another Task.
func TestARecordWhoseIDIsNotItsPlaceIsRefused(t *testing.T) {
	encoded, err := runrecord.Encode(sample(), runrecord.NoDashes)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := runrecord.Decode(encoded, "", "7/build-1"); err == nil {
		t.Fatal("Decode accepted a record in the wrong place")
	}
}

// TestARunRecordWithAnOutcomeThatIsNotABuiltInNameIsRead proves that an Outcome from the Project Settings comes back in each style.
func TestARunRecordWithAnOutcomeThatIsNotABuiltInNameIsRead(t *testing.T) {
	for _, style := range []runrecord.Style{runrecord.NoDashes, runrecord.Plain} {
		written := sample()
		written.Outcome = "changes-needed"
		encoded, err := runrecord.Encode(written, style)
		if err != nil {
			t.Fatal(err)
		}

		read, err := runrecord.Decode(encoded, written.Summary, written.ID)

		if err != nil || read.Outcome != "changes-needed" {
			t.Errorf("style %v: Outcome = %q, err = %v", style, read.Outcome, err)
		}
	}
}

// TestTheModelOfARunComesBackInEachStyle proves that a Run Record keeps the model that the Model Chooser picked.
func TestTheModelOfARunComesBackInEachStyle(t *testing.T) {
	for _, style := range []runrecord.Style{runrecord.NoDashes, runrecord.Plain} {
		written := sample()
		written.Model = "claude-sonnet-4-5"
		encoded, err := runrecord.Encode(written, style)
		if err != nil {
			t.Fatal(err)
		}

		read, err := runrecord.Decode(encoded, written.Summary, written.ID)

		if err != nil || read.Model != written.Model {
			t.Errorf("style %v: Model = %q, err = %v", style, read.Model, err)
		}
	}
}

// TestWhetherAPersonJoinsComesBackInEachStyle proves that the Run Record keeps the person value that orka chose at the start.
func TestWhetherAPersonJoinsComesBackInEachStyle(t *testing.T) {
	written := sample()
	written.Person = true
	for _, style := range []runrecord.Style{runrecord.Plain, runrecord.NoDashes} {
		encoded, err := runrecord.Encode(written, style)
		if err != nil {
			t.Fatal(err)
		}

		read, err := runrecord.Decode(encoded, "", written.ID)

		if err != nil || !read.Person {
			t.Fatalf("style %d: read = %+v, %v, want a person", style, read, err)
		}
	}
}

// TestAVersionOneRunRecordIsReadWithNoPerson proves that orka still reads the Run Records that it wrote before the person field.
func TestAVersionOneRunRecordIsReadWithNoPerson(t *testing.T) {
	read, err := runrecord.Decode([]byte("version: 1\nworker: claude\nstate: running\nstarted: 2026-12-28T10:00:00Z\n"), "", "fix/build-1")

	if err != nil || read.Worker != "claude" || read.Person {
		t.Fatalf("read = %+v, %v, want the Run with no person", read, err)
	}
}

// TestWhetherOrkaStoppedARunComesBackInEachStyle proves that the Run Record keeps the orka_stopped mark of a Failed Run.
func TestWhetherOrkaStoppedARunComesBackInEachStyle(t *testing.T) {
	written := sample()
	written.State, written.Outcome, written.OrkaStopped = run.Failed, "", true
	for _, style := range []runrecord.Style{runrecord.Plain, runrecord.NoDashes} {
		encoded, err := runrecord.Encode(written, style)
		if err != nil {
			t.Fatal(err)
		}

		read, err := runrecord.Decode(encoded, written.Summary, written.ID)

		if err != nil || !read.OrkaStopped {
			t.Errorf("style %v: read = %+v, %v, want a Run that orka stopped", style, read, err)
		}
	}
}

// TestAVersionTwoRunRecordIsReadWithoutTheOrkaStoppedMark proves that orka still reads the Run Records that it wrote before the mark.
func TestAVersionTwoRunRecordIsReadWithoutTheOrkaStoppedMark(t *testing.T) {
	read, err := runrecord.Decode([]byte("version: 2\nworker: claude\nstate: failed\nstarted: 2026-12-28T10:00:00Z\n"), "", "fix/build-1")

	if err != nil || read.OrkaStopped {
		t.Fatalf("read = %+v, %v, want the Run with no mark", read, err)
	}
}

// TestARunThatIsNotFailedCannotBeStoppedByOrka proves that a hand edit cannot make a Done Run not count.
func TestARunThatIsNotFailedCannotBeStoppedByOrka(t *testing.T) {
	_, err := runrecord.Decode([]byte("version: 3\nworker: claude\nstate: done\norka_stopped: true\nstarted: 2026-12-28T10:00:00Z\n"), "", "fix/build-1")

	if err == nil || !strings.Contains(err.Error(), "orka_stopped") {
		t.Fatalf("err = %v, want a refusal that names orka_stopped", err)
	}
}
