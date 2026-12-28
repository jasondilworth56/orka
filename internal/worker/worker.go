// Package worker starts and stops the process of a Program Worker.
package worker

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"sync"
	"syscall"
	"time"

	"github.com/jasondilworth56/orka/internal/run"
	"github.com/jasondilworth56/orka/internal/safefile"
)

// RunVariable and ProjectVariable name the environment variables that tell a command its Run and its project.
const (
	RunVariable     = "ORKA_RUN"
	ProjectVariable = "ORKA_PROJECT"
)

// StopGrace is how long a process group has after SIGTERM before it gets SIGKILL.
const StopGrace = 5 * time.Second

// LogsFolder holds the log files of Runs. orka refuses to start if git tracks it.
const LogsFolder = ".orka/logs"

// Program is a Program Worker that runs one shell command in the project folder.
type Program struct {
	Command       string
	ProjectFolder string
}

// Exit says that the process of a Run ended.
type Exit struct {
	RunID string
	// Err is what exec.Cmd.Wait returned.
	Err error
}

// Process is the running process group of one Run.
type Process struct {
	pid      int
	done     chan struct{}
	stopping chan struct{}
	stopOnce sync.Once
}

// Start runs the command with sh -c in a new process group, so that Stop can end every process that it starts.
// The command finds its Run in ORKA_RUN and the project in ORKA_PROJECT. Its output goes to log, or nowhere if log is nil.
// When the process ends, Start sends one Exit, unless Stop was called first.
func (program Program) Start(runID string, log *os.File, exits chan<- Exit) (*Process, error) {
	command := exec.Command("sh", "-c", program.Command) //nolint:gosec // Running the command from the Project Settings is what a Program Worker does.
	command.Dir = program.ProjectFolder
	command.Env = append(os.Environ(), RunVariable+"="+runID, ProjectVariable+"="+program.ProjectFolder)
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if log != nil {
		command.Stdout, command.Stderr = log, log
	}
	if err := command.Start(); err != nil {
		return nil, fmt.Errorf("cannot start the command: %w", err)
	}

	process := &Process{pid: command.Process.Pid, done: make(chan struct{}), stopping: make(chan struct{})}
	go func() {
		err := command.Wait()
		close(process.done)
		// Stop marks the process as stopping before it signals it, so this check sees a stop that ended the process.
		select {
		case <-process.stopping:
			return
		default:
		}
		select {
		case exits <- Exit{RunID: runID, Err: err}:
		case <-process.stopping:
		}
	}()
	return process, nil
}

// PID gives the process group ID, which is also the PID of the sh process.
func (process *Process) PID() int {
	return process.pid
}

// Stop sends SIGTERM to the process group, and SIGKILL after StopGrace. It returns when the sh process has ended.
func (process *Process) Stop() {
	process.stopOnce.Do(func() { close(process.stopping) })
	_ = syscall.Kill(-process.pid, syscall.SIGTERM)
	select {
	case <-process.done:
	case <-time.After(StopGrace):
	}
	// A process in the group can ignore SIGTERM after sh ends, so the group always gets SIGKILL.
	_ = syscall.Kill(-process.pid, syscall.SIGKILL)
	<-process.done
	waitForGroupToEnd(process.pid, time.Second)
}

// waitForGroupToEnd returns when no process of the group is left, or after limit.
// A signal arrives after kill returns, so a process can still be in the group for a moment.
func waitForGroupToEnd(pid int, limit time.Duration) {
	for deadline := time.Now().Add(limit); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if syscall.Kill(-pid, 0) != nil {
			return
		}
	}
}

// Kill sends SIGKILL to the process group at once, for when orka must stop with no wait.
func (process *Process) Kill() {
	_ = syscall.Kill(-process.pid, syscall.SIGKILL)
}

// KillGroup ends a process group that an earlier copy of orka started, with SIGTERM, then SIGKILL after StopGrace.
// The kernel can give the number to a new process group after the old one ends, so orka calls it only with a PID from PIDsPath.
func KillGroup(pid int) {
	if !validPID(pid) || syscall.Kill(-pid, 0) != nil {
		return
	}
	_ = syscall.Kill(-pid, syscall.SIGTERM)
	for deadline := time.Now().Add(StopGrace); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if syscall.Kill(-pid, 0) != nil {
			return
		}
	}
	_ = syscall.Kill(-pid, syscall.SIGKILL)
	waitForGroupToEnd(pid, time.Second)
}

// Describe gives the reason for a Failed Run whose process ended with no report.
func (exit Exit) Describe() string {
	var exitError *exec.ExitError
	var fromTab tabExit
	switch {
	case errors.As(exit.Err, &fromTab):
		return fmt.Sprintf("the agent exited with code %d and gave no report", fromTab.code)
	case errors.Is(exit.Err, errTabClosed):
		return "the tab of the agent closed, and the agent gave no report"
	case exit.Err == nil:
		return "the process exited with code 0 and gave no report"
	case errors.As(exit.Err, &exitError) && exitError.ExitCode() >= 0:
		return fmt.Sprintf("the process exited with code %d and gave no report", exitError.ExitCode())
	case errors.As(exit.Err, &exitError):
		return "the process was stopped by a signal (" + exitError.String() + ") and gave no report"
	}
	return "the process ended with an error and gave no report: " + exit.Err.Error()
}

// OpenLog opens the log file of a Run in .orka/logs, at mode 0600, because a command can print a secret.
func OpenLog(projectFolder, runID string) (*os.File, error) {
	relative, err := run.FilePath(runID, ".log")
	if err != nil {
		return nil, err
	}
	logPath := LogsFolder + "/" + relative
	if err := safefile.MakeFolders(projectFolder, path.Dir(logPath)); err != nil {
		return nil, fmt.Errorf("%s: %w", path.Dir(logPath), err)
	}
	file, err := safefile.Open(projectFolder, logPath, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", logPath, err)
	}
	// The file can already exist at a wider mode, such as from a checkout.
	if err := file.Chmod(0o600); err != nil {
		_ = file.Close()
		return nil, fmt.Errorf("%s: %w", logPath, err)
	}
	return file, nil
}
