// Package harness knows the models of each Harness that orka can start, and keeps a cached list of them.
package harness

import (
	"fmt"
	"os"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/jasondilworth56/orka/internal/safefile"
	"github.com/jasondilworth56/orka/internal/strictyaml"
)

// ClaudeCode is the name of the Claude Code Harness in the Project Settings.
const ClaudeCode = "claude-code"

// CacheMaxAge is how long orka uses a cached list of models before it lists them again.
const CacheMaxAge = 24 * time.Hour

const (
	cacheVersion   = 1
	cacheSubfolder = "models"
	maxCacheSize   = 64 << 10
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
	}
	return nil, fmt.Errorf("orka does not know the models of the Harness %q", name)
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
