package safefile_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/jasondilworth56/orka/internal/safefile"
	"github.com/jasondilworth56/orka/internal/testproject"
)

// assertErrorContains fails the test if err is nil or does not contain each wanted part.
func assertErrorContains(t *testing.T, err error, wanted ...string) {
	t.Helper()
	if err == nil {
		t.Fatal("got no error")
	}
	testproject.AssertContains(t, err.Error(), wanted...)
}

// TestARegularFileIsRead proves the normal case.
func TestARegularFileIsRead(t *testing.T) {
	project := t.TempDir()
	if err := os.WriteFile(filepath.Join(project, "a.md"), []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}

	content, err := safefile.ReadRegular(project, "a.md", 10)

	if err != nil || string(content) != "hello" {
		t.Fatalf("ReadRegular = %q, %v", content, err)
	}
}

// TestASymlinkIsNotFollowed proves that a file cannot point orka at a secret outside the project.
func TestASymlinkIsNotFollowed(t *testing.T) {
	project := t.TempDir()
	secret := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(secret, []byte("key"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, filepath.Join(project, "a.md")); err != nil {
		t.Fatal(err)
	}

	_, err := safefile.ReadRegular(project, "a.md", 10)

	assertErrorContains(t, err, "symlink")
}

// TestASymlinkInsideTheProjectIsRefused proves that orka reads only regular files, even when a symlink stays in the project.
func TestASymlinkInsideTheProjectIsRefused(t *testing.T) {
	project := t.TempDir()
	if err := os.WriteFile(filepath.Join(project, "real.md"), []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("real.md", filepath.Join(project, "a.md")); err != nil {
		t.Fatal(err)
	}

	_, err := safefile.ReadRegular(project, "a.md", 10)

	assertErrorContains(t, err, "symlink")
}

// TestAFolderSymlinkInsideTheProjectIsRefused proves that a folder cannot point at another folder in the project.
func TestAFolderSymlinkInsideTheProjectIsRefused(t *testing.T) {
	project := t.TempDir()
	if err := os.Mkdir(filepath.Join(project, "real"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("real", filepath.Join(project, ".tasks")); err != nil {
		t.Fatal(err)
	}

	_, err := safefile.ReadFolder(project, ".tasks")

	assertErrorContains(t, err, "symlink")
}

// TestAFIFOIsRefusedWithoutWaiting proves that a named pipe cannot hang orka.
func TestAFIFOIsRefusedWithoutWaiting(t *testing.T) {
	project := t.TempDir()
	if err := syscall.Mkfifo(filepath.Join(project, "a.md"), 0o600); err != nil {
		t.Fatal(err)
	}

	_, err := safefile.ReadRegular(project, "a.md", 10)

	assertErrorContains(t, err, "not a regular file")
}

// TestAFileOverTheLimitIsRefused proves that orka does not read a huge file into memory.
func TestAFileOverTheLimitIsRefused(t *testing.T) {
	project := t.TempDir()
	if err := os.WriteFile(filepath.Join(project, "a.md"), []byte("12345678901"), 0o600); err != nil {
		t.Fatal(err)
	}

	_, err := safefile.ReadRegular(project, "a.md", 10)

	assertErrorContains(t, err, "larger than 10 bytes")
}

// TestErrorsDoNotHoldTheAbsolutePath proves that error text cannot show a person's folder layout.
func TestErrorsDoNotHoldTheAbsolutePath(t *testing.T) {
	project := t.TempDir()
	if err := os.WriteFile(filepath.Join(project, "a.md"), []byte("hello"), 0o000); err != nil {
		t.Fatal(err)
	}

	_, err := safefile.ReadRegular(project, "a.md", 10)

	assertErrorContains(t, err, "cannot read", "permission denied")
	if strings.Contains(err.Error(), project) {
		t.Fatalf("%q holds the absolute path", err.Error())
	}
}

// TestARealFolderPasses proves the normal case of the folder check.
func TestARealFolderPasses(t *testing.T) {
	project := t.TempDir()
	if err := os.Mkdir(filepath.Join(project, ".tasks"), 0o750); err != nil {
		t.Fatal(err)
	}

	if err := safefile.CheckRealFolder(project, ".tasks"); err != nil {
		t.Fatal(err)
	}
}

// TestAFolderSymlinkIsRefused proves that a folder cannot point orka at another project.
func TestAFolderSymlinkIsRefused(t *testing.T) {
	project := t.TempDir()
	if err := os.Symlink(t.TempDir(), filepath.Join(project, ".tasks")); err != nil {
		t.Fatal(err)
	}

	assertErrorContains(t, safefile.CheckRealFolder(project, ".tasks"), "symlink")
}

// TestAFileWhereAFolderShouldBeIsRefused proves the message when the folder name is a file.
func TestAFileWhereAFolderShouldBeIsRefused(t *testing.T) {
	project := t.TempDir()
	if err := os.WriteFile(filepath.Join(project, ".tasks"), nil, 0o600); err != nil {
		t.Fatal(err)
	}

	assertErrorContains(t, safefile.CheckRealFolder(project, ".tasks"), "not a folder")
}

// TestAMissingFolderIsNotFound proves that a caller can tell a missing folder from a bad one.
func TestAMissingFolderIsNotFound(t *testing.T) {
	if err := safefile.CheckRealFolder(t.TempDir(), ".tasks"); !errors.Is(err, safefile.ErrNotFound) {
		t.Fatalf("CheckRealFolder = %v, want ErrNotFound", err)
	}
}

// TestAMissingFileIsNotFound proves that a caller can tell a missing file from a bad one.
func TestAMissingFileIsNotFound(t *testing.T) {
	if _, err := safefile.ReadRegular(t.TempDir(), "a.md", 10); !errors.Is(err, safefile.ErrNotFound) {
		t.Fatalf("ReadRegular = %v, want ErrNotFound", err)
	}
}
