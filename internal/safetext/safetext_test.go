package safetext_test

import (
	"testing"

	"github.com/jasondilworth56/orka/internal/safetext"
)

// TestPlainTextIsUnchanged proves that normal titles, with spaces and accents, print as they are.
func TestPlainTextIsUnchanged(t *testing.T) {
	if got := safetext.Escape("Add the lock file — café"); got != "Add the lock file — café" {
		t.Fatalf("Escape = %q", got)
	}
}

// TestAnEscapeCharacterCannotReachTheTerminal proves that a title cannot write to the clipboard with OSC 52.
func TestAnEscapeCharacterCannotReachTheTerminal(t *testing.T) {
	if got := safetext.Escape("a\x1b]52;c;ZXZpbA==\a"); got != `a\x1b]52;c;ZXZpbA==\x07` {
		t.Fatalf("Escape = %q", got)
	}
}

// TestANewlineCannotStartAFakeLine proves that a title cannot print a second Event line.
func TestANewlineCannotStartAFakeLine(t *testing.T) {
	if got := safetext.Escape("one\r\ntwo"); got != `one\x0d\x0atwo` {
		t.Fatalf("Escape = %q", got)
	}
}

// TestDeleteAndC1ControlsAreEscaped proves that DEL and the 8-bit control characters are escaped.
func TestDeleteAndC1ControlsAreEscaped(t *testing.T) {
	if got := safetext.Escape("a\x7fb\u009bc"); got != `a\x7fb\u009bc` {
		t.Fatalf("Escape = %q", got)
	}
}

// TestBidiControlsAreEscaped proves that a title cannot reverse the text that follows it.
func TestBidiControlsAreEscaped(t *testing.T) {
	if got := safetext.Escape("a\u202eb\u2066c"); got != "a\\u202eb\\u2066c" {
		t.Fatalf("Escape = %q", got)
	}
}

// TestBytesThatAreNotUTF8AreEscaped proves that a file name with bad bytes prints as hex.
func TestBytesThatAreNotUTF8AreEscaped(t *testing.T) {
	if got := safetext.Escape("a\xffb"); got != `a\xffb` {
		t.Fatalf("Escape = %q", got)
	}
}
