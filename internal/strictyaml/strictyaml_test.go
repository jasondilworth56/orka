package strictyaml_test

import (
	"testing"

	"github.com/jasondilworth56/orka/internal/strictyaml"
)

type fields struct {
	Title string `yaml:"title"`
}

// TestEachUnknownKeyIsOneErrorWithItsLine proves that every typo is named, in orka's words.
func TestEachUnknownKeyIsOneErrorWithItsLine(t *testing.T) {
	var target fields

	problems := strictyaml.Decode([]byte("title: a\ntitel: b\nstat: c\n"), &target)

	if len(problems) != 2 || problems[0].Error() != `line 2: unknown key "titel"` || problems[1].Error() != `line 3: unknown key "stat"` {
		t.Fatalf("problems = %v", problems)
	}
}

// TestASecondDocumentIsAnError proves that keys after a ... line are not dropped with no message.
func TestASecondDocumentIsAnError(t *testing.T) {
	var target fields

	problems := strictyaml.Decode([]byte("title: a\n...\ntitle: b\n"), &target)

	if len(problems) != 1 || problems[0] != strictyaml.ErrSecondDocument {
		t.Fatalf("problems = %v", problems)
	}
}

// TestEmptyContentHasNoFieldsAndNoError proves that empty frontmatter is not a problem.
func TestEmptyContentHasNoFieldsAndNoError(t *testing.T) {
	var target fields

	if problems := strictyaml.Decode([]byte("# only a comment\n"), &target); len(problems) != 0 {
		t.Fatalf("problems = %v", problems)
	}
}
