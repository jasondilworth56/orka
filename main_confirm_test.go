package main_test

import (
	"errors"
	"os/exec"
	"strings"
	"testing"

	"github.com/jasondilworth56/orka/internal/testproject"
)

const allowQuestion = "orka: allow these commands? [y/N] "

// refusalWithAnswer runs orka in the folder with answer on stdin. orka must refuse to start. It returns stderr.
func refusalWithAnswer(t *testing.T, folder, answer string) string {
	t.Helper()
	command := exec.Command(orkaBinary)
	command.Dir = folder
	command.Stdin = strings.NewReader(answer)
	var stderr strings.Builder
	command.Stderr = &stderr

	err := command.Run()

	var exitError *exec.ExitError
	if !errors.As(err, &exitError) || exitError.ExitCode() != 1 {
		t.Fatalf("orka exit = %v, want exit code 1 (stderr %q)", err, stderr.String())
	}
	return stderr.String()
}

// startedStderr starts orka in the folder with answer on stdin, stops it after its first Event, and returns its stderr.
func startedStderr(t *testing.T, folder, answer string) string {
	t.Helper()
	orka := startWithAnswer(t, folder, answer)
	orka.waitForLine(t, "Routing: off")
	if code := orka.stop(t); code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	return orka.stderr.String()
}

// TestANewCommandIsRefusedWhenStdinGivesNoAnswer proves that orka runs no new command without a yes.
func TestANewCommandIsRefusedWhenStdinGivesNoAnswer(t *testing.T) {
	folder := project(t, settingsWithCommand("echo new", ""), nil)

	message := refusalWithAnswer(t, folder, "")

	testproject.AssertContains(t, message, "orka: workers.script.command is new or changed:\n  echo new\n", allowQuestion,
		"orka: workers.script.command is not allowed: start orka in a terminal and answer y to allow it\n")
}

// TestANewCommandStartsAfterTheAnswerY proves that a yes lets orka start.
func TestANewCommandStartsAfterTheAnswerY(t *testing.T) {
	folder := project(t, settingsWithCommand("echo yes", ""), nil)

	testproject.AssertContains(t, startedStderr(t, folder, "y\n"), "  echo yes\n", allowQuestion)
}

// TestAnAllowedCommandStartsWithNoQuestion proves that orka asks once for a command that does not change.
func TestAnAllowedCommandStartsWithNoQuestion(t *testing.T) {
	folder := project(t, settingsWithCommand("echo same", ""), nil)
	startedStderr(t, folder, "yes\n")

	if message := startedStderr(t, folder, ""); strings.Contains(message, allowQuestion) {
		t.Fatalf("orka asked again: stderr %q", message)
	}
}

// TestAChangedCommandAsksAgain proves that an allowed command needs a new yes after it changes.
func TestAChangedCommandAsksAgain(t *testing.T) {
	folder := project(t, settingsWithCommand("echo before", ""), nil)
	startedStderr(t, folder, "y\n")
	testproject.WriteSettings(t, folder, settingsWithCommand("echo after", ""))

	testproject.AssertContains(t, refusalWithAnswer(t, folder, ""), "  echo after\n", allowQuestion)
}

// TestTheSameCommandInAnotherProjectAsksAgain proves that a yes covers one project folder only.
func TestTheSameCommandInAnotherProjectAsksAgain(t *testing.T) {
	startedStderr(t, project(t, settingsWithCommand("echo shared", ""), nil), "y\n")
	other := project(t, settingsWithCommand("echo shared", ""), nil)

	testproject.AssertContains(t, refusalWithAnswer(t, other, ""), "  echo shared\n", allowQuestion)
}

// TestAnAnswerOtherThanYRefusesToStart proves that only y or yes allows a command.
func TestAnAnswerOtherThanYRefusesToStart(t *testing.T) {
	folder := project(t, settingsWithCommand("echo no", ""), nil)

	testproject.AssertContains(t, refusalWithAnswer(t, folder, "sure\n"), "orka: workers.script.command is not allowed")
}

// TestEscapeCodesInACommandAreShownEscaped proves that a command cannot hide a part of itself from the person.
func TestEscapeCodesInACommandAreShownEscaped(t *testing.T) {
	settingsText := "version: 1\nsource:\n  kind: markdown\nworkers:\n  script:\n    kind: program\n" +
		"    command: \"echo safe\\e[2K\\rrm -rf x\"\nsteps:\n  - name: build\n    worker: script\n"
	folder := project(t, settingsText, nil)

	message := refusalWithAnswer(t, folder, "")

	testproject.AssertContains(t, message, `  echo safe\x1b[2K\x0drm -rf x`)
	if strings.ContainsAny(message, "\x1b\r") {
		t.Fatalf("stderr holds a raw control character: %q", message)
	}
}

// TestAProjectWithNoProgramWorkerNeverAsks proves that orka asks only about program Worker commands.
func TestAProjectWithNoProgramWorkerNeverAsks(t *testing.T) {
	folder := project(t, validSettings, nil)

	if message := startedStderr(t, folder, ""); strings.Contains(message, allowQuestion) {
		t.Fatalf("orka asked: stderr %q", message)
	}
}
