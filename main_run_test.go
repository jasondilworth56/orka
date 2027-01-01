package main_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jasondilworth56/orka/internal/testproject"
)

// settingsWithCommand gives valid settings with one build Step whose Worker runs command.
func settingsWithCommand(command string, extra string) string {
	return "version: 1\n" + extra + "source:\n  kind: markdown\nworkers:\n  script:\n    kind: program\n    command: '" +
		strings.ReplaceAll(command, "'", "''") + "'\nsteps:\n  - name: build\n    worker: script\n"
}

// reportCommand gives the shell command that runs the orka report of these tests.
func reportCommand(args string) string {
	return `"` + orkaBinary + `" report ` + args
}

// waitForLine reads lines until one contains want, and fails the test if none comes within fifteen seconds.
func (orka *runningOrka) waitForLine(t *testing.T, want string) string {
	t.Helper()
	var seen []string
	deadline := time.After(15 * time.Second)
	for {
		select {
		case line, open := <-orka.lines:
			if !open {
				t.Fatalf("orka stopped before %q; lines %q, stderr %q", want, seen, orka.stderr.String())
			}
			if strings.Contains(line, want) {
				return line
			}
			seen = append(seen, line)
		case <-deadline:
			t.Fatalf("no line with %q within fifteen seconds; lines %q", want, seen)
		}
	}
}

// linesFor returns every line that orka prints within the duration.
func (orka *runningOrka) linesFor(duration time.Duration) []string {
	var lines []string
	deadline := time.After(duration)
	for {
		select {
		case line, open := <-orka.lines:
			if !open {
				return lines
			}
			lines = append(lines, line)
		case <-deadline:
			return lines
		}
	}
}

// runReport runs orka report in folder with the extra environment, and returns its stdout, its stderr and its exit code.
func runReport(t *testing.T, folder string, environment []string, args ...string) (string, string, int) {
	t.Helper()
	return runOrka(t, folder, environment, append([]string{"report"}, args...)...)
}

// runOrka runs orka with args in folder with the extra environment, and returns its stdout, its stderr and its exit code.
func runOrka(t *testing.T, folder string, environment []string, args ...string) (string, string, int) {
	t.Helper()
	command := exec.Command(orkaBinary, args...)
	command.Dir = folder
	// Remove the variables, rather than empty them, because an empty ORKA_RUN still counts as a Worker.
	for _, variable := range os.Environ() {
		if !strings.HasPrefix(variable, "ORKA_RUN=") && !strings.HasPrefix(variable, "ORKA_PROJECT=") {
			command.Env = append(command.Env, variable)
		}
	}
	command.Env = append(command.Env, environment...)
	var stdout, stderr strings.Builder
	command.Stdout, command.Stderr = &stdout, &stderr
	err := command.Run()
	var exitError *exec.ExitError
	if errors.As(err, &exitError) {
		return stdout.String(), stderr.String(), exitError.ExitCode()
	}
	if err != nil {
		t.Fatal(err)
	}
	return stdout.String(), stderr.String(), 0
}

// readFile returns the content of a file in the project.
func readFile(t *testing.T, folder, name string) string {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(folder, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}

const runningRecord = "---\nversion: 1\nworker: script\nstate: running\nstarted: 2026-12-28T10:00:00Z\n---\n"

// TestAReadyTaskGoesThroughOneStepToDoneWithAScriptWorker proves the goal of the first Run, from start to end.
func TestAReadyTaskGoesThroughOneStepToDoneWithAScriptWorker(t *testing.T) {
	folder := project(t, settingsWithCommand(reportCommand(`--outcome done --summary "All good."`), ""),
		map[string]string{"fix.md": "---\ntitle: Fix it\n---\nThe body.\n"})
	orka := start(t, folder)

	orka.waitForLine(t, "Task changed: fix (In Progress) Fix it")
	orka.waitForLine(t, "Run started: fix/build-1 (build by script)")
	orka.waitForLine(t, "Run ended: fix/build-1 (Done: done) All good.")
	orka.waitForLine(t, "Task changed: fix (Done) Fix it")

	if content := readFile(t, folder, ".tasks/fix.md"); content != "---\ntitle: Fix it\nstate: done\n---\nThe body.\n" {
		t.Fatalf("Task file = %q", content)
	}
	testproject.AssertContains(t, readFile(t, folder, ".tasks/.runs/fix/build-1.md"), "version: 3\n", "state: done\n", "outcome: done\n", "All good.\n")
}

// TestAReadyTaskGoesThroughTwoStepsInOrderToDone proves that a Step that needs another starts after it, from start to end.
func TestAReadyTaskGoesThroughTwoStepsInOrderToDone(t *testing.T) {
	settingsText := settingsWithCommand(reportCommand(`--outcome done --summary "All good."`), "") +
		"  - name: check\n    worker: script\n    needs: [build]\n"
	orka := start(t, project(t, settingsText, map[string]string{"fix.md": "---\ntitle: Fix it\n---\n"}))

	orka.waitForLine(t, "Run ended: fix/build-1 (Done: done) All good.")
	orka.waitForLine(t, "Run started: fix/check-1 (check by script)")
	orka.waitForLine(t, "Run ended: fix/check-1 (Done: done) All good.")
	orka.waitForLine(t, "Task changed: fix (Done) Fix it")
}

// TestARunWithNoReportFailsAndItsTaskIsNotDone proves acceptance criterion 5.
func TestARunWithNoReportFailsAndItsTaskIsNotDone(t *testing.T) {
	orka := start(t, project(t, settingsWithCommand("exit 2", ""), map[string]string{"fix.md": "---\ntitle: Fix it\n---\n"}))

	orka.waitForLine(t, "Run ended: fix/build-1 (Failed) the process exited with code 2 and gave no report")
	orka.waitForLine(t, "Task changed: fix (Not Done: failed) Fix it")
}

// TestAReportedFailedOutcomeEndsTheRunAsDoneAndTheTaskAsNotDone proves decision F-a.
func TestAReportedFailedOutcomeEndsTheRunAsDoneAndTheTaskAsNotDone(t *testing.T) {
	orka := start(t, project(t, settingsWithCommand(reportCommand("--outcome failed"), ""), map[string]string{"fix.md": "---\ntitle: Fix it\n---\n"}))

	orka.waitForLine(t, "Run ended: fix/build-1 (Done: failed)")
	orka.waitForLine(t, "Task changed: fix (Not Done: failed) Fix it")
}

// TestAReportFromAnotherFolderFindsItsProject proves that a command that changes folder can still report.
func TestAReportFromAnotherFolderFindsItsProject(t *testing.T) {
	orka := start(t, project(t, settingsWithCommand("cd / && "+reportCommand("--outcome done"), ""), map[string]string{"fix.md": "---\n---\n"}))

	orka.waitForLine(t, "Task changed: fix (Done)")
}

// TestACrashedCopyLeavesNoWorkerAndTheNextStartBeginsANewRun proves that a restart ends the old Worker, keeps the Task
// In Progress, and starts a new Run of the same Step in place of the stopped one (ADR 0050).
func TestACrashedCopyLeavesNoWorkerAndTheNextStartBeginsANewRun(t *testing.T) {
	folder := project(t, settingsWithCommand("sleep 60", ""), map[string]string{"fix.md": "---\ntitle: Fix it\n---\n"})
	first := start(t, folder)
	first.waitForLine(t, "Run started: fix/build-1")
	// Wait until the PID is in the local PID file.
	time.Sleep(200 * time.Millisecond)
	if err := first.command.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = first.command.Wait()
	pid := pidIn(t, readFile(t, folder, ".orka/pids"))
	if syscall.Kill(-pid, 0) != nil {
		t.Fatal("the Worker died with orka, so this test proves nothing")
	}

	second := start(t, folder)
	second.waitForLine(t, "Run ended: fix/build-1 (Failed) orka stopped while the Run was running")
	second.waitForLine(t, "Run started: fix/build-2")

	for _, line := range second.linesFor(time.Second) {
		if strings.Contains(line, "Not Done") {
			t.Fatalf("the Task went Not Done: %q", line)
		}
	}
	if syscall.Kill(-pid, 0) == nil {
		t.Fatal("the Worker of the crashed copy is still alive")
	}
}

// pidIn reads the PID of the Run fix/build-1 from the content of the local PID file.
func pidIn(t *testing.T, record string) int {
	t.Helper()
	for _, line := range strings.Split(record, "\n") {
		if value, found := strings.CutPrefix(line, "fix/build-1 "); found {
			pid, err := strconv.Atoi(value)
			if err != nil {
				t.Fatal(err)
			}
			return pid
		}
	}
	t.Fatalf("no pid in %q", record)
	return 0
}

// TestAReportWhileOrkaIsNotRunningIsSettledAtTheNextStart proves acceptance criterion 4: orka report works with no loop.
func TestAReportWhileOrkaIsNotRunningIsSettledAtTheNextStart(t *testing.T) {
	folder := project(t, settingsWithCommand("sleep 60", ""), map[string]string{"fix.md": "---\ntitle: Fix it\nstate: in progress\n---\n"})
	testproject.WriteRunRecord(t, folder, "fix", "build-1.md", runningRecord)

	stdout, stderr, code := runReport(t, folder, nil, "--run", "fix/build-1", "--outcome", "done")
	if code != 0 || stdout != "orka: Run fix/build-1 ended with the outcome done\n" {
		t.Fatalf("report = %q, %q, %d", stdout, stderr, code)
	}

	orka := start(t, folder)
	orka.waitForLine(t, "Task changed: fix (Done) Fix it")
}

// TestAReportOnARunThatHasEndedIsRefused proves that a late report cannot change a Run that orka already ended.
func TestAReportOnARunThatHasEndedIsRefused(t *testing.T) {
	folder := project(t, validSettings, map[string]string{"fix.md": "---\n---\n"})
	testproject.WriteRunRecord(t, folder, "fix", "build-1.md", strings.Replace(runningRecord, "state: running\n", "state: failed\nfailure: x\n", 1))

	_, stderr, code := runReport(t, folder, []string{"ORKA_RUN=fix/build-1"}, "--outcome", "done")

	if code != 1 || stderr != "orka: the Run fix/build-1 has already ended (Failed): orka report ends only a Running Run or a waiting human Run\n" {
		t.Fatalf("report = %q, %d", stderr, code)
	}
}

// TestAReportOfAnOutcomeThatTheStepDoesNotHaveIsRefused proves that only a triage Step can split a Task.
func TestAReportOfAnOutcomeThatTheStepDoesNotHaveIsRefused(t *testing.T) {
	folder := project(t, settingsWithCommand("sleep 60", ""), map[string]string{"fix.md": "---\n---\n"})
	testproject.WriteRunRecord(t, folder, "fix", "build-1.md", runningRecord)

	_, stderr, code := runReport(t, folder, []string{"ORKA_RUN=fix/build-1"}, "--outcome", "split")

	if code != 1 || stderr != "orka: the Step build has no outcome split: use done or failed\n" {
		t.Fatalf("report = %q, %d", stderr, code)
	}
	if record := readFile(t, folder, ".tasks/.runs/fix/build-1.md"); record != runningRecord {
		t.Fatalf("the Run Record changed: %q", record)
	}
}

// TestAReportOfTheSkippedOutcomeIsRefused proves that no Worker can say that its own Step did not run.
func TestAReportOfTheSkippedOutcomeIsRefused(t *testing.T) {
	folder := project(t, settingsWithCommand("sleep 60", ""), map[string]string{"fix.md": "---\n---\n"})
	testproject.WriteRunRecord(t, folder, "fix", "build-1.md", runningRecord)

	_, stderr, code := runReport(t, folder, []string{"ORKA_RUN=fix/build-1"}, "--outcome", "skipped")

	if code != 1 || stderr != "orka: the Step build has no outcome skipped: use done or failed\n" {
		t.Fatalf("report = %q, %d", stderr, code)
	}
}

// withBuildOutcomes gives settings whose build Step lists its own Outcomes, approved and blocked.
func withBuildOutcomes() string {
	return settingsWithCommand("sleep 60", "") + "    outcomes:\n      - approved: next\n      - blocked\n"
}

// TestAReportOfAnOutcomeThatTheStepsSettingsDoNotListIsRefused proves that the settings list replaces the Step Kind defaults.
func TestAReportOfAnOutcomeThatTheStepsSettingsDoNotListIsRefused(t *testing.T) {
	folder := project(t, withBuildOutcomes(), map[string]string{"fix.md": "---\n---\n"})
	testproject.WriteRunRecord(t, folder, "fix", "build-1.md", runningRecord)

	_, stderr, code := runReport(t, folder, []string{"ORKA_RUN=fix/build-1"}, "--outcome", "done")

	if code != 1 || stderr != "orka: the Step build has no outcome done: use approved, blocked or failed\n" {
		t.Fatalf("report = %q, %d", stderr, code)
	}
}

// TestAReportOfAnOutcomeFromTheStepsSettingsListIsAccepted proves that a Step's own Outcome ends its Run.
func TestAReportOfAnOutcomeFromTheStepsSettingsListIsAccepted(t *testing.T) {
	folder := project(t, withBuildOutcomes(), map[string]string{"fix.md": "---\n---\n"})
	testproject.WriteRunRecord(t, folder, "fix", "build-1.md", runningRecord)

	stdout, stderr, code := runReport(t, folder, []string{"ORKA_RUN=fix/build-1"}, "--outcome", "approved")

	if code != 0 || stdout != "orka: Run fix/build-1 ended with the outcome approved\n" {
		t.Fatalf("report = %q, %q, %d", stdout, stderr, code)
	}
}

// TestAReportOfFailedIsAcceptedOnAStepWhoseListDoesNotNameIt proves that orka adds failed to each Step's list.
func TestAReportOfFailedIsAcceptedOnAStepWhoseListDoesNotNameIt(t *testing.T) {
	folder := project(t, withBuildOutcomes(), map[string]string{"fix.md": "---\n---\n"})
	testproject.WriteRunRecord(t, folder, "fix", "build-1.md", runningRecord)

	stdout, stderr, code := runReport(t, folder, []string{"ORKA_RUN=fix/build-1"}, "--outcome", "failed")

	if code != 0 || stdout != "orka: Run fix/build-1 ended with the outcome failed\n" {
		t.Fatalf("report = %q, %q, %d", stdout, stderr, code)
	}
}

// TestATriageRunCanReportSplit proves that the triage Step Kind gives its Step the Outcome split.
func TestATriageRunCanReportSplit(t *testing.T) {
	settingsText := strings.Replace(settingsWithCommand("sleep 60", ""), "  - name: build\n", "  - name: triage\n    kind: triage\n    worker: script\n  - name: build\n    needs: [triage]\n", 1)
	folder := project(t, settingsText, map[string]string{"fix.md": "---\n---\n"})
	testproject.WriteRunRecord(t, folder, "fix", "triage-1.md", runningRecord)

	stdout, stderr, code := runReport(t, folder, []string{"ORKA_RUN=fix/triage-1"}, "--outcome", "split")

	if code != 0 || stdout != "orka: Run fix/triage-1 ended with the outcome split\n" {
		t.Fatalf("report = %q, %q, %d", stdout, stderr, code)
	}
}

// withPullRequestStep gives valid settings with a build Step and a pull request Step that needs it.
func withPullRequestStep() string {
	return settingsWithCommand("sleep 60", "") + "  - name: pull-request\n    kind: pull-request\n    worker: script\n    needs: [build]\n"
}

// TestADonePullRequestRunWithNoLinkIsRefused proves that the Run Record of a done pull request Step always links the pull request.
func TestADonePullRequestRunWithNoLinkIsRefused(t *testing.T) {
	folder := project(t, withPullRequestStep(), map[string]string{"fix.md": "---\n---\n"})
	testproject.WriteRunRecord(t, folder, "fix", "pull-request-1.md", runningRecord)

	_, stderr, code := runReport(t, folder, []string{"ORKA_RUN=fix/pull-request-1"}, "--outcome", "done")

	if code != 1 || stderr != "orka: the Step pull-request opens a pull request: give its address with --link\n" {
		t.Fatalf("report = %q, %d", stderr, code)
	}
	if record := readFile(t, folder, ".tasks/.runs/fix/pull-request-1.md"); record != runningRecord {
		t.Fatalf("the Run Record changed: %q", record)
	}
}

// TestTheRunRecordOfAPullRequestRunLinksThePullRequest proves that the link of the report reaches the Run Record.
func TestTheRunRecordOfAPullRequestRunLinksThePullRequest(t *testing.T) {
	folder := project(t, withPullRequestStep(), map[string]string{"fix.md": "---\n---\n"})
	testproject.WriteRunRecord(t, folder, "fix", "pull-request-1.md", runningRecord)

	_, stderr, code := runReport(t, folder, []string{"ORKA_RUN=fix/pull-request-1"}, "--outcome", "done", "--link", "https://example.com/pull/7")

	if code != 0 {
		t.Fatalf("report = %q, %d", stderr, code)
	}
	testproject.AssertContains(t, readFile(t, folder, ".tasks/.runs/fix/pull-request-1.md"), "links:\n  - https://example.com/pull/7\n")
}

// TestAFailedPullRequestRunNeedsNoLink proves that a Worker that could not open the pull request can still report.
func TestAFailedPullRequestRunNeedsNoLink(t *testing.T) {
	folder := project(t, withPullRequestStep(), map[string]string{"fix.md": "---\n---\n"})
	testproject.WriteRunRecord(t, folder, "fix", "pull-request-1.md", runningRecord)

	_, stderr, code := runReport(t, folder, []string{"ORKA_RUN=fix/pull-request-1"}, "--outcome", "failed")

	if code != 0 {
		t.Fatalf("report = %q, %d", stderr, code)
	}
}

// TestABadReportNamesEveryProblem proves that orka report checks its input before it writes.
func TestABadReportNamesEveryProblem(t *testing.T) {
	folder := project(t, validSettings, map[string]string{"fix.md": "---\n---\n"})
	testproject.WriteRunRecord(t, folder, "fix", "build-1.md", runningRecord)

	_, stderr, code := runReport(t, folder, nil, "--run", "../fix/build-1", "--outcome", "changes needed", "--link", "javascript:alert(1)",
		"--summary", strings.Repeat("x", 64<<10+1))

	if code != 1 {
		t.Fatalf("exit code = %d", code)
	}
	for _, want := range []string{"not a Run ID", `outcome "changes needed" is not an Outcome name`, `link "javascript:alert(1)"`, "the maximum is 65536"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("stderr %q does not contain %q", stderr, want)
		}
	}
	if record := readFile(t, folder, ".tasks/.runs/fix/build-1.md"); record != runningRecord {
		t.Fatalf("the Run Record changed: %q", record)
	}
}

// TestAStepThatNamesAnUnknownWorkerIsRefusedAtStart proves acceptance criterion 1.
func TestAStepThatNamesAnUnknownWorkerIsRefusedAtStart(t *testing.T) {
	settingsText := strings.Replace(settingsWithCommand("true", ""), "worker: script", "worker: nobody", 1)

	if message := refusal(t, project(t, settingsText, nil)); message != "orka: .orka/settings.yaml: steps[0].worker \"nobody\" is not in workers\n" {
		t.Fatalf("stderr = %q", message)
	}
}

// TestTheIntervalSettingChangesHowOftenOrkaReadsTheSource proves acceptance criterion 9.
func TestTheIntervalSettingChangesHowOftenOrkaReadsTheSource(t *testing.T) {
	folder := project(t, "version: 1\ninterval: 5s\nsource:\n  kind: markdown\n", map[string]string{"a.md": "---\n---\n"})
	orka := start(t, folder)
	orka.waitForLine(t, "Task found: a")

	testproject.WriteTask(t, folder, "b.md", "---\n---\n")

	// With the default of 30 seconds, this line would not come within the fifteen seconds of waitForLine.
	orka.waitForLine(t, "Task found: b")
}

// TestDebugWritesTheOutputOfARunToAPrivateLogFile proves decision 19b.
func TestDebugWritesTheOutputOfARunToAPrivateLogFile(t *testing.T) {
	folder := project(t, settingsWithCommand("echo hello from the Worker; "+reportCommand("--outcome done"), "debug: true\n"), map[string]string{"fix.md": "---\n---\n"})
	orka := start(t, folder)
	orka.waitForLine(t, "Task changed: fix (Done)")

	logPath := filepath.Join(folder, ".orka", "logs", "fix", "build-1.log")
	info, err := os.Stat(logPath)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("log = %v, %v", info, err)
	}
	if content := readFile(t, folder, ".orka/logs/fix/build-1.log"); !strings.HasPrefix(content, "hello from the Worker\n") {
		t.Fatalf("log = %q", content)
	}
}

// TestASecondInterruptKillsAWorkerThatIgnoresTheFirst proves that a person can always stop orka and its Workers quickly.
func TestASecondInterruptKillsAWorkerThatIgnoresTheFirst(t *testing.T) {
	folder := project(t, settingsWithCommand("trap '' TERM; sleep 60", ""), map[string]string{"fix.md": "---\n---\n"})
	orka := start(t, folder)
	orka.waitForLine(t, "Run started: fix/build-1")
	time.Sleep(200 * time.Millisecond)
	pid := pidIn(t, readFile(t, folder, ".orka/pids"))

	began := time.Now()
	for range 2 {
		if err := orka.command.Process.Signal(os.Interrupt); err != nil {
			t.Fatal(err)
		}
		time.Sleep(100 * time.Millisecond)
	}
	orka.waitForLine(t, "Run ended: fix/build-1 (Failed) orka stopped while the Run was running")
	if err := orka.command.Wait(); err != nil {
		t.Fatalf("orka exit = %v", err)
	}

	if took := time.Since(began); took > 3*time.Second {
		t.Fatalf("orka took %v to stop", took)
	}
	if syscall.Kill(-pid, 0) == nil {
		t.Fatal("the Worker is still alive")
	}
}

// TestAReportOnARunRecordFromANewerOrkaChangesNothing proves that orka never writes a Run Record whose version it does not know.
func TestAReportOnARunRecordFromANewerOrkaChangesNothing(t *testing.T) {
	folder := project(t, validSettings, map[string]string{"fix.md": "---\n---\n"})
	newer := strings.Replace(runningRecord, "version: 1\n", "version: 4\n", 1)
	testproject.WriteRunRecord(t, folder, "fix", "build-1.md", newer)

	_, stderr, code := runReport(t, folder, []string{"ORKA_RUN=fix/build-1"}, "--outcome", "done")

	if code != 1 || !strings.Contains(stderr, "written by a newer orka (version 4): upgrade orka") {
		t.Fatalf("report = %q, %d", stderr, code)
	}
	if record := readFile(t, folder, ".tasks/.runs/fix/build-1.md"); record != newer {
		t.Fatalf("the Run Record changed: %q", record)
	}
}

// TestAReportWithTooManyOrTooLongLinksIsRefused proves that a report cannot make a Run Record that orka can no longer read.
func TestAReportWithTooManyOrTooLongLinksIsRefused(t *testing.T) {
	folder := project(t, validSettings, map[string]string{"fix.md": "---\n---\n"})
	testproject.WriteRunRecord(t, folder, "fix", "build-1.md", runningRecord)
	args := []string{"--run", "fix/build-1", "--outcome", "done", "--link", "https://example.com/" + strings.Repeat("x", 2<<10)}
	for range 20 {
		args = append(args, "--link", "https://example.com/")
	}

	_, stderr, code := runReport(t, folder, nil, args...)

	if code != 1 || !strings.Contains(stderr, "the report has 21 links: the maximum is 20") || !strings.Contains(stderr, "the maximum is 2048") {
		t.Fatalf("report = %q, %d", stderr, code)
	}
}

// TestAPrivateFileThatGitTracksIsRefused proves that the logs, the PIDs and the prompts, which can hold secrets, cannot come from or go into a commit unseen.
func TestAPrivateFileThatGitTracksIsRefused(t *testing.T) {
	for _, private := range []string{".orka/logs/fix/build-1.log", ".orka/pids", ".orka/run-prompts/fix/build-1.md"} {
		t.Run(private, func(t *testing.T) {
			folder := project(t, validSettings, nil)
			if err := os.MkdirAll(filepath.Join(folder, filepath.Dir(private)), 0o750); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(folder, private), nil, 0o600); err != nil {
				t.Fatal(err)
			}
			testproject.Git(t, folder, "init", "-q")
			testproject.Git(t, folder, "add", private)

			if message := refusal(t, folder); !strings.Contains(message, "git tracks .orka/") {
				t.Fatalf("stderr = %q", message)
			}
		})
	}
}
