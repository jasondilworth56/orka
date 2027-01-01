// Package printer draws Events as plain lines.
package printer

import (
	"fmt"
	"io"
	"strings"

	"github.com/jasondilworth56/orka/internal/event"
	"github.com/jasondilworth56/orka/internal/run"
	"github.com/jasondilworth56/orka/internal/safetext"
)

// Print writes one line for each Event until the channel closes. It skips RunKnown, so the history does not print again at each start,
// and WaitingChanged, because the problem that caused the mark already has its line.
func Print(writer io.Writer, events <-chan event.Event) {
	for received := range events {
		if received.Kind == event.RunKnown || received.Kind == event.WaitingChanged {
			continue
		}
		_, _ = fmt.Fprintln(writer, Line(received))
	}
}

// Line gives the one line for an Event. Text from the Source goes through safetext, so it cannot control the terminal.
func Line(received event.Event) string {
	prefix := received.Time.Format("15:04:05") + " " + label(received.Kind) + ": "
	if received.Ref != "" {
		prefix += safetext.Escape(received.Ref) + ": "
	}
	if received.Message != "" {
		return prefix + oneLine(received.Message)
	}
	if received.Question.Text != "" {
		return prefix + questionText(received)
	}
	if received.Run.ID != "" {
		return prefix + runText(received.Run)
	}

	shown := received.Task
	state := shown.State.String()
	if shown.NotDoneReason != "" {
		state += ": " + shown.NotDoneReason
	}
	line := prefix + safetext.Escape(shown.ID) + " (" + safetext.Escape(state) + ")"
	if shown.Title != "" {
		line += " " + safetext.Escape(shown.Title)
	}
	return line
}

// questionText gives the Run and the Question with its options, or the answer.
func questionText(received event.Event) string {
	text := safetext.Escape(received.Run.ID) + ": "
	if received.Kind == event.QuestionAnswered {
		return text + oneLine(received.Question.Answer)
	}
	text += oneLine(received.Question.Text)
	if len(received.Question.Options) > 0 {
		text += " (" + oneLine(strings.Join(received.Question.Options, " | ")) + ")"
	}
	return text
}

// runText gives a Run's ID, its Step and Worker or its result, and the summary or the failure.
func runText(shown run.Run) string {
	if !shown.State.Ended() {
		return safetext.Escape(shown.ID) + " (" + safetext.Escape(shown.Step) + " by " + safetext.Escape(shown.Worker) + ")"
	}
	result := shown.State.String()
	if shown.Outcome != "" {
		result += ": " + string(shown.Outcome)
	}
	text := safetext.Escape(shown.ID) + " (" + safetext.Escape(result) + ")"
	if detail := shown.Failure + shown.Summary; detail != "" {
		text += " " + oneLine(detail)
	}
	return text
}

// label gives the Event Kind with a capital first letter.
func label(kind event.Kind) string {
	text := string(kind)
	return strings.ToUpper(text[:1]) + text[1:]
}

// oneLine escapes each line of a message and joins them, so joined errors stay on one line.
func oneLine(message string) string {
	parts := strings.Split(message, "\n")
	for index, part := range parts {
		parts[index] = safetext.Escape(part)
	}
	return strings.Join(parts, " | ")
}
