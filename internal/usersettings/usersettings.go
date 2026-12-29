// Package usersettings reads and writes the User Settings in ~/.config/orka, such as the OpenRouter key in secrets.yaml.
package usersettings

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"go.yaml.in/yaml/v3"

	"github.com/jasondilworth56/orka/internal/gittrack"
	"github.com/jasondilworth56/orka/internal/safefile"
	"github.com/jasondilworth56/orka/internal/strictyaml"
)

// FormatVersion is the only secrets.yaml format that this orka reads.
const FormatVersion = 1

// SecretsFile is the name of the file in the User Settings folder that holds the secrets.
const SecretsFile = "secrets.yaml"

// GitWarning tells a person what to do when git can see secrets.yaml.
const GitWarning = "secrets.yaml is inside a git repo: set ORKA_HOME to a folder outside the repo, or make sure that git ignores the file"

const maxSecretsSize = 64 << 10

// Secrets are the contents of secrets.yaml.
type Secrets struct {
	Version    int         `yaml:"version"`
	OpenRouter *OpenRouter `yaml:"openrouter,omitempty"`
}

// OpenRouter holds the key that the OpenRouter sign-in gave.
type OpenRouter struct {
	Key string `yaml:"key"`
}

// Folder gives the User Settings folder: $ORKA_HOME, or else ~/.config/orka.
func Folder() (string, error) {
	if home := os.Getenv("ORKA_HOME"); home != "" {
		if !filepath.IsAbs(home) {
			return "", fmt.Errorf("ORKA_HOME must be an absolute path, not %s", home)
		}
		return home, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("cannot find the User Settings folder: %w", err)
	}
	return filepath.Join(home, ".config", "orka"), nil
}

// CacheFolder gives orka's cache folder: $ORKA_HOME/cache, or else ~/.cache/orka.
func CacheFolder() (string, error) {
	if os.Getenv("ORKA_HOME") != "" {
		folder, err := Folder()
		if err != nil {
			return "", err
		}
		return filepath.Join(folder, "cache"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("cannot find the cache folder: %w", err)
	}
	return filepath.Join(home, ".cache", "orka"), nil
}

// ReadSecrets reads secrets.yaml in folder, and gives its Stamp for WriteSecrets.
// A missing file gives empty Secrets. It refuses a file that the group or others can use.
func ReadSecrets(folder string) (Secrets, safefile.Stamp, error) {
	secretsPath := filepath.Join(folder, SecretsFile)
	content, stamp, err := safefile.ReadStamped(folder, SecretsFile, maxSecretsSize)
	if errors.Is(err, safefile.ErrNotFound) {
		return Secrets{Version: FormatVersion}, safefile.Stamp{}, nil
	}
	if err != nil {
		return Secrets{}, safefile.Stamp{}, fmt.Errorf("%s: %w", secretsPath, err)
	}
	if stamp.Perm()&0o077 != 0 {
		return Secrets{}, safefile.Stamp{}, fmt.Errorf("%s: other users can read or change this file: run chmod 600 %s", secretsPath, secretsPath)
	}
	var secrets Secrets
	if problems := strictyaml.Decode(content, &secrets); len(problems) > 0 {
		return Secrets{}, safefile.Stamp{}, fmt.Errorf("%s: %w", secretsPath, errors.Join(problems...))
	}
	if secrets.Version != FormatVersion {
		return Secrets{}, safefile.Stamp{}, fmt.Errorf("%s: version is %d, but this orka reads only version %d", secretsPath, secrets.Version, FormatVersion)
	}
	return secrets, stamp, nil
}

// WriteSecrets writes secrets to secrets.yaml in folder at mode 0600, and makes the folder if it is missing.
// The Stamp from ReadSecrets stops it from writing over a change that another orka made after the read.
func WriteSecrets(folder string, secrets Secrets, before safefile.Stamp) error {
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return fmt.Errorf("cannot make the User Settings folder: %w", err)
	}
	secrets.Version = FormatVersion
	content, err := yaml.Marshal(secrets)
	if err != nil {
		return err
	}
	if err := safefile.WriteAtomic(folder, SecretsFile, content, 0o600, before); err != nil {
		return fmt.Errorf("%s: %w", filepath.Join(folder, SecretsFile), err)
	}
	return nil
}

// Routing reports whether Routing is on, which is when secrets.yaml in folder holds an OpenRouter key.
func Routing(folder string) (bool, error) {
	secrets, _, err := ReadSecrets(folder)
	if err != nil {
		return false, err
	}
	return secrets.OpenRouter != nil && secrets.OpenRouter.Key != "", nil
}

// GitCanSeeSecrets reports whether secrets.yaml in folder is in a git work tree, and git does not ignore it.
// A symlinked folder counts where its target is.
func GitCanSeeSecrets(folder string) bool {
	output, err := gittrack.Run(folder, "rev-parse", "--is-inside-work-tree")
	if err != nil || output != "true" {
		return false
	}
	return gittrack.Command(folder, "check-ignore", "--quiet", "--", SecretsFile).Run() != nil
}
