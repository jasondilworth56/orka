// Package gittrack runs git for orka, and asks git whether it tracks a path, for files that orka keeps out of the repo.
package gittrack

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

// Command gives a git command in projectFolder that cannot run a command from a hostile repo config.
func Command(projectFolder string, args ...string) *exec.Cmd {
	return CommandContext(context.Background(), projectFolder, args...)
}

// CommandContext gives the git command of Command, which ctx kills when it ends.
func CommandContext(ctx context.Context, projectFolder string, args ...string) *exec.Cmd {
	// A pushed folder can look like a bare repo whose config runs a command, so turn both of those off.
	return exec.CommandContext(ctx, "git", append([]string{"-c", "safe.bareRepository=explicit", "-c", "core.fsmonitor=", "-C", projectFolder}, args...)...) //nolint:gosec // Only the folder and orka's own arguments vary, and -C takes the folder as a path.
}

// Tracked reports whether git tracks relativePath, or any file under it if it is a folder, in any letter case.
// Without git, or outside a repo, it reports false.
func Tracked(projectFolder, relativePath string) bool {
	// macOS sees .orka/Logs and .orka/logs as one folder, but git does not, so the pathspec ignores the case.
	return Command(projectFolder, "ls-files", "--error-unmatch", "--", ":(icase)"+relativePath).Run() == nil
}

// Run runs a git command in projectFolder and gives its output with no space at the ends.
// An error holds what git printed, so a person can see why git refused.
func Run(projectFolder string, args ...string) (string, error) {
	var stdout, stderr strings.Builder
	command := Command(projectFolder, args...)
	command.Stdout, command.Stderr = &stdout, &stderr
	if err := command.Run(); err != nil {
		return "", fmt.Errorf("git %s: %w: %s", args[0], err, strings.TrimSpace(stderr.String()))
	}
	return strings.TrimSpace(stdout.String()), nil
}

// Holds reports whether upstream holds each commit of head, or a commit with the same change, so a rebased commit counts.
// A merge commit in head that upstream does not have counts as not held, and so does head when a merge of it into upstream
// changes the tree.
func Holds(projectFolder, upstream, head string) (bool, error) {
	// git cherry skips merge commits, so a change that only a merge commit carries would look held.
	merges, err := Run(projectFolder, "rev-list", "--merges", "--max-count=1", upstream+".."+head)
	if err != nil || merges != "" {
		return false, err
	}
	output, err := Run(projectFolder, "cherry", upstream, head)
	if err != nil {
		return false, err
	}
	for line := range strings.Lines(output) {
		if strings.HasPrefix(line, "+") {
			return false, nil
		}
	}
	// The patch IDs of git cherry ignore whitespace, so a change of indentation alone would look held.
	return mergeChangesNothing(projectFolder, upstream, head)
}

// mergeChangesNothing reports whether a merge of head into upstream gives the tree of upstream. A conflict counts as a change.
func mergeChangesNothing(projectFolder, upstream, head string) (bool, error) {
	mergedTree, err := Run(projectFolder, "merge-tree", "--write-tree", "--name-only", "--no-messages", upstream, head)
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) && exitErr.ExitCode() == 1 {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	upstreamTree, err := Run(projectFolder, "rev-parse", upstream+"^{tree}")
	if err != nil {
		return false, err
	}
	return mergedTree == upstreamTree, nil
}
