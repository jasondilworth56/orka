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

// Add makes the Worktree of a Run, with the branch checked out.
func Add(projectFolder, runID, branch string) (string, error) {
	relative, err := RelativePath(runID)
	if err != nil {
		return "", err
	}
	// git keeps a Worktree whose folder a person deleted, and then refuses to check out its branch again.
	if _, err := gittrack.Run(projectFolder, "worktree", "prune"); err != nil {
		return "", err
	}
	if err := safefile.MakeFolders(projectFolder, path.Dir(relative)); err != nil {
		return "", err
	}
	full := filepath.Join(projectFolder, relative)
	if _, err := gittrack.Run(projectFolder, "worktree", "add", "--", full, branch); err != nil {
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

// RemoveEmptyFolders removes the folder of each Task in Folder that holds no Worktree, and drops what git knows of
// Worktrees whose folder is gone.
func RemoveEmptyFolders(projectFolder string) error {
	entries, err := os.ReadDir(filepath.Join(projectFolder, Folder))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	for _, entry := range entries {
		taskFolder := filepath.Join(projectFolder, Folder, entry.Name())
		if inside, err := os.ReadDir(taskFolder); err == nil && len(inside) == 0 {
			if err := os.Remove(taskFolder); err != nil {
				return err
			}
		}
	}
	_, err = gittrack.Run(projectFolder, "worktree", "prune")
	return err
}

// Path gives the full path of the folder of the Worktree of a Run.
func Path(projectFolder, runID string) (string, error) {
	relative, err := RelativePath(runID)
	if err != nil {
		return "", err
	}
	return filepath.Join(projectFolder, relative), nil
}

// Exists reports whether the folder of the Worktree of a Run is there.
func Exists(projectFolder, runID string) bool {
	relative, err := RelativePath(runID)
	if err != nil {
		return false
	}
	_, err = os.Lstat(filepath.Join(projectFolder, relative))
	return err == nil
}

// CheckedOutIn gives the folder of a worktree that has the branch checked out, or "" if none has.
func CheckedOutIn(projectFolder, branch string) (string, error) {
	output, err := gittrack.Run(projectFolder, "worktree", "list", "--porcelain")
	if err != nil {
		return "", err
	}
	for _, entry := range strings.Split(output, "\n\n") {
		if folder, checkedOut := parseEntry(entry); checkedOut == "refs/heads/"+branch {
			return folder, nil
		}
	}
	return "", nil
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
