// Package gittrack asks git whether it tracks a path, for files that orka keeps out of the repo.
package gittrack

import "os/exec"

// Tracked reports whether git tracks relativePath, or any file under it if it is a folder, in any letter case.
// Without git, or outside a repo, it reports false.
func Tracked(projectFolder, relativePath string) bool {
	// A pushed folder can look like a bare repo whose config runs a command, so turn both of those off.
	// macOS sees .orka/Logs and .orka/logs as one folder, but git does not, so the pathspec ignores the case.
	command := exec.Command("git", "-c", "safe.bareRepository=explicit", "-c", "core.fsmonitor=", //nolint:gosec // Only paths vary, and -C and -- take them as paths.
		"-C", projectFolder, "ls-files", "--error-unmatch", "--", ":(icase)"+relativePath)
	return command.Run() == nil
}
