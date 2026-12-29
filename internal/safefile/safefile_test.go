package safefile_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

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

// writeFile writes a file in the project for a test, at mode perm.
func writeFile(t *testing.T, project, name, content string, perm os.FileMode) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(project, name), []byte(content), perm); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(project, name), perm); err != nil {
		t.Fatal(err)
	}
}

// assertFile fails the test unless the file holds want at mode perm, and the folder holds no other file.
func assertFile(t *testing.T, project, name, want string, perm os.FileMode) {
	t.Helper()
	path := filepath.Join(project, name)
	content, err := os.ReadFile(path)
	if err != nil || string(content) != want {
		t.Fatalf("%s = %q, %v, want %q", name, content, err, want)
	}
	info, err := os.Lstat(path)
	if err != nil || info.Mode() != perm {
		t.Fatalf("%s mode = %v, %v, want %v", name, info.Mode(), err, perm)
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".orka-write-") {
			t.Fatalf("a temporary file is left: %s", entry.Name())
		}
	}
}

// TestWriteAtomicWritesTheFileAtItsModeAndLeavesNoTemporaryFile proves the normal case of a write.
func TestWriteAtomicWritesTheFileAtItsModeAndLeavesNoTemporaryFile(t *testing.T) {
	project := t.TempDir()
	writeFile(t, project, "a.md", "old", 0o644)

	if err := safefile.WriteAtomic(project, "a.md", []byte("new"), 0o600, safefile.Stamp{}); err != nil {
		t.Fatal(err)
	}

	assertFile(t, project, "a.md", "new", 0o600)
}

// TestWriteAtomicRefusesAFolderThatIsASymlink proves that a write cannot go through a symlinked folder.
func TestWriteAtomicRefusesAFolderThatIsASymlink(t *testing.T) {
	project := t.TempDir()
	if err := os.Mkdir(filepath.Join(project, "real"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("real", filepath.Join(project, "link")); err != nil {
		t.Fatal(err)
	}

	err := safefile.WriteAtomic(project, "link/a.md", []byte("new"), 0o600, safefile.Stamp{})

	assertErrorContains(t, err, "symlink")
	if _, statErr := os.Stat(filepath.Join(project, "real", "a.md")); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("the write went through the symlink: %v", statErr)
	}
}

// TestAStampedWriteGivesTheFileTheModeThatTheCallerAsksFor proves that the mode of the old file does not stay.
func TestAStampedWriteGivesTheFileTheModeThatTheCallerAsksFor(t *testing.T) {
	project := t.TempDir()
	writeFile(t, project, "a.md", "old", 0o400)
	_, stamp, err := safefile.ReadStamped(project, "a.md", 100)
	if err != nil {
		t.Fatal(err)
	}

	if err := safefile.WriteAtomic(project, "a.md", []byte("new"), 0o600, stamp); err != nil {
		t.Fatal(err)
	}

	assertFile(t, project, "a.md", "new", 0o600)
}

// TestAStampedWriteRefusesAFileThatSomeoneChangedAfterTheRead proves that orka does not write over a person's edit.
func TestAStampedWriteRefusesAFileThatSomeoneChangedAfterTheRead(t *testing.T) {
	project := t.TempDir()
	writeFile(t, project, "a.md", "old", 0o600)
	_, stamp, err := safefile.ReadStamped(project, "a.md", 100)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, project, "a.md", "edited by a person", 0o600)

	err = safefile.WriteAtomic(project, "a.md", []byte("new"), 0o644, stamp)

	if !errors.Is(err, safefile.ErrChanged) {
		t.Fatalf("WriteAtomic error = %v, want ErrChanged", err)
	}
	assertFile(t, project, "a.md", "edited by a person", 0o600)
}

// TestAStampedWriteRefusesAFileWithTheSameSizeButANewTime proves that an edit of the same length is still seen.
func TestAStampedWriteRefusesAFileWithTheSameSizeButANewTime(t *testing.T) {
	project := t.TempDir()
	writeFile(t, project, "a.md", "old", 0o600)
	_, stamp, err := safefile.ReadStamped(project, "a.md", 100)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, project, "a.md", "new", 0o600)
	later := time.Now().Add(time.Minute)
	if err := os.Chtimes(filepath.Join(project, "a.md"), later, later); err != nil {
		t.Fatal(err)
	}

	err = safefile.WriteAtomic(project, "a.md", []byte("orka"), 0o644, stamp)

	if !errors.Is(err, safefile.ErrChanged) {
		t.Fatalf("WriteAtomic error = %v, want ErrChanged", err)
	}
}

// TestCreateNewRefusesANameThatExists proves that two Runs cannot get one Run Record.
func TestCreateNewRefusesANameThatExists(t *testing.T) {
	project := t.TempDir()
	writeFile(t, project, "a.md", "first", 0o600)

	err := safefile.CreateNew(project, "a.md", []byte("second"), 0o600)

	if !errors.Is(err, os.ErrExist) {
		t.Fatalf("CreateNew error = %v, want ErrExist", err)
	}
	assertFile(t, project, "a.md", "first", 0o600)
}

// TestMakeFoldersMakesEachLevel proves the normal case.
func TestMakeFoldersMakesEachLevel(t *testing.T) {
	project := t.TempDir()

	if err := safefile.MakeFolders(project, ".tasks/.runs/fix"); err != nil {
		t.Fatal(err)
	}

	if err := safefile.CheckRealFolder(project, ".tasks/.runs/fix"); err != nil {
		t.Fatal(err)
	}
}

// TestMakeFoldersRefusesALevelThatIsASymlink proves that a pushed symlink cannot move the Run Records.
func TestMakeFoldersRefusesALevelThatIsASymlink(t *testing.T) {
	project := t.TempDir()
	if err := os.MkdirAll(filepath.Join(project, ".tasks", "elsewhere"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("elsewhere", filepath.Join(project, ".tasks", ".runs")); err != nil {
		t.Fatal(err)
	}

	err := safefile.MakeFolders(project, ".tasks/.runs/fix")

	assertErrorContains(t, err, "symlink")
}

// TestRemoveRefusesAFolderThatIsASymlink proves that a symlinked folder cannot make orka delete a file elsewhere in the project.
func TestRemoveRefusesAFolderThatIsASymlink(t *testing.T) {
	project := t.TempDir()
	if err := os.MkdirAll(filepath.Join(project, "records"), 0o750); err != nil {
		t.Fatal(err)
	}
	writeFile(t, project, "records/build-1.md", "keep", 0o600)
	if err := os.Symlink("records", filepath.Join(project, "prompts")); err != nil {
		t.Fatal(err)
	}

	err := safefile.Remove(project, "prompts/build-1.md")

	assertErrorContains(t, err, "symlink")
	assertFile(t, project, "records/build-1.md", "keep", 0o600)
}
