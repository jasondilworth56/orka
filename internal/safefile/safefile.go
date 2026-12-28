// Package safefile opens files and folders in a project without following symlinks.
//
// The files come from a repo that other people can push to, so a symlink or a named
// pipe in it must not make orka read or write a file outside the project, or wait forever.
package safefile

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"slices"
	"strings"
	"syscall"
)

// ErrNotFound is in the chain of an error for a file or folder that does not exist.
var ErrNotFound = errors.New("not found")

var errSymlink = errors.New("is a symlink, or changed while orka opened it; orka uses only regular files and folders")

// Open opens relativePath in projectFolder with flag and perm, and refuses a symlink.
// Errors hold no path, so the caller can name the file in its own words.
func Open(projectFolder, relativePath string, flag int, perm fs.FileMode) (*os.File, error) {
	root, err := os.OpenRoot(projectFolder)
	if err != nil {
		return nil, describe(err)
	}
	defer root.Close()

	// The Root refuses a path that leaves the project, but follows a symlink inside it.
	// O_NONBLOCK stops the open from waiting for a writer when the file is a named pipe.
	file, err := root.OpenFile(relativePath, flag|syscall.O_NONBLOCK, perm)
	if err != nil {
		if linkInfo, linkErr := root.Lstat(relativePath); linkErr == nil && linkInfo.Mode()&fs.ModeSymlink != 0 {
			return nil, errSymlink
		}
		return nil, describe(err)
	}
	// Lstat after the open, so a symlink put in place between a check and the open is still caught.
	linkInfo, linkErr := root.Lstat(relativePath)
	fileInfo, fileErr := file.Stat()
	if linkErr != nil || fileErr != nil || linkInfo.Mode()&fs.ModeSymlink != 0 || !os.SameFile(linkInfo, fileInfo) {
		_ = file.Close()
		return nil, errSymlink
	}
	return file, nil
}

// ReadRegular reads relativePath in projectFolder if it is a regular file of at most limit bytes.
func ReadRegular(projectFolder, relativePath string, limit int64) ([]byte, error) {
	file, err := Open(projectFolder, relativePath, os.O_RDONLY, 0)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	info, err := file.Stat()
	if err != nil {
		return nil, describe(err)
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("is not a regular file")
	}
	content, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		return nil, describe(err)
	}
	if int64(len(content)) > limit {
		return nil, fmt.Errorf("is larger than %d bytes", limit)
	}
	return content, nil
}

// ReadFolder lists relativePath in projectFolder, sorted by name, if it is a real folder.
func ReadFolder(projectFolder, relativePath string) ([]fs.DirEntry, error) {
	folder, err := Open(projectFolder, relativePath, os.O_RDONLY, 0)
	if err != nil {
		return nil, err
	}
	defer folder.Close()

	info, err := folder.Stat()
	if err != nil {
		return nil, describe(err)
	}
	if !info.IsDir() {
		return nil, errors.New("is not a folder")
	}
	entries, err := folder.ReadDir(-1)
	if err != nil {
		return nil, describe(err)
	}
	slices.SortFunc(entries, func(first, second fs.DirEntry) int { return strings.Compare(first.Name(), second.Name()) })
	return entries, nil
}

// CheckRealFolder returns an error with no path if relativePath in projectFolder is missing, a symlink or not a folder.
func CheckRealFolder(projectFolder, relativePath string) error {
	_, err := ReadFolder(projectFolder, relativePath)
	return err
}

// describe turns an OS error into a short message with no path.
func describe(err error) error {
	if errors.Is(err, fs.ErrNotExist) {
		return ErrNotFound
	}
	var pathError *fs.PathError
	if errors.As(err, &pathError) {
		err = pathError.Err
	}
	return fmt.Errorf("cannot read: %w", err)
}
