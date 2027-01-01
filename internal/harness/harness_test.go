package harness_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/jasondilworth56/orka/internal/harness"
	"github.com/jasondilworth56/orka/internal/testproject"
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

// TestTheModelsOfOpenCodeComeFromOpenCodeModels proves that the list of OpenCode is the list that its own command prints.
func TestTheModelsOfOpenCodeComeFromOpenCodeModels(t *testing.T) {
	setFakeOpenCode(t, "printf 'opencode/big-pickle\\n\\nopenrouter/model\\n'")

	models, err := harness.Models(t.TempDir(), harness.OpenCode, noon)

	if err != nil || !slices.Equal(models, []string{"opencode/big-pickle", "openrouter/model"}) {
		t.Fatalf("models = %v, %v", models, err)
	}
}

// TestAFailedOpenCodeModelsGivesAnErrorAndNoCache proves that orka does not cache a list it could not make.
func TestAFailedOpenCodeModelsGivesAnErrorAndNoCache(t *testing.T) {
	setFakeOpenCode(t, "exit 1")
	cacheFolder := t.TempDir()

	_, err := harness.Models(cacheFolder, harness.OpenCode, noon)

	if err == nil {
		t.Fatal("Models gave a list when opencode models failed")
	}
	if _, statErr := os.Stat(filepath.Join(cacheFolder, "models", "opencode.yaml")); !os.IsNotExist(statErr) {
		t.Fatalf("a cache file was written: %v", statErr)
	}
}

// TestAnOpenCodeListWithNoModelsIsAnError proves that an empty list from opencode is not a list of models.
func TestAnOpenCodeListWithNoModelsIsAnError(t *testing.T) {
	setFakeOpenCode(t, "echo")

	if _, err := harness.Models(t.TempDir(), harness.OpenCode, noon); err == nil {
		t.Fatal("Models gave an empty list of models")
	}
}

// setFakeOpenCode puts a fake opencode that runs script first on PATH for the test.
func setFakeOpenCode(t *testing.T, script string) {
	t.Helper()
	fake := testproject.FakeHarness(t, "opencode", script)
	t.Setenv("PATH", filepath.Dir(fake)+string(os.PathListSeparator)+os.Getenv("PATH"))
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
	if _, err := harness.Models(t.TempDir(), "codex", noon); err == nil {
		t.Fatal("Models gave a list for an unknown Harness")
	}
}

// TestTheModelsOfPiComeFromItsListAsProviderAndModel proves that orka reads the table of pi --list-models.
func TestTheModelsOfPiComeFromItsListAsProviderAndModel(t *testing.T) {
	fakePi := testproject.FakeHarness(t, "pi", `printf '%s\n' \
		"provider    model                     context  max-out  thinking  images" \
		"openrouter  ~anthropic/claude-latest  1M       128K     yes       yes" \
		"anthropic   claude-haiku-4-5          200K     64K      yes       yes"`)
	t.Setenv("PATH", filepath.Dir(fakePi)+string(os.PathListSeparator)+os.Getenv("PATH"))

	models, err := harness.Models(t.TempDir(), harness.Pi, noon)

	if err != nil || !slices.Equal(models, []string{"openrouter/~anthropic/claude-latest", "anthropic/claude-haiku-4-5"}) {
		t.Fatalf("models = %v, %v", models, err)
	}
}

// TestAPiThatListsNoModelsIsAnError proves that orka does not cache an empty list when pi prints only its header.
func TestAPiThatListsNoModelsIsAnError(t *testing.T) {
	fakePi := testproject.FakeHarness(t, "pi", `echo "provider  model  context"`)
	t.Setenv("PATH", filepath.Dir(fakePi)+string(os.PathListSeparator)+os.Getenv("PATH"))

	if models, err := harness.Models(t.TempDir(), harness.Pi, noon); err == nil {
		t.Fatalf("models = %v", models)
	}
}
