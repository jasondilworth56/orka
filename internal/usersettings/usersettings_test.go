package usersettings_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jasondilworth56/orka/internal/testproject"
	"github.com/jasondilworth56/orka/internal/usersettings"
)

// TestGitCannotSeeSecretsWhenTheRepoIgnoresTheFile proves that a dotfiles repo that ignores secrets.yaml gives no warning.
func TestGitCannotSeeSecretsWhenTheRepoIgnoresTheFile(t *testing.T) {
	folder := t.TempDir()
	testproject.Git(t, folder, "init", "--quiet")
	if err := os.WriteFile(filepath.Join(folder, ".gitignore"), []byte(usersettings.SecretsFile+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	if usersettings.GitCanSeeSecrets(folder) {
		t.Fatal("GitCanSeeSecrets = true for a secrets.yaml that git ignores")
	}
}

// TestTheCacheFolderIsInOrkaHomeWhenItIsSet proves that a second setup on one machine has its own cache.
func TestTheCacheFolderIsInOrkaHomeWhenItIsSet(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ORKA_HOME", home)

	folder, err := usersettings.CacheFolder()

	if err != nil || folder != filepath.Join(home, "cache") {
		t.Fatalf("CacheFolder = %q, %v", folder, err)
	}
}

// TestTheCacheFolderIsDotCacheOrkaWhenOrkaHomeIsNotSet proves the place that ADR 0036 gives the cache.
func TestTheCacheFolderIsDotCacheOrkaWhenOrkaHomeIsNotSet(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ORKA_HOME", "")
	t.Setenv("HOME", home)

	folder, err := usersettings.CacheFolder()

	if err != nil || folder != filepath.Join(home, ".cache", "orka") {
		t.Fatalf("CacheFolder = %q, %v", folder, err)
	}
}

// TestAnAllowedFileThatOtherUsersCanChangeIsRefused proves that another user cannot allow a command for the person.
func TestAnAllowedFileThatOtherUsersCanChangeIsRefused(t *testing.T) {
	folder := t.TempDir()
	if err := usersettings.AllowCommands(folder, []string{usersettings.CommandHash("/project", "make")}); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(folder, usersettings.AllowedFile), 0o620); err != nil {
		t.Fatal(err)
	}

	if _, _, err := usersettings.ReadAllowed(folder); err == nil || !strings.Contains(err.Error(), "other users can change this file") {
		t.Fatalf("ReadAllowed error = %v", err)
	}
}
