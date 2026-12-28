// Package testproject makes project folders for tests. Only tests import it.
package testproject

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// WithTasks makes a project folder with a .tasks folder that holds the given files.
func WithTasks(t *testing.T, files map[string]string) string {
	t.Helper()
	project := t.TempDir()
	if err := os.Mkdir(filepath.Join(project, ".tasks"), 0o750); err != nil {
		t.Fatal(err)
	}
	for name, content := range files {
		WriteTask(t, project, name, content)
	}
	return project
}

// WriteTask writes one file in the Tasks folder in one step, so a loop pass never sees it half written.
func WriteTask(t *testing.T, project, name, content string) {
	t.Helper()
	temporary := filepath.Join(project, ".tasks", ".writing-"+name)
	if err := os.WriteFile(temporary, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(temporary, filepath.Join(project, ".tasks", name)); err != nil {
		t.Fatal(err)
	}
}

// WriteSettings writes .orka/settings.yaml in the project, and makes .orka if it is missing.
func WriteSettings(t *testing.T, project, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(project, ".orka"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, ".orka", "settings.yaml"), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// AssertContains fails the test if the text does not contain each of the wanted parts.
func AssertContains(t *testing.T, text string, wanted ...string) {
	t.Helper()
	for _, part := range wanted {
		if !strings.Contains(text, part) {
			t.Errorf("%q does not contain %q", text, part)
		}
	}
}

// WriteRunRecord writes a Run Record by hand, as a person, a pushed commit or an earlier copy of orka could leave it.
func WriteRunRecord(t *testing.T, project, taskID, name, content string) {
	t.Helper()
	folder := filepath.Join(project, ".tasks", ".runs", taskID)
	if err := os.MkdirAll(folder, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, name), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// Git runs git in the project and fails the test if git fails.
func Git(t *testing.T, project string, args ...string) {
	t.Helper()
	if output, err := exec.Command("git", append([]string{"-C", project}, args...)...).CombinedOutput(); err != nil { //nolint:gosec // Only tests call it, with their own arguments.
		t.Fatalf("git %v: %v: %s", args, err, output)
	}
}
