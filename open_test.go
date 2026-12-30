package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

// fakeOpener puts a script named name on PATH. The script writes each argument on its own line to the file that it returns.
func fakeOpener(t *testing.T, name string, exitCode int) string {
	t.Helper()
	folder := t.TempDir()
	argumentsFile := filepath.Join(folder, "arguments")
	script := "#!/bin/sh\nfor argument in \"$@\"; do printf '%s\\n' \"$argument\" >> '" + argumentsFile + "'; done\necho opener says no\nexit " + strconv.Itoa(exitCode) + "\n"
	if err := os.WriteFile(filepath.Join(folder, name), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", folder+string(os.PathListSeparator)+os.Getenv("PATH"))
	return argumentsFile
}

// systemOpener gives the name of the opener of this machine, or skips the test on a machine that has none.
func systemOpener(t *testing.T) string {
	t.Helper()
	switch runtime.GOOS {
	case "darwin":
		return "open"
	case "linux":
		return "xdg-open"
	}
	t.Skip("orka has no system opener on " + runtime.GOOS)
	return ""
}

// TestTheSystemOpenerGetsTheAddressAsOneArgument proves that a space in the address does not split it, and that no shell reads it.
func TestTheSystemOpenerGetsTheAddressAsOneArgument(t *testing.T) {
	argumentsFile := fakeOpener(t, systemOpener(t), 0)
	address := "/home/me/my project/.tasks/a b;touch x.md"

	if err := openAddress(address); err != nil {
		t.Fatal(err)
	}

	written, err := os.ReadFile(argumentsFile)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(written); got != address+"\n" {
		t.Errorf("opener arguments = %q, want %q", got, address+"\n")
	}
}

// TestAFailedSystemOpenerGivesItsOutputInTheError proves that the board can show why the address did not open.
func TestAFailedSystemOpenerGivesItsOutputInTheError(t *testing.T) {
	fakeOpener(t, systemOpener(t), 1)

	err := openAddress("https://example.com/issues/1")

	if err == nil || !strings.Contains(err.Error(), "opener says no") {
		t.Fatalf("error = %v, want the output of the opener", err)
	}
}
