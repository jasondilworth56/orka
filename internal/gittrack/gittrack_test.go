package gittrack_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/jasondilworth56/orka/internal/gittrack"
	"github.com/jasondilworth56/orka/internal/testproject"
)

// TestAFolderIsTrackedWhenGitTracksAFileInIt proves that the check works on the log folder as well as on one file.
func TestAFolderIsTrackedWhenGitTracksAFileInIt(t *testing.T) {
	project := t.TempDir()
	testproject.Git(t, project, "init", "-q")
	if err := os.MkdirAll(filepath.Join(project, ".orka", "logs", "fix"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, ".orka", "logs", "fix", "build-1.log"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if gittrack.Tracked(project, ".orka/logs") {
		t.Fatal("an untracked folder is reported as tracked")
	}

	testproject.Git(t, project, "add", ".orka/logs")

	if !gittrack.Tracked(project, ".orka/logs") {
		t.Fatal("a folder with a tracked file is not reported as tracked")
	}
}

// TestAFolderIsTrackedInAnyLetterCase proves that .orka/Logs cannot get past the check on a file system that ignores case.
func TestAFolderIsTrackedInAnyLetterCase(t *testing.T) {
	project := t.TempDir()
	testproject.Git(t, project, "init", "-q")
	if err := os.MkdirAll(filepath.Join(project, ".orka", "Logs"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, ".orka", "Logs", "x.log"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	testproject.Git(t, project, "add", ".orka/Logs")

	if !gittrack.Tracked(project, ".orka/logs") {
		t.Fatal("a tracked .orka/Logs is not reported for .orka/logs")
	}
}
