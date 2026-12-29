package harness_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/jasondilworth56/orka/internal/harness"
)

var noon = time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)

// writeCachedList puts a cached list of Claude Code models in cacheFolder, as if orka listed them at listed.
func writeCachedList(t *testing.T, cacheFolder string, listed time.Time, model string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(cacheFolder, "models"), 0o700); err != nil {
		t.Fatal(err)
	}
	content := "version: 1\nlisted: " + listed.Format(time.RFC3339) + "\nmodels: [" + model + "]\n"
	if err := os.WriteFile(filepath.Join(cacheFolder, "models", "claude-code.yaml"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// TestTheModelsOfClaudeCodeAreTheNamesThatItsModelFlagTakes proves the list that the Claude Code adapter gives.
func TestTheModelsOfClaudeCodeAreTheNamesThatItsModelFlagTakes(t *testing.T) {
	models, err := harness.Models(t.TempDir(), harness.ClaudeCode, noon)

	if err != nil || !slices.Equal(models, []string{"haiku", "sonnet", "opus"}) {
		t.Fatalf("models = %v, %v", models, err)
	}
}

// TestTheFirstListIsWrittenToTheCache proves that orka keeps the list of models in the cache folder.
func TestTheFirstListIsWrittenToTheCache(t *testing.T) {
	cacheFolder := filepath.Join(t.TempDir(), "cache")

	if _, err := harness.Models(cacheFolder, harness.ClaudeCode, noon); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(filepath.Join(cacheFolder, "models", "claude-code.yaml")); err != nil {
		t.Fatalf("no cache file: %v", err)
	}
}

// TestAListInTheCacheThatIsNewerThanADayIsUsed proves that orka reads the cache and does not list the models again.
func TestAListInTheCacheThatIsNewerThanADayIsUsed(t *testing.T) {
	cacheFolder := t.TempDir()
	writeCachedList(t, cacheFolder, noon.Add(-time.Hour), "cached-model")

	models, err := harness.Models(cacheFolder, harness.ClaudeCode, noon)

	if err != nil || !slices.Equal(models, []string{"cached-model"}) {
		t.Fatalf("models = %v, %v", models, err)
	}
}

// TestAListInTheCacheThatIsOlderThanADayIsListedAgain proves that the cache cannot keep an old list for ever.
func TestAListInTheCacheThatIsOlderThanADayIsListedAgain(t *testing.T) {
	cacheFolder := t.TempDir()
	writeCachedList(t, cacheFolder, noon.Add(-harness.CacheMaxAge), "cached-model")

	models, err := harness.Models(cacheFolder, harness.ClaudeCode, noon)

	if err != nil || slices.Contains(models, "cached-model") {
		t.Fatalf("models = %v, %v", models, err)
	}
}

// TestAListInTheCacheFromTheFutureIsListedAgain proves that a clock that goes back cannot keep an old list in use.
func TestAListInTheCacheFromTheFutureIsListedAgain(t *testing.T) {
	cacheFolder := t.TempDir()
	writeCachedList(t, cacheFolder, noon.Add(time.Hour), "cached-model")

	models, err := harness.Models(cacheFolder, harness.ClaudeCode, noon)

	if err != nil || slices.Contains(models, "cached-model") {
		t.Fatalf("models = %v, %v", models, err)
	}
}

// TestACacheFileThatOrkaCannotReadIsListedAgain proves that a broken cache file does not stop Routing.
func TestACacheFileThatOrkaCannotReadIsListedAgain(t *testing.T) {
	cacheFolder := t.TempDir()
	writeCachedList(t, cacheFolder, noon, "a: [")

	models, err := harness.Models(cacheFolder, harness.ClaudeCode, noon)

	if err != nil || !slices.Contains(models, "sonnet") {
		t.Fatalf("models = %v, %v", models, err)
	}
}

// TestAHarnessThatOrkaDoesNotKnowIsAnError proves that orka never makes up a list of models.
func TestAHarnessThatOrkaDoesNotKnowIsAnError(t *testing.T) {
	if _, err := harness.Models(t.TempDir(), "pi", noon); err == nil {
		t.Fatal("Models gave a list for an unknown Harness")
	}
}
