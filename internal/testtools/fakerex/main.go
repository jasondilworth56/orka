// Command fakerex stands in for the rex command in orka's tests. It runs each tab's program as a plain process,
// and keeps the state of its tabs in the folder that FAKE_REX_DIR names. CI has no Rex.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

func main() {
	folder := os.Getenv("FAKE_REX_DIR")
	if folder == "" || len(os.Args) < 2 {
		fail(2, "fakerex: set FAKE_REX_DIR and give a command")
	}
	args := os.Args[1:]
	// A rex with no server fails every command, not only whoami.
	if _, err := os.Stat(filepath.Join(folder, "down")); err == nil && args[0] != "supervise" {
		fail(4, "Error: connecting to Rex server: no server")
	}
	switch {
	case args[0] == "whoami":
		fmt.Println("{}")
	case args[0] == "run":
		openTab(folder, args[1:])
	case args[0] == "supervise":
		supervise(folder, args[1], args[3:])
	case args[0] == "wait":
		waitForTab(folder, blockID(args[len(args)-1]))
	case len(args) >= 3 && args[0] == "block" && args[1] == "close":
		closeTab(folder, blockID(args[2]))
	case args[0] == "ls":
		fmt.Println(`{"sessions":[{"session_id":"session:fake","label":"fake"}]}`)
	case len(args) >= 2 && args[0] == "block" && args[1] == "ls":
		// Like rex, list blocks as JSON only for one session.
		if !contains(args, "-s") {
			fail(2, "Error: rex block ls --json requires one session. Pass -s SESSION")
		}
		listTabs(folder)
	case len(args) >= 4 && args[0] == "window" && args[1] == "rename":
		renameWindow(folder, strings.TrimPrefix(args[2], "window:"), args[3])
	case args[0] == "capture":
		capture(folder, blockID(args[2]))
	default:
		fail(2, "fakerex: unknown command "+strings.Join(args, " "))
	}
}

// openTab reads the flags of rex run, starts a supervisor for the program after --, and prints the tab as JSON.
// It fails as a rex that cannot open a tab does when the folder holds run-fails.
func openTab(folder string, args []string) {
	if _, err := os.Stat(filepath.Join(folder, "run-fails")); err == nil {
		fail(1, "Error: run failed")
	}
	var directory, label string
	var environment []string
	index := 0
	for ; index < len(args) && args[index] != "--"; index++ {
		switch args[index] {
		case "-c":
			index++
			directory = args[index]
		case "--env":
			index++
			environment = append(environment, args[index])
		case "--label":
			index++
			label = args[index]
		}
	}
	id := strconv.FormatInt(time.Now().UnixNano(), 10)
	must(os.WriteFile(filepath.Join(folder, id+".label"), []byte(label), 0o600))
	self, err := os.Executable()
	must(err)
	supervisor := exec.Command(self, append([]string{"supervise", id, "--"}, args[index+1:]...)...)
	supervisor.Dir = directory
	supervisor.Env = append(os.Environ(), environment...)
	supervisor.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	must(supervisor.Start())
	must(os.WriteFile(filepath.Join(folder, id+".pid"), []byte(strconv.Itoa(supervisor.Process.Pid)), 0o600))
	fmt.Printf("{\"window_id\":\"window:%s\",\"block_ids\":[\"block:%s\"]}\n", id, id)
}

// supervise runs the program of a tab, writes its output to the log and its exit code to a file.
func supervise(folder, id string, argv []string) {
	log, err := os.Create(filepath.Join(folder, id+".log"))
	must(err)
	program := exec.Command(argv[0], argv[1:]...)
	program.Stdout, program.Stderr = log, log
	code := 0
	if err := program.Run(); err != nil {
		var exitError *exec.ExitError
		code = 127
		if errors.As(err, &exitError) {
			code = exitError.ExitCode()
		}
	}
	// waitForTab reads .exit as soon as it exists, so the code must appear whole. A rename does that, a write does not.
	partial := filepath.Join(folder, id+".exit.partial")
	must(os.WriteFile(partial, []byte(strconv.Itoa(code)), 0o600))
	must(os.Rename(partial, filepath.Join(folder, id+".exit")))
}

// waitForTab prints the exit code when the tab's program ends, or fails as rex does when the tab is gone.
func waitForTab(folder, id string) {
	for {
		if _, err := os.Stat(filepath.Join(folder, id+".label")); err != nil {
			fail(3, "target block:"+id+" not found")
		}
		if content, err := os.ReadFile(filepath.Join(folder, id+".exit")); err == nil {
			code, _ := strconv.Atoi(string(content))
			fmt.Printf("{\"exit_code\":%d}\n", code)
			os.Exit(code)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// renameWindow keeps the name of a tab's window, or fails as a rex that cannot rename does when the folder holds rename-fails.
func renameWindow(folder, id, name string) {
	if _, err := os.Stat(filepath.Join(folder, "rename-fails")); err == nil {
		fail(1, "Error: rename failed")
	}
	if _, err := os.Stat(filepath.Join(folder, id+".label")); err != nil {
		fail(3, "target window:"+id+" not found")
	}
	must(os.WriteFile(filepath.Join(folder, id+".window"), []byte(name), 0o600))
}

// closeTab kills the tab's program and forgets the tab.
func closeTab(folder, id string) {
	content, err := os.ReadFile(filepath.Join(folder, id+".pid"))
	if err != nil {
		fail(3, "target block:"+id+" not found")
	}
	if pid, err := strconv.Atoi(string(content)); err == nil {
		_ = syscall.Kill(-pid, syscall.SIGKILL)
	}
	for _, suffix := range []string{".label", ".pid", ".exit", ".window"} {
		_ = os.Remove(filepath.Join(folder, id+suffix))
	}
}

// listTabs prints the open tabs as rex block ls --json does.
func listTabs(folder string) {
	type block struct {
		BlockID string `json:"block_id"`
		Label   string `json:"label"`
	}
	listed := struct {
		Blocks []block `json:"blocks"`
	}{Blocks: []block{}}
	labels, err := filepath.Glob(filepath.Join(folder, "*.label"))
	must(err)
	for _, labelPath := range labels {
		content, err := os.ReadFile(labelPath)
		must(err)
		listed.Blocks = append(listed.Blocks, block{BlockID: "block:" + strings.TrimSuffix(filepath.Base(labelPath), ".label"), Label: string(content)})
	}
	must(json.NewEncoder(os.Stdout).Encode(listed))
}

// capture prints the output of the tab's program.
func capture(folder, id string) {
	content, err := os.ReadFile(filepath.Join(folder, id+".log"))
	if err != nil {
		fail(3, "target block:"+id+" not found")
	}
	_, _ = os.Stdout.Write(content)
}

// blockID gives the ID part of a block:<id> argument.
func blockID(argument string) string {
	return strings.TrimPrefix(argument, "block:")
}

// contains reports whether args holds word.
func contains(args []string, word string) bool {
	for _, arg := range args {
		if arg == word {
			return true
		}
	}
	return false
}

func fail(code int, message string) {
	fmt.Fprintln(os.Stderr, message)
	os.Exit(code)
}

func must(err error) {
	if err != nil {
		fail(1, "fakerex: "+err.Error())
	}
}
