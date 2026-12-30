package worker

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"time"
)

// Headless is Claude Code with no tab, for a short job inside a Run that a person does not watch.
type Headless struct {
	// Claude is the full path of the claude command.
	Claude string
	// Folder is where Claude Code works.
	Folder string
	// AllowedTools are the only tools that Claude Code can use without a person.
	AllowedTools []string
	// Limit is how long Claude Code can work before orka stops it.
	Limit time.Duration
}

// Run gives the prompt to Claude Code in print mode, writes what it prints to output, and waits until it ends or ctx ends.
func (agent Headless) Run(ctx context.Context, prompt string, output io.Writer) error {
	if agent.Claude == "" {
		return errors.New("cannot find claude, which the agent needs")
	}
	ctx, cancel := context.WithTimeout(ctx, agent.Limit)
	defer cancel()
	args := []string{"-p", prompt, "--permission-mode", "acceptEdits", "--allowedTools"}
	args = append(args, agent.AllowedTools...)
	command := exec.CommandContext(ctx, agent.Claude, args...) //nolint:gosec // orka builds every argument, and claude takes the prompt as one word.
	command.Dir = agent.Folder
	command.Stdout, command.Stderr = output, output
	// Claude Code can start processes that keep the output open after it is stopped.
	command.WaitDelay = time.Second
	if err := command.Run(); err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return fmt.Errorf("the agent did not end in %s", agent.Limit)
		}
		return fmt.Errorf("the agent failed: %w", err)
	}
	return nil
}
