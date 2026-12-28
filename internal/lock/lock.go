// Package lock stops two copies of orka from running in one project folder.
package lock

import (
	"errors"
	"fmt"
	"os"
	"path"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/jasondilworth56/orka/internal/gittrack"
	"github.com/jasondilworth56/orka/internal/safefile"
)

const lockPath = ".orka/lock"

// HeldError says that another copy of orka holds the lock.
type HeldError struct {
	// PID is the process of the other copy, or 0 if the lock file holds no PID.
	PID int
}

// Error gives the message that a person sees when orka refuses to start.
func (heldError *HeldError) Error() string {
	if heldError.PID == 0 {
		return "orka is already running in this folder (PID unknown)"
	}
	return fmt.Sprintf("orka is already running in this folder (PID %d)", heldError.PID)
}

// Lock is the held lock of one project folder. The kernel releases it if the process stops.
type Lock struct {
	file *os.File
}

// Take locks .orka/lock in projectFolder and writes this process's PID into it.
// It returns a HeldError if another copy holds the lock.
func Take(projectFolder string) (*Lock, error) {
	if gittrack.Tracked(projectFolder, lockPath) {
		return nil, fmt.Errorf("git tracks %s: run git rm --cached %s and add it to .gitignore", lockPath, lockPath)
	}
	// No O_TRUNC: a copy that fails to get the lock must not erase the PID of the copy that holds it.
	file, err := safefile.Open(projectFolder, lockPath, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", lockPath, err)
	}

	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		defer file.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, &HeldError{PID: readPID(file)}
		}
		return nil, fmt.Errorf("%s: cannot lock: %w", lockPath, err)
	}

	writePID(file)
	return &Lock{file: file}, nil
}

// Release releases the lock. It keeps the file, because another copy could already have it open.
func (lock *Lock) Release() error {
	return lock.file.Close()
}

// readPID reads the PID of the copy that holds the lock, or 0 if the file holds no PID.
func readPID(file *os.File) int {
	content := make([]byte, 32)
	count, _ := file.ReadAt(content, 0)
	pid, err := strconv.Atoi(strings.TrimSpace(string(content[:count])))
	if err != nil {
		return 0
	}
	return pid
}

// writePID replaces the content of the lock file with this process's PID.
// The PID is only for the refusal message, so a failed write does not stop orka.
func writePID(file *os.File) {
	if err := file.Truncate(0); err != nil {
		return
	}
	_, _ = file.WriteAt([]byte(strconv.Itoa(os.Getpid())+"\n"), 0)
}

// Wait takes an flock on the local file at relativePath, and tries again until wait has passed.
// It returns the function that releases the lock. Readers that check and then write hold it, so that two
// writers on this machine cannot write over each other's change.
func Wait(projectFolder, relativePath string, wait time.Duration) (func(), error) {
	if err := safefile.MakeFolders(projectFolder, path.Dir(relativePath)); err != nil {
		return nil, fmt.Errorf("%s: %w", path.Dir(relativePath), err)
	}
	file, err := safefile.Open(projectFolder, relativePath, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", relativePath, err)
	}
	if err := FlockWait(file, wait); err != nil {
		_ = file.Close()
		return nil, fmt.Errorf("%s: %w", relativePath, err)
	}
	return func() { _ = file.Close() }, nil
}

// LockWait is how long a Source waits for the lock of a Run Record before it gives up.
const LockWait = 10 * time.Second

// FlockWait takes an exclusive flock on an open file or folder, and tries again until wait has passed.
func FlockWait(file *os.File, wait time.Duration) error {
	for deadline := time.Now().Add(wait); ; time.Sleep(20 * time.Millisecond) {
		err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) || time.Now().After(deadline) {
			return fmt.Errorf("cannot lock: %w", err)
		}
	}
}
