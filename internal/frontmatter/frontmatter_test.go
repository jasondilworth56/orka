package frontmatter_test

import (
	"testing"

	"github.com/jasondilworth56/orka/internal/frontmatter"
)

var inProgress = []frontmatter.Field{{Key: "state", Value: "in progress"}}

// assertSet fails the test unless SetFields turns before into want.
func assertSet(t *testing.T, before, want string, fields []frontmatter.Field) {
	t.Helper()
	after, err := frontmatter.SetFields([]byte(before), fields)
	if err != nil {
		t.Fatalf("SetFields(%q) error = %v", before, err)
	}
	if string(after) != want {
		t.Fatalf("SetFields(%q)\n got %q\nwant %q", before, after, want)
	}
}

// assertRefused fails the test unless SetFields refuses before.
func assertRefused(t *testing.T, before string) {
	t.Helper()
	if after, err := frontmatter.SetFields([]byte(before), inProgress); err == nil {
		t.Fatalf("SetFields(%q) = %q, want an error", before, after)
	}
}

// TestSplitGivesTheHeaderAndTheBody proves that the text after the closing line comes back as the body.
func TestSplitGivesTheHeaderAndTheBody(t *testing.T) {
	header, body, err := frontmatter.Split("---\ntitle: x\n---\nThe body.\n")
	if err != nil || header != "title: x\n" || body != "The body.\n" {
		t.Fatalf("Split = %q, %q, %v", header, body, err)
	}
}

// TestSettingAPlainValueChangesOnlyItsBytes proves that the other fields and the body stay as they were.
func TestSettingAPlainValueChangesOnlyItsBytes(t *testing.T) {
	assertSet(t,
		"---\ntitle:   Fix   it\nstate: ready\n\n# note\nextra: 1\n---\nBody\n  state: ready\n",
		"---\ntitle:   Fix   it\nstate: in progress\n\n# note\nextra: 1\n---\nBody\n  state: ready\n",
		inProgress)
}

// TestSettingAQuotedValueReplacesTheQuotesToo proves that a quoted value does not leave stray quote characters.
func TestSettingAQuotedValueReplacesTheQuotesToo(t *testing.T) {
	assertSet(t, "---\nstate: \"ready\"\n---\n", "---\nstate: in progress\n---\n", inProgress)
	assertSet(t, "---\nstate: 'it''s'\n---\n", "---\nstate: in progress\n---\n", inProgress)
	assertSet(t, "---\nstate: \"a \\\" b\"\n---\n", "---\nstate: in progress\n---\n", inProgress)
}

// TestACommentAfterTheValueStays proves that a comment on the line of the value is kept.
func TestACommentAfterTheValueStays(t *testing.T) {
	assertSet(t, "---\nstate: ready   # todo\n---\n", "---\nstate: in progress   # todo\n---\n", inProgress)
}

// TestAnEmptyValueGetsTheNewValue proves that "state:" with nothing after it can be set.
func TestAnEmptyValueGetsTheNewValue(t *testing.T) {
	assertSet(t, "---\nstate:\ntitle: x\n---\n", "---\nstate: in progress\ntitle: x\n---\n", inProgress)
}

// TestAMissingKeyIsAddedAtTheEndOfTheHeader proves where a new key goes, with the indent of the other keys.
func TestAMissingKeyIsAddedAtTheEndOfTheHeader(t *testing.T) {
	assertSet(t,
		"---\ntitle: x\n---\nBody\n",
		"---\ntitle: x\nstate: not done\nreason: failed\n---\nBody\n",
		[]frontmatter.Field{{Key: "state", Value: "not done"}, {Key: "reason", Value: "failed"}})
	assertSet(t, "---\n  title: x\n---\n", "---\n  title: x\n  state: in progress\n---\n", inProgress)
}

// TestAnEmptyHeaderGetsTheKey proves that a file with no fields can get its first one.
func TestAnEmptyHeaderGetsTheKey(t *testing.T) {
	assertSet(t, "---\n---\nBody\n", "---\nstate: in progress\n---\nBody\n", inProgress)
}

// TestCRLFLineBreaksStayAsTheyWere proves that a file saved on Windows keeps its line breaks.
func TestCRLFLineBreaksStayAsTheyWere(t *testing.T) {
	assertSet(t,
		"---\r\ntitle: x\r\nstate: ready\r\n---\r\nBody\r\n",
		"---\r\ntitle: x\r\nstate: in progress\r\nreason: failed\r\n---\r\nBody\r\n",
		[]frontmatter.Field{{Key: "state", Value: "in progress"}, {Key: "reason", Value: "failed"}})
}

// TestCRLineBreaksStayAsTheyWere proves that a file saved on an old Mac is changed at the right place.
func TestCRLineBreaksStayAsTheyWere(t *testing.T) {
	assertSet(t, "---\rtitle: x\rstate: ready\r---\rBody\r", "---\rtitle: x\rstate: in progress\r---\rBody\r", inProgress)
}

// TestAByteOrderMarkStays proves that orka does not remove a byte order mark that an editor wrote.
func TestAByteOrderMarkStays(t *testing.T) {
	assertSet(t, "\ufeff---\nstate: ready\n---\n", "\ufeff---\nstate: in progress\n---\n", inProgress)
}

// TestAYAMLLineBreakInsideATitleDoesNotMoveTheEdit proves that the line count matches YAML's when a title holds U+2028.
func TestAYAMLLineBreakInsideATitleDoesNotMoveTheEdit(t *testing.T) {
	assertSet(t, "---\ntitle: \"a\u2028b\"\nstate: ready\n---\n", "---\ntitle: \"a\u2028b\"\nstate: in progress\n---\n", inProgress)
}

// TestAValueThatIsNotOnOneLineIsRefused proves that orka does not change what it cannot change safely.
func TestAValueThatIsNotOnOneLineIsRefused(t *testing.T) {
	for _, before := range []string{
		"---\nstate: |\n  ready\n---\n",
		"---\nstate: >\n  ready\n---\n",
		"---\nstate:\n  ready\n---\n",
		"---\nstate: !!str ready\n---\n",
		"---\nstate: &a ready\n---\n",
		"---\nstate: [ready]\n---\n",
		"---\n\"state\": ready\n---\n",
		"---\n{title: x}\n---\n",
		"---\n{title: x, state: ready}\n---\n",
	} {
		assertRefused(t, before)
	}
}

// TestAFileWithNoFrontmatterIsRefused proves that SetFields does not add a header to a file that has none.
func TestAFileWithNoFrontmatterIsRefused(t *testing.T) {
	assertRefused(t, "state: ready\n")
	assertRefused(t, "---\nstate: ready\n")
	assertRefused(t, "")
}

// TestAValueThatYAMLWouldReadDifferentlyIsRefused proves that SetFields writes only words that a plain scalar holds as they are.
func TestAValueThatYAMLWouldReadDifferentlyIsRefused(t *testing.T) {
	if _, err := frontmatter.SetFields([]byte("---\n---\n"), []frontmatter.Field{{Key: "state", Value: "yes: no"}}); err == nil {
		t.Fatal("SetFields wrote an unsafe value")
	}
}

// TestSplitAndSetFieldsFindTheSameClosingLine proves that a YAML line break in a title cannot make the two disagree.
func TestSplitAndSetFieldsFindTheSameClosingLine(t *testing.T) {
	content := "---\ntitle: a\u2028---\nstate: ready\n---\n"

	header, body, err := frontmatter.Split(content)
	if err != nil || header != "title: a\u2028" || body != "state: ready\n---\n" {
		t.Fatalf("Split = %q, %q, %v", header, body, err)
	}
	assertSet(t, content, "---\ntitle: a\u2028state: in progress\n---\nstate: ready\n---\n", inProgress)
}

// TestAnOutcomeNameWithAHyphenAndADigitIsWritten proves that an Outcome can become the Not Done Reason of a Markdown Task.
func TestAnOutcomeNameWithAHyphenAndADigitIsWritten(t *testing.T) {
	assertSet(t, "---\n---\n", "---\nreason: cannot-resolve-2\n---\n", []frontmatter.Field{{Key: "reason", Value: "cannot-resolve-2"}})
}
