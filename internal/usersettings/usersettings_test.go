package usersettings_test

import (
	"os"
	"path/filepath"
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
