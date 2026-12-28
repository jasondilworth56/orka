// Package worktree makes and removes the Worktree of each agent Run, in the orka Folder.
package worktree

import (
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/jasondilworth56/orka/internal/gittrack"
	"github.com/jasondilworth56/orka/internal/run"
	"github.com/jasondilworth56/orka/internal/safefile"
)

// Folder holds the Worktree of each agent Run. It is local, because each Worktree belongs to one machine.
const Folder = ".orka/worktrees"

// RelativePath gives the path of the Worktree of a Run in the project, such as .orka/worktrees/30/build-1.
func RelativePath(runID string) (string, error) {
	relative, err := run.FilePath(runID, "")
	if err != nil {
		return "", err
	}
	return Folder + "/" + relative, nil
}

// Add makes the Worktree of a Run on the Task Branch, after it removes a Worktree that an ended Run left on that branch.
func Add(projectFolder, runID, taskBranch string) (string, error) {
	relative, err := RelativePath(runID)
	if err != nil {
		return "", err
	}
	// git keeps a Worktree whose folder a person deleted, and then refuses to check out its branch again.
	if _, err := gittrack.Run(projectFolder, "worktree", "prune"); err != nil {
		return "", err
	}
	if err := removeLeftOn(projectFolder, taskBranch); err != nil {
		return "", err
	}
	if err := safefile.MakeFolders(projectFolder, path.Dir(relative)); err != nil {
		return "", err
	}
	full := filepath.Join(projectFolder, relative)
	if _, err := gittrack.Run(projectFolder, "worktree", "add", "--", full, taskBranch); err != nil {
		return "", err
	}
	return full, nil
}

// Remove removes the Worktree of a Run. It fails if the Worktree has changes that are not committed.
func Remove(projectFolder, runID string) error {
	relative, err := RelativePath(runID)
	if err != nil {
		return err
	}
	full := filepath.Join(projectFolder, relative)
	if _, err := os.Lstat(full); errors.Is(err, fs.ErrNotExist) {
		_, err := gittrack.Run(projectFolder, "worktree", "prune")
		return err
	}
	_, err = gittrack.Run(projectFolder, "worktree", "remove", "--", full)
	return err
}

// removeLeftOn removes each Worktree in Folder that has the Task Branch checked out.
// Only one agent Run of a Task is open at a time, so such a Worktree belongs to a Run that has ended.
func removeLeftOn(projectFolder, taskBranch string) error {
	output, err := gittrack.Run(projectFolder, "worktree", "list", "--porcelain")
	if err != nil {
		return err
	}
	ours, err := worktreesFolder(projectFolder)
	if err != nil {
		return err
	}
	for _, entry := range strings.Split(output, "\n\n") {
		folder, branch := parseEntry(entry)
		if branch != "refs/heads/"+taskBranch || !strings.HasPrefix(folder, ours) {
			continue
		}
		if _, err := gittrack.Run(projectFolder, "worktree", "remove", "--", folder); err != nil {
			return err
		}
	}
	return nil
}

// worktreesFolder gives the full path of Folder as git writes it, with each symlink above it resolved and a separator at the end.
func worktreesFolder(projectFolder string) (string, error) {
	resolved, err := filepath.EvalSymlinks(projectFolder)
	if err != nil {
		return "", err
	}
	return filepath.Join(resolved, Folder) + string(filepath.Separator), nil
}

// parseEntry gives the folder and the branch ref of one entry of git worktree list --porcelain.
func parseEntry(entry string) (string, string) {
	var folder, branch string
	for line := range strings.Lines(entry) {
		line = strings.TrimSuffix(line, "\n")
		if value, found := strings.CutPrefix(line, "worktree "); found {
			folder = value
		}
		if value, found := strings.CutPrefix(line, "branch "); found {
			branch = value
		}
	}
	return folder, branch
}
