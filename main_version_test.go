package main_test

import (
	"strings"
	"testing"
)

// TestOrkaVersionPrintsABuildVersionWithoutAnError proves that orka --version prints a version and does not refuse.
// The text depends on the checkout that built the binary, such as v0.1.0 for a tag or a pseudo-version for a commit.
func TestOrkaVersionPrintsABuildVersionWithoutAnError(t *testing.T) {
	stdout, stderr, code := runOrka(t, t.TempDir(), nil, "--version")

	if code != 0 || stderr != "" {
		t.Fatalf("--version = %q, %q, %d", stdout, stderr, code)
	}
	if strings.TrimSpace(stdout) == "" {
		t.Fatalf("--version printed no version: %q", stdout)
	}
}

// TestOrkaVersionAcceptsTheSingleDashSpellingAndOtherFlags proves that -version and --version --plain print a version.
func TestOrkaVersionAcceptsTheSingleDashSpellingAndOtherFlags(t *testing.T) {
	for _, args := range [][]string{{"-version"}, {"--version", "--plain"}} {
		stdout, stderr, code := runOrka(t, t.TempDir(), nil, args...)

		if code != 0 || stderr != "" || strings.TrimSpace(stdout) == "" {
			t.Fatalf("%v = %q, %q, %d", args, stdout, stderr, code)
		}
	}
}
