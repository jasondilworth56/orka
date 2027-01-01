// Package harness knows the models of each Harness that orka can start, and keeps a cached list of them.
package harness

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/jasondilworth56/orka/internal/safefile"
	"github.com/jasondilworth56/orka/internal/strictyaml"
)

// ClaudeCode is the name of the Claude Code Harness in the Project Settings.
const ClaudeCode = "claude-code"

// Pi is the name of the Pi Harness in the Project Settings.
const Pi = "pi"

// OpenCode is the name of the OpenCode Harness in the Project Settings.
const OpenCode = "opencode"

// Program gives the name of the program that runs the named Harness.
func Program(name string) string {
	if name == ClaudeCode {
		return "claude"
	}
	return name
}

// Harness is a Harness that orka can start, and the program that must be on the PATH to start it.
type Harness struct {
	Name    string
	Program string
}

// Known are the Harnesses that orka can start.
var Known = []Harness{{Name: ClaudeCode, Program: "claude"}, {Name: Pi, Program: "pi"}, {Name: OpenCode, Program: "opencode"}}

// CacheMaxAge is how long orka uses a cached list of models before it lists them again.
const CacheMaxAge = 24 * time.Hour

const (
	cacheVersion   = 1
	cacheSubfolder = "models"
	maxCacheSize   = 64 << 10
	// listTimeout limits the command that lists the models of a Harness, so a Harness that hangs cannot stop the loop.
	listTimeout = 30 * time.Second
)

// cachedList is the file in the cache that holds the models of one Harness.
type cachedList struct {
	Version int       `yaml:"version"`
	Listed  time.Time `yaml:"listed"`
	Models  []string  `yaml:"models"`
}

// isFresh reports whether a list made at listed is less than CacheMaxAge old. A list from the future, after the clock
// went back, is not fresh.
func isFresh(listed, now time.Time) bool {
	age := now.Sub(listed)
	return age >= 0 && age < CacheMaxAge
}

// Models gives the models of the named Harness from the cache in cacheFolder.
// If the cached list is missing, cannot be read or is older than CacheMaxAge, it lists the models again and caches them.
func Models(cacheFolder, name string, now time.Time) ([]string, error) {
	cachePath := cacheSubfolder + "/" + name + ".yaml"
	if cached, ok := readCache(cacheFolder, cachePath); ok && isFresh(cached.Listed, now) {
		return cached.Models, nil
	}
	models, err := list(name)
	if err != nil {
		return nil, err
	}
	if err := writeCache(cacheFolder, cachePath, cachedList{Version: cacheVersion, Listed: now.UTC(), Models: models}); err != nil {
		return nil, fmt.Errorf("cannot cache the models of %s: %w", name, err)
	}
	return models, nil
}

// list asks the Harness for its models. Claude Code cannot list them, so its list is the model names that its --model takes.
func list(name string) ([]string, error) {
	switch name {
	case ClaudeCode:
		return []string{"haiku", "sonnet", "opus"}, nil
	case Pi:
		return listPi()
	case OpenCode:
		return listOpenCodeModels()
	}
	return nil, fmt.Errorf("orka does not know the models of the Harness %q", name)
}

// listOpenCodeModels runs opencode models, and gives each line that is not empty as one model.
func listOpenCodeModels() ([]string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), listTimeout)
	defer cancel()
	output, err := exec.CommandContext(ctx, "opencode", "models").Output()
	if err != nil {
		return nil, fmt.Errorf("cannot list the models of opencode: %w", err)
	}
	var models []string
	for _, line := range strings.Split(string(output), "\n") {
		if model := strings.TrimSpace(line); model != "" {
			models = append(models, model)
		}
	}
	if len(models) == 0 {
		return nil, fmt.Errorf("opencode models gave no models")
	}
	return models, nil
}

// listPi gives each model in the table of pi --list-models as provider/model, which its --model takes.
func listPi() ([]string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), listTimeout)
	defer cancel()
	output, err := exec.CommandContext(ctx, "pi", "--list-models").Output()
	if err != nil {
		return nil, fmt.Errorf("pi --list-models: %w", err)
	}
	var models []string
	for index, line := range strings.Split(string(output), "\n") {
		columns := strings.Fields(line)
		if index == 0 || len(columns) < 2 {
			continue
		}
		models = append(models, columns[0]+"/"+columns[1])
	}
	if len(models) == 0 {
		return nil, fmt.Errorf("pi --list-models gave no models")
	}
	return models, nil
}

// readCache reads a cached list, and reports false if there is none that orka can use.
func readCache(cacheFolder, cachePath string) (cachedList, bool) {
	content, err := safefile.ReadRegular(cacheFolder, cachePath, maxCacheSize)
	if err != nil {
		return cachedList{}, false
	}
	var cached cachedList
	if problems := strictyaml.Decode(content, &cached); len(problems) > 0 || cached.Version != cacheVersion || len(cached.Models) == 0 {
		return cachedList{}, false
	}
	return cached, true
}

// writeCache writes a cached list, and makes the cache folder if it is missing.
func writeCache(cacheFolder, cachePath string, cached cachedList) error {
	if err := os.MkdirAll(cacheFolder, 0o700); err != nil {
		return err
	}
	if err := safefile.MakeFolders(cacheFolder, cacheSubfolder); err != nil {
		return err
	}
	content, err := yaml.Marshal(cached)
	if err != nil {
		return err
	}
	return safefile.WriteAtomic(cacheFolder, cachePath, content, 0o600, safefile.Stamp{})
}
