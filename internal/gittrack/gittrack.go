// Package gittrack asks git whether it tracks a path, for files that orka keeps out of the repo.
package gittrack

import "os/exec"

// Command gives a git command in projectFolder that cannot run a command from a hostile repo config.
func Command(projectFolder string, args ...string) *exec.Cmd {
	// A pushed folder can look like a bare repo whose config runs a command, so turn both of those off.
	return exec.Command("git", append([]string{"-c", "safe.bareRepository=explicit", "-c", "core.fsmonitor=", "-C", projectFolder}, args...)...) //nolint:gosec // Only the folder and orka's own arguments vary, and -C takes the folder as a path.
}

// Tracked reports whether git tracks relativePath, or any file under it if it is a folder, in any letter case.
// Without git, or outside a repo, it reports false.
func Tracked(projectFolder, relativePath string) bool {
	// macOS sees .orka/Logs and .orka/logs as one folder, but git does not, so the pathspec ignores the case.
	return Command(projectFolder, "ls-files", "--error-unmatch", "--", ":(icase)"+relativePath).Run() == nil
}
