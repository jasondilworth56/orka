// Package safefile opens files and folders in a project without following symlinks.
//
// The files come from a repo that other people can push to, so a symlink or a named
// pipe in it must not make orka read or write a file outside the project, or wait forever.
package safefile

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"
	"syscall"
)

// ErrNotFound is in the chain of an error for a file or folder that does not exist.
var ErrNotFound = errors.New("not found")

// ErrChanged says that someone changed a file after orka read it, so orka did not write over their change.
var ErrChanged = errors.New("changed after orka read it, so orka did not write it")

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

// Stamp is what WriteAtomic compares to see that nobody changed a file since ReadStamped read it.
type Stamp struct {
	info fs.FileInfo
}

// Marker gives a text that changes when the file is replaced, or when its size or time changes.
func (stamp Stamp) Marker() string {
	if stamp.info == nil {
		return ""
	}
	inode := uint64(0)
	if system, ok := stamp.info.Sys().(*syscall.Stat_t); ok {
		inode = system.Ino
	}
	return fmt.Sprintf("%d:%d:%d", inode, stamp.info.Size(), stamp.info.ModTime().UnixNano())
}

// Perm gives the permission bits of the file that ReadStamped read, or 0 for an empty Stamp.
func (stamp Stamp) Perm() fs.FileMode {
	if stamp.info == nil {
		return 0
	}
	return stamp.info.Mode().Perm()
}

// ReadRegular reads relativePath in projectFolder if it is a regular file of at most limit bytes.
func ReadRegular(projectFolder, relativePath string, limit int64) ([]byte, error) {
	content, _, err := ReadStamped(projectFolder, relativePath, limit)
	return content, err
}

// ReadStamped reads a regular file as ReadRegular does, and also returns its Stamp for WriteAtomic.
func ReadStamped(projectFolder, relativePath string, limit int64) ([]byte, Stamp, error) {
	file, err := Open(projectFolder, relativePath, os.O_RDONLY, 0)
	if err != nil {
		return nil, Stamp{}, err
	}
	defer file.Close()

	info, err := file.Stat()
	if err != nil {
		return nil, Stamp{}, describe(err)
	}
	if !info.Mode().IsRegular() {
		return nil, Stamp{}, errors.New("is not a regular file")
	}
	content, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		return nil, Stamp{}, describe(err)
	}
	if int64(len(content)) > limit {
		return nil, Stamp{}, fmt.Errorf("is larger than %d bytes", limit)
	}
	return content, Stamp{info: info}, nil
}

// WriteAtomic writes content to relativePath in one step, so a reader sees the old file or the new one, never a part.
// With an empty Stamp it writes at mode perm. With a Stamp from ReadStamped it keeps the file's mode,
// and returns ErrChanged if the file is not the same file, or its size or time changed.
func WriteAtomic(projectFolder, relativePath string, content []byte, perm fs.FileMode, before Stamp) error {
	check := func(*os.Root) error { return nil }
	if before.info != nil {
		perm = before.info.Mode().Perm()
		check = func(root *os.Root) error {
			now, err := root.Lstat(relativePath)
			if err != nil || !now.Mode().IsRegular() || !os.SameFile(before.info, now) ||
				now.Size() != before.info.Size() || !now.ModTime().Equal(before.info.ModTime()) {
				return ErrChanged
			}
			return nil
		}
	}
	return writeByRename(projectFolder, relativePath, content, perm, check)
}

// CreateNew writes content to relativePath only if nothing has that name yet.
// It returns an error in the chain of fs.ErrExist if something has.
func CreateNew(projectFolder, relativePath string, content []byte, perm fs.FileMode) error {
	if err := CheckRealFolder(projectFolder, path.Dir(relativePath)); err != nil {
		return err
	}
	root, err := os.OpenRoot(projectFolder)
	if err != nil {
		return describeWrite(err)
	}
	defer root.Close()

	file, err := root.OpenFile(relativePath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		if errors.Is(err, fs.ErrExist) {
			return fmt.Errorf("already exists: %w", fs.ErrExist)
		}
		return describeWrite(err)
	}
	if err := writeAll(file, content, perm); err != nil {
		_ = root.Remove(relativePath)
		return err
	}
	return nil
}

// Remove deletes the file at relativePath. A missing file is not an error.
// It checks each folder above the file first, because os.Root follows a symlink in a folder name.
func Remove(projectFolder, relativePath string) error {
	for folder := path.Dir(relativePath); folder != "." && folder != "/"; folder = path.Dir(folder) {
		if err := CheckRealFolder(projectFolder, folder); err != nil {
			if errors.Is(err, ErrNotFound) {
				return nil
			}
			return err
		}
	}
	root, err := os.OpenRoot(projectFolder)
	if err != nil {
		return describeWrite(err)
	}
	defer root.Close()
	if err := root.Remove(relativePath); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return describeWrite(err)
	}
	return nil
}

// MakeFolders makes relativePath and the folders above it, then checks that each one is a real folder.
func MakeFolders(projectFolder, relativePath string) error {
	root, err := os.OpenRoot(projectFolder)
	if err != nil {
		return describeWrite(err)
	}
	defer root.Close()

	// MkdirAll follows a symlink in the path, so the checks after it find one that is there.
	if err := root.MkdirAll(relativePath, 0o750); err != nil {
		return describeWrite(err)
	}
	for folder := relativePath; folder != "." && folder != "/"; folder = path.Dir(folder) {
		if err := CheckRealFolder(projectFolder, folder); err != nil {
			return err
		}
	}
	return nil
}

// writeByRename writes content to a new hidden file next to relativePath, runs check, then renames the file over relativePath.
func writeByRename(projectFolder, relativePath string, content []byte, perm fs.FileMode, check func(*os.Root) error) error {
	folder := path.Dir(relativePath)
	if err := CheckRealFolder(projectFolder, folder); err != nil {
		return err
	}
	root, err := os.OpenRoot(projectFolder)
	if err != nil {
		return describeWrite(err)
	}
	defer root.Close()

	// Readers of orka's folders skip dot-files, so they never see a part-written file.
	temporary := path.Join(folder, ".orka-write-"+rand.Text())
	file, err := root.OpenFile(temporary, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return describeWrite(err)
	}
	if err := writeAll(file, content, perm); err != nil {
		_ = root.Remove(temporary)
		return err
	}
	if err := check(root); err != nil {
		_ = root.Remove(temporary)
		return err
	}
	if err := root.Rename(temporary, relativePath); err != nil {
		_ = root.Remove(temporary)
		return describeWrite(err)
	}
	return nil
}

// writeAll writes content, sets perm whatever the umask is, and closes the file.
func writeAll(file *os.File, content []byte, perm fs.FileMode) error {
	_, writeErr := file.Write(content)
	chmodErr := file.Chmod(perm)
	syncErr := file.Sync()
	closeErr := file.Close()
	if err := errors.Join(writeErr, chmodErr, syncErr, closeErr); err != nil {
		return describeWrite(err)
	}
	return nil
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

// describe turns an OS error from a read into a short message with no path.
func describe(err error) error {
	return describeAs("cannot read", err)
}

// describeWrite turns an OS error from a write into a short message with no path.
func describeWrite(err error) error {
	return describeAs("cannot write", err)
}

// describeAs turns an OS error into a short message with no path, after the words of the action.
func describeAs(action string, err error) error {
	if errors.Is(err, fs.ErrNotExist) {
		return ErrNotFound
	}
	var pathError *fs.PathError
	if errors.As(err, &pathError) {
		err = pathError.Err
	}
	var linkError *os.LinkError
	if errors.As(err, &linkError) {
		err = linkError.Err
	}
	return fmt.Errorf("%s: %w", action, err)
}
