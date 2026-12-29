package main_test

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jasondilworth56/orka/internal/settings"
	"github.com/jasondilworth56/orka/internal/testproject"
	"github.com/jasondilworth56/orka/internal/usersettings"
)

// orkaBinary is the orka binary that TestMain builds once for every test.
var orkaBinary string

func TestMain(m *testing.M) {
	folder, err := os.MkdirTemp("", "orka-test-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	orkaBinary = filepath.Join(folder, "orka")
	// Keep every test away from the User Settings of the person who runs the tests.
	if err := os.Setenv("ORKA_HOME", filepath.Join(folder, "home")); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if output, err := exec.Command("go", "build", "-o", orkaBinary, ".").CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "go build: %v\n%s", err, output)
		os.Exit(1)
	}
	code := m.Run()
	_ = os.RemoveAll(folder)
	os.Exit(code)
}

const validSettings = "version: 1\nsource:\n  kind: markdown\n"

// project makes a project folder with the given settings text and Task files.
func project(t *testing.T, settingsText string, tasks map[string]string) string {
	t.Helper()
	folder := testproject.WithTasks(t, tasks)
	testproject.WriteSettings(t, folder, settingsText)
	return folder
}

// refusal runs orka in the folder, which must refuse to start, and returns its stderr.
func refusal(t *testing.T, folder string, args ...string) string {
	t.Helper()
	command := exec.Command(orkaBinary, args...)
	command.Dir = folder
	var stdout, stderr strings.Builder
	command.Stdout, command.Stderr = &stdout, &stderr

	err := command.Run()

	var exitError *exec.ExitError
	if !errors.As(err, &exitError) || exitError.ExitCode() != 1 {
		t.Fatalf("orka exit = %v, want exit code 1 (stderr %q)", err, stderr.String())
	}
	if stdout.Len() != 0 {
		t.Fatalf("a refusal printed to stdout: %q", stdout.String())
	}
	return stderr.String()
}

// runningOrka is a copy of orka that runs in the background of a test.
type runningOrka struct {
	command *exec.Cmd
	lines   chan string
	stderr  *strings.Builder
}

// start allows the commands of the project, then starts orka in the folder. The test kills it when it ends, if it still runs.
func start(t *testing.T, folder string) *runningOrka {
	t.Helper()
	allowCommands(t, folder)
	return startWithAnswer(t, folder, "")
}

// allowCommands adds the command of each program Worker of the project to allowed.yaml, as a yes from the person does.
// It does nothing if the settings are not valid, so a test can still start orka to see the refusal.
func allowCommands(t *testing.T, folder string) {
	t.Helper()
	loaded, err := settings.Load(folder)
	if err != nil {
		return
	}
	var hashes []string
	for _, worker := range loaded.Workers {
		if worker.Kind == "program" {
			hashes = append(hashes, usersettings.CommandHash(folder, worker.Command))
		}
	}
	home, err := usersettings.Folder()
	if err != nil {
		t.Fatal(err)
	}
	if err := usersettings.AllowCommands(home, hashes); err != nil {
		t.Fatal(err)
	}
}

// startWithAnswer starts orka in the folder with answer on stdin. The test kills it when it ends, if it still runs.
func startWithAnswer(t *testing.T, folder, answer string) *runningOrka {
	t.Helper()
	command := exec.Command(orkaBinary)
	command.Dir = folder
	command.Stdin = strings.NewReader(answer)
	stdout, err := command.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	stderr := &strings.Builder{}
	command.Stderr = stderr
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	lines := make(chan string, 100)
	go func() {
		scanner := bufio.NewScanner(stdout)
		for scanner.Scan() {
			lines <- scanner.Text()
		}
		close(lines)
	}()
	t.Cleanup(func() {
		_ = command.Process.Kill()
		_ = command.Wait()
	})
	return &runningOrka{command: command, lines: lines, stderr: stderr}
}

// nextLine waits up to five seconds for the next line on stdout.
func (orka *runningOrka) nextLine(t *testing.T) string {
	t.Helper()
	select {
	case line, open := <-orka.lines:
		if !open {
			t.Fatalf("orka stopped (stderr %q)", orka.stderr.String())
		}
		return line
	case <-time.After(5 * time.Second):
		t.Fatalf("no line from orka within five seconds (stderr %q)", orka.stderr.String())
	}
	return ""
}

// stop sends SIGINT to orka and returns its exit code.
func (orka *runningOrka) stop(t *testing.T) int {
	t.Helper()
	if err := orka.command.Process.Signal(os.Interrupt); err != nil {
		t.Fatal(err)
	}
	for range orka.lines {
	}
	err := orka.command.Wait()
	var exitError *exec.ExitError
	if errors.As(err, &exitError) {
		return exitError.ExitCode()
	}
	if err != nil {
		t.Fatal(err)
	}
	return 0
}

var eventLine = regexp.MustCompile(`^\d\d:\d\d:\d\d [A-Z][a-z ]+: `)

// TestOrkaPrintsOneLineForEachTaskWithItsState proves acceptance criterion 1.
func TestOrkaPrintsOneLineForEachTaskWithItsState(t *testing.T) {
	folder := project(t, validSettings, map[string]string{
		"add-the-lock-file.md": "---\ntitle: Add the lock file\n---\n",
		"read-settings.md":     "---\ntitle: Read settings\nstate: done\n---\n",
	})
	orka := start(t, folder)
	orka.waitForLine(t, "Routing: off")

	first, second := orka.nextLine(t), orka.nextLine(t)

	if !strings.HasSuffix(first, " Task found: add-the-lock-file (Ready) Add the lock file") ||
		!strings.HasSuffix(second, " Task found: read-settings (Done) Read settings") {
		t.Fatalf("lines = %q, %q", first, second)
	}
}

// TestOrkaStopsWithExitCodeZeroOnInterrupt proves that Ctrl-C is a normal stop.
func TestOrkaStopsWithExitCodeZeroOnInterrupt(t *testing.T) {
	orka := start(t, project(t, validSettings, map[string]string{"a.md": "---\n---\n"}))
	orka.nextLine(t)

	if code := orka.stop(t); code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
}

// TestEveryLineOnStdoutIsAnEventLine proves that only the printer writes to stdout.
func TestEveryLineOnStdoutIsAnEventLine(t *testing.T) {
	orka := start(t, project(t, validSettings, map[string]string{"a.md": "---\n---\n", "Bad.md": "x"}))

	for range 2 {
		if line := orka.nextLine(t); !eventLine.MatchString(line) {
			t.Fatalf("line %q is not an Event line", line)
		}
	}
}

// TestAMissingSettingsFileIsRefused proves acceptance criterion 2.
func TestAMissingSettingsFileIsRefused(t *testing.T) {
	if message := refusal(t, t.TempDir()); message != "orka: .orka/settings.yaml: not found\n" {
		t.Fatalf("stderr = %q", message)
	}
}

// TestANewerSettingsVersionIsRefused proves acceptance criterion 3.
func TestANewerSettingsVersionIsRefused(t *testing.T) {
	message := refusal(t, project(t, "version: 2\nsource:\n  kind: markdown\n", nil))

	if !strings.Contains(message, "upgrade orka") {
		t.Fatalf("stderr = %q", message)
	}
}

// TestEveryStartUpErrorIsNamedOnItsOwnLine proves acceptance criterion 4.
func TestEveryStartUpErrorIsNamedOnItsOwnLine(t *testing.T) {
	message := refusal(t, project(t, "version: 1\nsource:\n  kind: onedev\nextra: true\n", nil))

	lines := strings.Split(strings.TrimSpace(message), "\n")
	if len(lines) != 2 || !strings.Contains(lines[0], `unknown key "extra"`) || !strings.Contains(lines[1], `unknown source.kind "onedev"`) {
		t.Fatalf("stderr = %q", message)
	}
}

// TestOrkaWritesTheSchemaEvenWhenItRefusesTheSettings proves that a person has the schema to fix the settings with.
func TestOrkaWritesTheSchemaEvenWhenItRefusesTheSettings(t *testing.T) {
	folder := project(t, "version: 1\nsource:\n  kind: onedev\n", nil)

	refusal(t, folder)

	if _, err := os.Stat(filepath.Join(folder, ".orka", "schema.json")); err != nil {
		t.Fatal(err)
	}
}

// TestAMissingTasksFolderIsRefused proves that the start-up check needs a Tasks folder.
func TestAMissingTasksFolderIsRefused(t *testing.T) {
	folder := project(t, validSettings, nil)
	if err := os.Remove(filepath.Join(folder, ".tasks")); err != nil {
		t.Fatal(err)
	}

	if message := refusal(t, folder); message != "orka: .tasks: not found\n" {
		t.Fatalf("stderr = %q", message)
	}
}

// TestArgumentsAreRefused proves that orka does not ignore a command that it does not know yet.
func TestArgumentsAreRefused(t *testing.T) {
	if message := refusal(t, project(t, validSettings, nil), "status"); !strings.Contains(message, "no arguments") {
		t.Fatalf("stderr = %q", message)
	}
}

// TestAnUnknownFlagIsRefusedWithItsEscapeCodesEscaped proves that an argument cannot control the terminal.
func TestAnUnknownFlagIsRefusedWithItsEscapeCodesEscaped(t *testing.T) {
	message := refusal(t, project(t, validSettings, nil), "-x\x1b]0;title\a")

	if message != `orka: flag provided but not defined: -x\x1b]0;title\x07`+"\n" {
		t.Fatalf("stderr = %q", message)
	}
}

// TestASecondCopyRefusesWithThePIDOfTheFirst proves acceptance criterion 5.
func TestASecondCopyRefusesWithThePIDOfTheFirst(t *testing.T) {
	folder := project(t, validSettings, map[string]string{"a.md": "---\n---\n"})
	first := start(t, folder)
	first.nextLine(t)

	message := refusal(t, folder)

	want := "orka: orka is already running in this folder (PID " + strconv.Itoa(first.command.Process.Pid) + ")\n"
	if message != want {
		t.Fatalf("stderr = %q, want %q", message, want)
	}
}

// TestANewCopyStartsAfterTheFirstIsKilled proves acceptance criterion 6.
func TestANewCopyStartsAfterTheFirstIsKilled(t *testing.T) {
	folder := project(t, validSettings, map[string]string{"a.md": "---\n---\n"})
	first := start(t, folder)
	first.nextLine(t)
	if err := first.command.Process.Signal(syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	_ = first.command.Wait()

	second := start(t, folder)
	second.waitForLine(t, "Routing: off")

	if line := second.nextLine(t); !strings.HasSuffix(line, " Task found: a (Ready)") {
		t.Fatalf("line = %q", line)
	}
}
