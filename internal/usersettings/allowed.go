package usersettings

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"go.yaml.in/yaml/v3"

	"github.com/jasondilworth56/orka/internal/safefile"
	"github.com/jasondilworth56/orka/internal/strictyaml"
)

// AllowedFile is the name of the file in the User Settings folder that holds the hashes of the allowed commands.
const AllowedFile = "allowed.yaml"

const maxAllowedSize = 1 << 20

// Allowed are the contents of allowed.yaml: one CommandHash for each command that the person allowed.
type Allowed struct {
	Version  int      `yaml:"version"`
	Commands []string `yaml:"commands"`
}

// CommandHash gives the hash of a command in a project folder, so the same command in another project asks again.
func CommandHash(projectFolder, command string) string {
	sum := sha256.Sum256([]byte(projectFolder + "\x00" + command))
	return hex.EncodeToString(sum[:])
}

// Has reports whether the person allowed the command in the project folder.
func (allowed Allowed) Has(projectFolder, command string) bool {
	return slices.Contains(allowed.Commands, CommandHash(projectFolder, command))
}

// Add adds the hashes that allowed does not hold yet.
func (allowed *Allowed) Add(hashes ...string) {
	for _, hash := range hashes {
		if !slices.Contains(allowed.Commands, hash) {
			allowed.Commands = append(allowed.Commands, hash)
		}
	}
}

// ReadAllowed reads allowed.yaml in folder, and gives its Stamp for WriteAllowed.
// A missing file gives an empty Allowed. It refuses a file that the group or others can change.
func ReadAllowed(folder string) (Allowed, safefile.Stamp, error) {
	allowedPath := filepath.Join(folder, AllowedFile)
	content, stamp, err := safefile.ReadStamped(folder, AllowedFile, maxAllowedSize)
	if errors.Is(err, safefile.ErrNotFound) {
		return Allowed{Version: FormatVersion}, safefile.Stamp{}, nil
	}
	if err != nil {
		return Allowed{}, safefile.Stamp{}, fmt.Errorf("%s: %w", allowedPath, err)
	}
	if stamp.Perm()&0o022 != 0 {
		return Allowed{}, safefile.Stamp{}, fmt.Errorf("%s: other users can change this file: run chmod 600 %s", allowedPath, allowedPath)
	}
	var allowed Allowed
	if problems := strictyaml.Decode(content, &allowed); len(problems) > 0 {
		return Allowed{}, safefile.Stamp{}, fmt.Errorf("%s: %w", allowedPath, errors.Join(problems...))
	}
	if allowed.Version != FormatVersion {
		return Allowed{}, safefile.Stamp{}, fmt.Errorf("%s: version is %d, but this orka reads only version %d", allowedPath, allowed.Version, FormatVersion)
	}
	return allowed, stamp, nil
}

// WriteAllowed writes allowed to allowed.yaml in folder at mode 0600, and makes the folder if it is missing.
// The Stamp from ReadAllowed stops it from writing over a change that another orka made after the read.
func WriteAllowed(folder string, allowed Allowed, before safefile.Stamp) error {
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return fmt.Errorf("cannot make the User Settings folder: %w", err)
	}
	allowed.Version = FormatVersion
	content, err := yaml.Marshal(allowed)
	if err != nil {
		return err
	}
	if err := safefile.WriteAtomic(folder, AllowedFile, content, 0o600, before); err != nil {
		return fmt.Errorf("%s: %w", filepath.Join(folder, AllowedFile), err)
	}
	return nil
}

// AllowCommands adds the hashes to allowed.yaml in folder. If another orka changed the file after the read,
// it reads the file again and tries once more.
func AllowCommands(folder string, hashes []string) error {
	var err error
	for range 2 {
		allowed, stamp, readErr := ReadAllowed(folder)
		if readErr != nil {
			return readErr
		}
		allowed.Add(hashes...)
		err = WriteAllowed(folder, allowed, stamp)
		if !errors.Is(err, safefile.ErrChanged) {
			return err
		}
	}
	return err
}
