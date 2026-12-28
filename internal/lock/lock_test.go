package lock_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/jasondilworth56/orka/internal/lock"
)

// projectWithOrkaFolder makes a project folder with an empty .orka folder.
func projectWithOrkaFolder(t *testing.T) string {
	t.Helper()
	project := t.TempDir()
	if err := os.Mkdir(filepath.Join(project, ".orka"), 0o750); err != nil {
		t.Fatal(err)
	}
	return project
}

// take takes the lock of the project and releases it when the test ends.
func take(t *testing.T, project string) *lock.Lock {
	t.Helper()
	held, err := lock.Take(project)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = held.Release() })
	return held
}

// TestASecondTakeIsRefusedWithThePIDOfTheHolder proves that two copies cannot run in one folder.
func TestASecondTakeIsRefusedWithThePIDOfTheHolder(t *testing.T) {
	project := projectWithOrkaFolder(t)
	take(t, project)

	_, err := lock.Take(project)

	var heldError *lock.HeldError
	if !errors.As(err, &heldError) || heldError.PID != os.Getpid() {
		t.Fatalf("second Take error = %v, want HeldError with PID %d", err, os.Getpid())
	}
}

// TestTheRefusalSaysThatOrkaIsAlreadyRunning proves the message that a person sees.
func TestTheRefusalSaysThatOrkaIsAlreadyRunning(t *testing.T) {
	if message := (&lock.HeldError{PID: 4120}).Error(); message != "orka is already running in this folder (PID 4120)" {
		t.Fatalf("message = %q", message)
	}
}

// TestTheRefusalSaysPIDUnknownWhenTheFileHoldsNoPID proves the message when the holder could not write its PID.
func TestTheRefusalSaysPIDUnknownWhenTheFileHoldsNoPID(t *testing.T) {
	if message := (&lock.HeldError{}).Error(); message != "orka is already running in this folder (PID unknown)" {
		t.Fatalf("message = %q", message)
	}
}

// TestASecondTakeDoesNotEraseThePIDOfTheHolder proves that a refused copy leaves the lock file as it was.
func TestASecondTakeDoesNotEraseThePIDOfTheHolder(t *testing.T) {
	project := projectWithOrkaFolder(t)
	take(t, project)
	_, _ = lock.Take(project)

	_, err := lock.Take(project)

	var heldError *lock.HeldError
	if !errors.As(err, &heldError) || heldError.PID != os.Getpid() {
		t.Fatalf("third Take error = %v, want HeldError with PID %d", err, os.Getpid())
	}
}

// TestTheLockCanBeTakenAgainAfterRelease proves that a stopped copy does not block the next one.
func TestTheLockCanBeTakenAgainAfterRelease(t *testing.T) {
	project := projectWithOrkaFolder(t)
	held, err := lock.Take(project)
	if err != nil {
		t.Fatal(err)
	}
	if err := held.Release(); err != nil {
		t.Fatal(err)
	}

	take(t, project)
}

// TestAnOldPIDIsReplacedWhenTheLockIsTaken proves that a longer PID from a crashed copy leaves no digits behind.
func TestAnOldPIDIsReplacedWhenTheLockIsTaken(t *testing.T) {
	project := projectWithOrkaFolder(t)
	lockPath := filepath.Join(project, ".orka", "lock")
	if err := os.WriteFile(lockPath, []byte("99999999\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	take(t, project)

	content, err := os.ReadFile(lockPath)
	if err != nil || strings.TrimSpace(string(content)) != strconv.Itoa(os.Getpid()) {
		t.Fatalf("lock file = %q, %v, want %d", content, err, os.Getpid())
	}
}

// TestReleaseKeepsTheLockFile proves that a copy never deletes the file that another copy could lock.
func TestReleaseKeepsTheLockFile(t *testing.T) {
	project := projectWithOrkaFolder(t)
	held, err := lock.Take(project)
	if err != nil {
		t.Fatal(err)
	}
	if err := held.Release(); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Lstat(filepath.Join(project, ".orka", "lock")); err != nil {
		t.Fatalf("lock file after Release: %v", err)
	}
}

// TestTheLockFileIsPrivateToItsOwner proves that another user cannot open the file to hold the lock.
func TestTheLockFileIsPrivateToItsOwner(t *testing.T) {
	project := projectWithOrkaFolder(t)
	take(t, project)

	info, err := os.Lstat(filepath.Join(project, ".orka", "lock"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("lock file mode = %v, %v, want 0600", info.Mode().Perm(), err)
	}
}

// TestALockFileThatIsASymlinkIsRefused proves that a committed symlink cannot make orka write outside the project.
func TestALockFileThatIsASymlinkIsRefused(t *testing.T) {
	project := projectWithOrkaFolder(t)
	target := filepath.Join(t.TempDir(), "zshrc")
	if err := os.WriteFile(target, []byte("keep me\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(project, ".orka", "lock")); err != nil {
		t.Fatal(err)
	}

	_, err := lock.Take(project)

	content, _ := os.ReadFile(target)
	if err == nil || !strings.Contains(err.Error(), "symlink") || string(content) != "keep me\n" {
		t.Fatalf("Take error = %v, target = %q", err, content)
	}
}

// TestALockFileThatGitTracksIsRefused proves that orka will not lock a file that every clone shares.
func TestALockFileThatGitTracksIsRefused(t *testing.T) {
	project := projectWithOrkaFolder(t)
	if err := os.WriteFile(filepath.Join(project, ".orka", "lock"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"init", "-q"}, {"add", ".orka/lock"}} {
		if output, err := exec.Command("git", append([]string{"-C", project}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, output)
		}
	}

	_, err := lock.Take(project)

	if err == nil || !strings.Contains(err.Error(), "git tracks .orka/lock") {
		t.Fatalf("Take error = %v", err)
	}
}

// TestALockFileInAGitRepoThatDoesNotTrackItIsTaken proves that the git check passes for an ignored lock.
func TestALockFileInAGitRepoThatDoesNotTrackItIsTaken(t *testing.T) {
	project := projectWithOrkaFolder(t)
	if output, err := exec.Command("git", "-C", project, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v: %s", err, output)
	}

	take(t, project)
}

// TestAFolderThatLooksLikeARepoCannotRunACommand proves that the git check ignores a pushed repo config.
func TestAFolderThatLooksLikeARepoCannotRunACommand(t *testing.T) {
	source := t.TempDir()
	marker := filepath.Join(t.TempDir(), "ran")
	commands := [][]string{
		{"-C", source, "init", "-q"},
		{"-C", source, "add", "--", "."},
		{"-C", source, "config", "core.fsmonitor", "touch " + marker + "; false"},
		{"-C", source, "config", "core.worktree", "."},
	}
	if err := os.WriteFile(filepath.Join(source, "file"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range commands {
		if output, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, output)
		}
	}
	project := projectWithOrkaFolder(t)
	if output, err := exec.Command("cp", "-R", filepath.Join(source, ".git")+"/.", project).CombinedOutput(); err != nil {
		t.Fatalf("cp: %v: %s", err, output)
	}

	take(t, project)

	if _, err := os.Lstat(marker); err == nil {
		t.Fatal("the git check ran the command from the pushed config")
	}
}
