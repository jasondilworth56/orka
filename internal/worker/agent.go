package worker

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/jasondilworth56/orka/internal/harness"
	"github.com/jasondilworth56/orka/internal/run"
	"github.com/jasondilworth56/orka/internal/safefile"
	"github.com/jasondilworth56/orka/internal/safetext"
)

// PromptsFolder holds the prompt of each agent Run. It is local, like the logs, because a prompt holds the Task text.
const PromptsFolder = ".orka/run-prompts"

const (
	// rexTimeout limits each rex call except wait, so a rex server that hangs cannot stop the loop.
	rexTimeout = 15 * time.Second
	// The longest pause between two tries of rex wait after rex itself failed, such as during a server restart.
	maxWaitPause    = 30 * time.Second
	capturedLines   = 20
	maxCapturedLine = 200
)

var errTabClosed = errors.New("the tab of the agent closed")

// Handle is a running Worker that the loop can stop. *Process and *Tab are Handles.
type Handle interface {
	// Stop ends the Worker and waits for it. After Stop, the Worker sends no Exit.
	Stop()
	// Kill ends the Worker at once.
	Kill()
}

// Agent is an agent Worker: a Harness, such as Claude Code or Pi, in a Rex tab.
type Agent struct {
	ProjectFolder string
	// Folder is where the tab starts: the Worktree of the Run.
	Folder string
	// Harness is the name of the Harness in the Project Settings.
	Harness string
	// Program is the full path of the program of the Harness, because rex runs it with no shell.
	Program string
	// Orka is the full path of this orka, for the rule that lets Claude Code run orka report, orka question and orka runs.
	Orka string
	// Model is the model that the Harness runs. If it is empty, the Harness uses its default model.
	Model string
}

// Tab is the Rex tab of one agent Run.
type Tab struct {
	block      string
	window     string
	done       chan struct{}
	stopping   chan struct{}
	stopOnce   sync.Once
	cancelWait context.CancelFunc
}

// tabExit says that the program in a tab ended with a code.
type tabExit struct {
	code int
}

func (exit tabExit) Error() string {
	return fmt.Sprintf("the program in the tab exited with code %d", exit.code)
}

// Start writes the prompt to a private file, opens a Rex tab where the Harness reads it, and watches the tab.
// It sends one Exit when the program in the tab ends or the tab closes, unless Stop was called first.
func (agent Agent) Start(runID, prompt string, exits chan<- Exit) (*Tab, error) {
	promptPath, err := writePrompt(agent.ProjectFolder, runID, prompt)
	if err != nil {
		return nil, err
	}
	env, err := agent.harnessEnv()
	if err != nil {
		return nil, err
	}
	label := Label(agent.ProjectFolder, runID)
	args := []string{"run", "--focus=false", "--json", "--shell=none", "--keep-open",
		"-c", agent.Folder, "--env", RunVariable + "=" + runID, "--env", ProjectVariable + "=" + agent.ProjectFolder, "--label", label}
	for _, value := range env {
		args = append(args, "--env", value)
	}
	args = append(args, "--", agent.Program)
	output, err := rex(append(args, agent.harnessArgs(promptPath)...)...)
	if err != nil {
		// rex can open the tab and still fail after it, so look for the tab by its label and close it.
		closeByLabel(agent.ProjectFolder, runID)
		return nil, fmt.Errorf("cannot open a Rex tab: %w", err)
	}
	var opened struct {
		WindowID string   `json:"window_id"`
		BlockIDs []string `json:"block_ids"`
	}
	if err := json.Unmarshal(output, &opened); err != nil || len(opened.BlockIDs) == 0 {
		closeByLabel(agent.ProjectFolder, runID)
		return nil, fmt.Errorf("rex run gave no tab: %q", strings.TrimSpace(string(output)))
	}

	waitContext, cancel := context.WithCancel(context.Background())
	tab := &Tab{block: opened.BlockIDs[0], window: opened.WindowID, done: make(chan struct{}), stopping: make(chan struct{}), cancelWait: cancel}
	go func() {
		err := waitForTab(waitContext, tab.block)
		close(tab.done)
		// Stop marks the tab as stopping before it closes it, so this check sees a stop that ended the wait.
		select {
		case <-tab.stopping:
			return
		default:
		}
		select {
		case exits <- Exit{RunID: runID, Err: err}:
		case <-tab.stopping:
		}
	}()
	return tab, nil
}

// harnessArgs gives the words after the program of the Harness: the model, any rules, and the first message.
func (agent Agent) harnessArgs(promptPath string) []string {
	var args []string
	if agent.Model != "" {
		args = append(args, "--model", agent.Model)
	}
	if agent.Harness == harness.ClaudeCode {
		args = append(args, "--allowedTools", "Bash("+agent.Orka+" report *)", "Bash("+agent.Orka+" question *)",
			"Bash("+agent.Orka+" runs)", "Bash("+agent.Orka+" runs *)")
	}
	message := "Read the file " + promptPath + " and do what it says. It is your whole task in this session."
	if agent.Harness == harness.OpenCode {
		return append(args, "--prompt", message)
	}
	return append(args, "--", message)
}

// harnessEnv gives the NAME=value pairs that the Harness reads from its environment.
// The OpenCode permissions go in OPENCODE_CONFIG_CONTENT, which OpenCode merges into the config of the person, so that config stays.
func (agent Agent) harnessEnv() ([]string, error) {
	if agent.Harness != harness.OpenCode {
		return nil, nil
	}
	permissions, err := json.Marshal(map[string]any{"permission": map[string]any{
		"bash": map[string]string{
			agent.Orka + " report *":   "allow",
			agent.Orka + " question *": "allow",
			agent.Orka + " runs":       "allow",
			agent.Orka + " runs *":     "allow",
		},
		"external_directory": map[string]string{filepath.Join(agent.ProjectFolder, PromptsFolder, "**"): "allow"},
	}})
	if err != nil {
		return nil, err
	}
	return []string{"OPENCODE_CONFIG_CONTENT=" + string(permissions)}, nil
}

// Block gives the Rex block ID of the tab.
func (tab *Tab) Block() string {
	return tab.block
}

// NameAfterRun gives the window of the tab a name that a person can read, such as "build for Task 26 (Run 1)".
// The name leaves out the Task title, which is too long for a tab. The label of the block, which FindTabs reads, does not change.
func (tab *Tab) NameAfterRun(runID string) error {
	taskID, step, number, err := run.ParseID(runID)
	if err != nil {
		return err
	}
	name := safetext.Escape(fmt.Sprintf("%s for Task %s (Run %d)", step, taskID, number))
	_, err = rex("window", "rename", tab.window, name)
	return err
}

// Stop closes the tab, which ends the Harness, and waits until orka no longer watches it.
func (tab *Tab) Stop() {
	tab.stopOnce.Do(func() { close(tab.stopping) })
	_ = CloseBlock(tab.block)
	tab.cancelWait()
	<-tab.done
}

// Kill closes the tab and does not wait.
func (tab *Tab) Kill() {
	tab.stopOnce.Do(func() { close(tab.stopping) })
	tab.cancelWait()
	_ = CloseBlock(tab.block)
}

// waitForTab runs rex wait until the program in the tab ends or the tab closes.
// If rex itself fails, such as during a server restart, it tries again after a growing pause.
func waitForTab(ctx context.Context, block string) error {
	pause := time.Second
	for {
		output, _ := exec.CommandContext(ctx, "rex", "wait", "--json", block).CombinedOutput() //nolint:gosec // The block ID comes from rex.
		var waited struct {
			ExitCode *int `json:"exit_code"`
		}
		switch {
		case ctx.Err() != nil:
			return ctx.Err()
		case json.Unmarshal(lastLine(output), &waited) == nil && waited.ExitCode != nil:
			return tabExit{code: *waited.ExitCode}
		case strings.Contains(string(output), "not found"):
			return errTabClosed
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(pause):
		}
		pause = min(2*pause, maxWaitPause)
	}
}

// lastLine gives the last line of output that is not empty, where rex writes its JSON.
func lastLine(output []byte) []byte {
	lines := strings.Split(strings.TrimSpace(string(output)), "\n")
	return []byte(lines[len(lines)-1])
}

// CheckRex returns an error if rex cannot reach its server. It does not start a server.
func CheckRex() error {
	if _, err := rex("whoami", "--json", "--autostart=false"); err != nil {
		return fmt.Errorf("rex cannot reach its server, and an agent Step needs it: %w", err)
	}
	return nil
}

// CloseBlock closes a Rex tab.
func CloseBlock(block string) error {
	_, err := rex("block", "close", block)
	return err
}

// Capture gives the last lines that a tab shows, so a failure keeps what the agent printed.
func Capture(block string) string {
	output, err := rex("capture", "-b", block, "--trim")
	if err != nil {
		return ""
	}
	lines := strings.Split(strings.TrimRight(string(output), "\n"), "\n")
	lines = lines[max(0, len(lines)-capturedLines):]
	for index, line := range lines {
		if len(line) > maxCapturedLine {
			lines[index] = strings.ToValidUTF8(line[:maxCapturedLine], "") + "..."
		}
	}
	return strings.Join(lines, "\n")
}

// SaveCapture writes what a tab showed to a local file at mode 0600 and returns its path in the project.
// The lines can hold a secret that the agent printed, so they never go into the Run Record, which git shares.
func SaveCapture(projectFolder, runID, captured string) (string, error) {
	relative, err := run.FilePath(runID, ".tab.log")
	if err != nil {
		return "", err
	}
	capturePath := LogsFolder + "/" + relative
	if err := safefile.MakeFolders(projectFolder, path.Dir(capturePath)); err != nil {
		return "", fmt.Errorf("%s: %w", capturePath, err)
	}
	if err := safefile.WriteAtomic(projectFolder, capturePath, []byte(captured+"\n"), 0o600, safefile.Stamp{}); err != nil {
		return "", fmt.Errorf("%s: %w", capturePath, err)
	}
	return capturePath, nil
}

// Label gives the label of the tab of a Run. It holds a mark of the project folder, so two projects cannot share a label.
func Label(projectFolder, runID string) string {
	sum := sha256.Sum256([]byte(projectFolder))
	return "orka " + runID + " " + hex.EncodeToString(sum[:4])
}

// FindTabs gives the block ID of each tab that orka opened for a Run of this project, by Run ID.
// orka finds its tabs by label, never by a stored ID, so it cannot close a tab that a person opened.
func FindTabs(projectFolder string) (map[string]string, error) {
	blocks, err := listBlocks()
	if err != nil {
		return nil, err
	}
	tabs := map[string]string{}
	for _, block := range blocks {
		fields := strings.Fields(block.Label)
		if len(fields) != 3 || fields[0] != "orka" || block.Label != Label(projectFolder, fields[1]) {
			continue
		}
		if _, _, _, err := run.ParseID(fields[1]); err == nil {
			tabs[fields[1]] = block.BlockID
		}
	}
	return tabs, nil
}

// rexBlock is one block in the output of rex block ls.
type rexBlock struct {
	BlockID string `json:"block_id"`
	Label   string `json:"label"`
}

// listBlocks lists the blocks of every Rex session. rex lists blocks as JSON for one session at a time.
func listBlocks() ([]rexBlock, error) {
	output, err := rex("ls", "--json")
	if err != nil {
		return nil, err
	}
	var sessions struct {
		Sessions []struct {
			SessionID string `json:"session_id"`
		} `json:"sessions"`
	}
	if err := json.Unmarshal(output, &sessions); err != nil {
		return nil, fmt.Errorf("rex ls gave no list: %w", err)
	}
	var blocks []rexBlock
	for _, session := range sessions.Sessions {
		output, err := rex("block", "ls", "-s", session.SessionID, "--json")
		if err != nil {
			return nil, err
		}
		var listed struct {
			Blocks []rexBlock `json:"blocks"`
		}
		if err := json.Unmarshal(output, &listed); err != nil {
			return nil, fmt.Errorf("rex block ls gave no list: %w", err)
		}
		blocks = append(blocks, listed.Blocks...)
	}
	return blocks, nil
}

// closeByLabel closes the tab of a Run if rex has one, for a start that failed after rex opened it.
func closeByLabel(projectFolder, runID string) {
	tabs, err := FindTabs(projectFolder)
	if err != nil {
		return
	}
	if block, found := tabs[runID]; found {
		_ = CloseBlock(block)
	}
}

// writePrompt writes the prompt of a Run to a file at mode 0600 and returns its full path.
func writePrompt(projectFolder, runID, prompt string) (string, error) {
	relativePath, err := promptPath(runID)
	if err != nil {
		return "", err
	}
	if err := safefile.MakeFolders(projectFolder, filepath.Dir(relativePath)); err != nil {
		return "", fmt.Errorf("%s: %w", relativePath, err)
	}
	if err := safefile.WriteAtomic(projectFolder, relativePath, []byte(prompt), 0o600, safefile.Stamp{}); err != nil {
		return "", fmt.Errorf("%s: %w", relativePath, err)
	}
	return filepath.Join(projectFolder, relativePath), nil
}

// RemovePrompt deletes the prompt file of a Run that has ended.
func RemovePrompt(projectFolder, runID string) {
	relativePath, err := promptPath(runID)
	if err != nil {
		return
	}
	_ = safefile.Remove(projectFolder, relativePath)
}

// promptPath gives the path of the prompt file of a Run, from the parsed parts of its ID only.
func promptPath(runID string) (string, error) {
	relative, err := run.FilePath(runID, ".md")
	if err != nil {
		return "", err
	}
	return PromptsFolder + "/" + relative, nil
}

// rex runs one rex command with a time limit and returns its output. An error holds what rex printed.
func rex(args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), rexTimeout)
	defer cancel()
	var stdout, stderr strings.Builder
	command := exec.CommandContext(ctx, "rex", args...) //nolint:gosec // orka builds every argument, and rex takes the command after -- as words.
	command.Stdout, command.Stderr = &stdout, &stderr
	if err := command.Run(); err != nil {
		return nil, fmt.Errorf("rex %s: %w: %s", args[0], err, strings.TrimSpace(stderr.String()))
	}
	return []byte(stdout.String()), nil
}
