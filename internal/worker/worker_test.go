package worker_test

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jasondilworth56/orka/internal/worker"
)

// waitForExit returns the next Exit, or fails the test after a while.
func waitForExit(t *testing.T, exits <-chan worker.Exit) worker.Exit {
	t.Helper()
	select {
	case exit := <-exits:
		return exit
	case <-time.After(10 * time.Second):
		t.Fatal("no Exit came")
	}
	return worker.Exit{}
}

// groupIsAlive reports whether any process in the group still runs.
func groupIsAlive(pid int) bool {
	return syscall.Kill(-pid, 0) == nil
}

// TestTheCommandRunsInTheProjectWithItsRunAndProject proves what a command can see when orka starts it.
func TestTheCommandRunsInTheProjectWithItsRunAndProject(t *testing.T) {
	project := t.TempDir()
	log, err := worker.OpenLog(project, "fix/build-1")
	if err != nil {
		t.Fatal(err)
	}
	exits := make(chan worker.Exit, 1)
	program := worker.Program{Command: `echo "$ORKA_RUN $ORKA_PROJECT $(pwd -P)"`, ProjectFolder: project}

	if _, err := program.Start("fix/build-1", log, exits); err != nil {
		t.Fatal(err)
	}
	_ = log.Close()
	exit := waitForExit(t, exits)

	content, readErr := os.ReadFile(filepath.Join(project, ".orka", "logs", "fix", "build-1.log"))
	realProject, _ := filepath.EvalSymlinks(project)
	if exit.RunID != "fix/build-1" || exit.Err != nil || readErr != nil ||
		strings.TrimSpace(string(content)) != "fix/build-1 "+project+" "+realProject {
		t.Fatalf("exit = %+v, log = %q, %v", exit, content, readErr)
	}
}

// TestTheLogFileIsPrivate proves that another local user cannot read what a command printed.
func TestTheLogFileIsPrivate(t *testing.T) {
	project := t.TempDir()
	log, err := worker.OpenLog(project, "fix/build-1")
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()

	info, err := log.Stat()
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %v, %v", info.Mode(), err)
	}
}

// TestAnExitWithNoReportNamesTheExitCode proves the failure text of a command that fails.
func TestAnExitWithNoReportNamesTheExitCode(t *testing.T) {
	exits := make(chan worker.Exit, 1)
	if _, err := (worker.Program{Command: "exit 3", ProjectFolder: t.TempDir()}).Start("fix/build-1", nil, exits); err != nil {
		t.Fatal(err)
	}

	exit := waitForExit(t, exits)

	if exit.Describe() != "the process exited with code 3 and gave no report" {
		t.Fatalf("Describe = %q", exit.Describe())
	}
}

// TestStopEndsAGroupThatIgnoresSIGTERM proves that no process of a Run lives on after orka stops it.
func TestStopEndsAGroupThatIgnoresSIGTERM(t *testing.T) {
	exits := make(chan worker.Exit)
	process, err := (worker.Program{Command: "trap '' TERM; sleep 60 & sleep 60", ProjectFolder: t.TempDir()}).Start("fix/build-1", nil, exits)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)

	stopped := make(chan struct{})
	go func() {
		process.Stop()
		close(stopped)
	}()

	select {
	case <-stopped:
	case <-time.After(worker.StopGrace + 5*time.Second):
		t.Fatal("Stop did not return, although nobody reads the exits channel")
	}
	if groupIsAlive(process.PID()) {
		t.Fatal("a process of the group is still alive")
	}
}

// TestKillGroupEndsAGroupFromAnEarlierCopy proves that a process left by a crashed orka is ended at the next start.
func TestKillGroupEndsAGroupFromAnEarlierCopy(t *testing.T) {
	exits := make(chan worker.Exit, 1)
	process, err := (worker.Program{Command: "sleep 60", ProjectFolder: t.TempDir()}).Start("fix/build-1", nil, exits)
	if err != nil {
		t.Fatal(err)
	}

	worker.KillGroup(process.PID())

	waitForExit(t, exits)
	if groupIsAlive(process.PID()) {
		t.Fatal("the group is still alive")
	}
}

// TestLoadPIDsSkipsALineThatCouldSignalTheWrongProcesses proves that a broken PID file cannot become kill(-1).
func TestLoadPIDsSkipsALineThatCouldSignalTheWrongProcesses(t *testing.T) {
	project := t.TempDir()
	if err := os.Mkdir(filepath.Join(project, ".orka"), 0o750); err != nil {
		t.Fatal(err)
	}
	content := "fix/build-1 4294967297\nfix/build-2 1\n../x/build-1 500\nfix/build-3 -5\nfix/build-4 123\n"
	if err := os.WriteFile(filepath.Join(project, ".orka", "pids"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	pids, err := worker.LoadPIDs(project)

	if err != nil || len(pids) != 1 || pids["fix/build-4"] != 123 {
		t.Fatalf("pids = %v, %v", pids, err)
	}
}

// TestSavedPIDsComeBackAndThePIDFileIsPrivate proves the round trip of the local PID file.
func TestSavedPIDsComeBackAndThePIDFileIsPrivate(t *testing.T) {
	project := t.TempDir()

	if err := worker.SavePIDs(project, map[string]int{"fix/build-1": 4242}); err != nil {
		t.Fatal(err)
	}

	pids, err := worker.LoadPIDs(project)
	info, statErr := os.Stat(filepath.Join(project, ".orka", "pids"))
	if err != nil || pids["fix/build-1"] != 4242 || statErr != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("pids = %v, %v, mode = %v, %v", pids, err, info, statErr)
	}
}
