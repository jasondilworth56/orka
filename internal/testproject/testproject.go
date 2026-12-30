// Package testproject makes project folders for tests. Only tests import it.
package testproject

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// WithTasks makes a project folder with a .tasks folder that holds the given files.
func WithTasks(t *testing.T, files map[string]string) string {
	t.Helper()
	project := t.TempDir()
	if err := os.Mkdir(filepath.Join(project, ".tasks"), 0o750); err != nil {
		t.Fatal(err)
	}
	for name, content := range files {
		WriteTask(t, project, name, content)
	}
	return project
}

// WriteTask writes one file in the Tasks folder in one step, so a loop pass never sees it half written.
func WriteTask(t *testing.T, project, name, content string) {
	t.Helper()
	temporary := filepath.Join(project, ".tasks", ".writing-"+name)
	if err := os.WriteFile(temporary, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(temporary, filepath.Join(project, ".tasks", name)); err != nil {
		t.Fatal(err)
	}
}

// WriteSettings writes .orka/settings.yaml in the project, and makes .orka if it is missing.
func WriteSettings(t *testing.T, project, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(project, ".orka"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, ".orka", "settings.yaml"), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// AssertContains fails the test if the text does not contain each of the wanted parts.
func AssertContains(t *testing.T, text string, wanted ...string) {
	t.Helper()
	for _, part := range wanted {
		if !strings.Contains(text, part) {
			t.Errorf("%q does not contain %q", text, part)
		}
	}
}

// WriteRunRecord writes a Run Record by hand, as a person, a pushed commit or an earlier copy of orka could leave it.
func WriteRunRecord(t *testing.T, project, taskID, name, content string) {
	t.Helper()
	folder := filepath.Join(project, ".tasks", ".runs", taskID)
	if err := os.MkdirAll(folder, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, name), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// Git runs git in the project and fails the test if git fails.
func Git(t *testing.T, project string, args ...string) {
	t.Helper()
	if output, err := exec.Command("git", append([]string{"-C", project}, args...)...).CombinedOutput(); err != nil { //nolint:gosec // Only tests call it, with their own arguments.
		t.Fatalf("git %v: %v: %s", args, err, output)
	}
}

var (
	fakeRexOnce   sync.Once
	fakeRexFolder string
	fakeRexError  error
)

// FakeRex puts a fake rex first on PATH for the test, and returns the folder where it keeps its tabs.
// It builds fakerex once for each test binary.
func FakeRex(t *testing.T) string {
	t.Helper()
	fakeRexOnce.Do(func() {
		fakeRexFolder, fakeRexError = os.MkdirTemp("", "orka-fakerex-")
		if fakeRexError != nil {
			return
		}
		_, here, _, _ := runtime.Caller(0)
		source := filepath.Join(filepath.Dir(here), "..", "testtools", "fakerex")
		output, err := exec.Command("go", "build", "-o", filepath.Join(fakeRexFolder, "rex"), source).CombinedOutput() //nolint:gosec // Only tests build fakerex, from this repo.
		if err != nil {
			fakeRexError = fmt.Errorf("go build fakerex: %w: %s", err, output)
		}
	})
	if fakeRexError != nil {
		t.Fatal(fakeRexError)
	}
	state := t.TempDir()
	// Cleanups run last first, so this one ends every fake tab before the folder above is removed.
	t.Cleanup(func() { killFakeTabs(state) })
	t.Setenv("PATH", fakeRexFolder+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("FAKE_REX_DIR", state)
	return state
}

// killFakeTabs ends the program of each fake tab that is still open, and waits until each one has ended.
func killFakeTabs(state string) {
	pidFiles, _ := filepath.Glob(filepath.Join(state, "*.pid"))
	for _, pidFile := range pidFiles {
		content, err := os.ReadFile(pidFile) //nolint:gosec // The file is in the test's own folder.
		if err != nil {
			continue
		}
		pid, err := strconv.Atoi(string(content))
		if err != nil {
			continue
		}
		_ = syscall.Kill(-pid, syscall.SIGKILL)
		for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline) && syscall.Kill(-pid, 0) == nil; time.Sleep(10 * time.Millisecond) {
		}
	}
}

// FakeClaude writes an executable stand-in for claude that runs script with sh, and returns its path.
func FakeClaude(t *testing.T, script string) string {
	t.Helper()
	return FakeHarness(t, "claude", script)
}

// FakeHarness writes an executable stand-in for the named program that runs script with sh, and returns its path.
func FakeHarness(t *testing.T, program, script string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), program)
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+script+"\n"), 0o700); err != nil { //nolint:gosec // The fake must be executable.
		t.Fatal(err)
	}
	return path
}

// GitRepo makes the project a git repo with one empty commit on main, so an agent Run can have a Task Branch.
func GitRepo(t *testing.T, project string) {
	t.Helper()
	Git(t, project, "init", "--quiet", "--initial-branch=main")
	Git(t, project, "-c", "user.name=orka", "-c", "user.email=orka@example.com", "-c", "commit.gpgsign=false",
		"commit", "--quiet", "--allow-empty", "--message", "start")
}
