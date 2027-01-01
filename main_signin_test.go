package main_test

import (
	"bufio"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jasondilworth56/orka/internal/testproject"
	"github.com/jasondilworth56/orka/internal/testtools/fakeopenrouter"
)

// withFakeOpenRouter starts a fake OpenRouter, points orka at it, and gives orka an empty User Settings folder.
// A fake open and xdg-open first on the PATH stop orka from opening a real browser.
func withFakeOpenRouter(t *testing.T) (*fakeopenrouter.Server, string) {
	t.Helper()
	server := fakeopenrouter.New()
	t.Cleanup(server.Close)
	home := filepath.Join(t.TempDir(), "orka")
	openers := t.TempDir()
	for _, opener := range []string{"open", "xdg-open"} {
		if err := os.WriteFile(filepath.Join(openers, opener), []byte("#!/bin/sh\nexit 0\n"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("ORKA_OPENROUTER_URL", server.URL)
	t.Setenv("ORKA_HOME", home)
	t.Setenv("PATH", openers+string(os.PathListSeparator)+os.Getenv("PATH"))
	return server, home
}

// signIn runs orka sign-in openrouter, opens the address that it prints as a browser does, and gives orka's output and exit code.
func signIn(t *testing.T, server *fakeopenrouter.Server) (string, string, int) {
	t.Helper()
	return signInWith(t, server, func(address string) { visit(address) })
}

// visit opens address as a browser does, and follows each redirect. It gives the last status, or 0 if the request failed.
func visit(address string) int {
	response, err := http.Get(address) //nolint:gosec // Only tests call it, with the address that orka printed.
	if err != nil {
		return 0
	}
	_, _ = io.Copy(io.Discard, response.Body)
	_ = response.Body.Close()
	return response.StatusCode
}

// signInWith runs orka sign-in openrouter, gives the address that it prints to browse, and gives orka's output and exit code.
func signInWith(t *testing.T, server *fakeopenrouter.Server, browse func(address string)) (string, string, int) {
	t.Helper()
	return runSignIn(t, server, []string{"openrouter"}, func(address string, _ io.Writer) { browse(address) })
}

// signInWithoutBrowser runs orka sign-in openrouter --no-browser, opens the address on the page, and types typeCode of the page body.
// It gives orka's output and exit code.
func signInWithoutBrowser(t *testing.T, server *fakeopenrouter.Server, typeCode func(page string) string) (string, string, int) {
	t.Helper()
	return runSignIn(t, server, []string{"openrouter", "--no-browser"}, func(address string, stdin io.Writer) {
		_, _ = io.WriteString(stdin, typeCode(page(address))+"\n")
	})
}

// page gives the body of the page at address, or "" if the request failed.
func page(address string) string {
	response, err := http.Get(address) //nolint:gosec // Only tests call it, with the address that orka printed.
	if err != nil {
		return ""
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(response.Body)
	return string(body)
}

// runSignIn runs orka sign-in with args, gives each address that it prints and its stdin to onAddress, and gives orka's output and exit code.
func runSignIn(t *testing.T, server *fakeopenrouter.Server, args []string, onAddress func(address string, stdin io.Writer)) (string, string, int) {
	t.Helper()
	command := exec.Command(orkaBinary, append([]string{"sign-in"}, args...)...)
	stdin, err := command.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer stdin.Close()
	stdout, err := command.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderr strings.Builder
	command.Stderr = &stderr
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	var printed strings.Builder
	scanner := bufio.NewScanner(stdout)
	for scanner.Scan() {
		line := scanner.Text()
		printed.WriteString(line + "\n")
		if strings.HasPrefix(line, server.URL+"/auth?") {
			onAddress(line, stdin)
		}
	}
	err = command.Wait()
	code := 0
	if exitError, isExit := err.(*exec.ExitError); isExit {
		code = exitError.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return printed.String(), stderr.String(), code
}

// startupRouting starts orka in a new project and gives its Routing line.
func startupRouting(t *testing.T) string {
	t.Helper()
	return startupRoutingWith(t, validSettings)
}

// startupRoutingWith starts orka in a new project with the settings text and gives its Routing line.
func startupRoutingWith(t *testing.T, settingsText string) string {
	t.Helper()
	orka := start(t, project(t, settingsText, nil))
	line := orka.waitForLine(t, "Routing: ")
	orka.stop(t)
	return line
}

// TestTheSignInWritesTheKeyToSecretsYamlAtMode0600 proves that only the person can read the key file.
func TestTheSignInWritesTheKeyToSecretsYamlAtMode0600(t *testing.T) {
	server, home := withFakeOpenRouter(t)

	stdout, stderr, code := signIn(t, server)

	info, err := os.Stat(filepath.Join(home, "secrets.yaml"))
	if code != 0 || err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("sign-in = %q, %q, %d; secrets.yaml = %v, %v", stdout, stderr, code, info, err)
	}
	content, _ := os.ReadFile(filepath.Join(home, "secrets.yaml"))
	if string(content) != "version: 1\nopenrouter:\n    key: "+fakeopenrouter.Key+"\n" {
		t.Fatalf("secrets.yaml = %q", content)
	}
}

// TestTheSignInNeverPrintsTheKey proves that the key does not go to the terminal or to a log of it.
func TestTheSignInNeverPrintsTheKey(t *testing.T) {
	server, _ := withFakeOpenRouter(t)

	stdout, stderr, _ := signIn(t, server)

	if strings.Contains(stdout+stderr, fakeopenrouter.Key) {
		t.Fatalf("sign-in printed the key: %q, %q", stdout, stderr)
	}
}

// TestRoutingIsOffBeforeTheSignInAndOnAfterIt proves that the sign-in is what turns Routing on.
func TestRoutingIsOffBeforeTheSignInAndOnAfterIt(t *testing.T) {
	server, _ := withFakeOpenRouter(t)
	before := startupRouting(t)

	stdout, _, code := signIn(t, server)

	after := startupRouting(t)
	if !strings.HasSuffix(before, "Routing: off") || code != 0 || !strings.Contains(stdout, "Routing is on.") || !strings.HasSuffix(after, "Routing: on") {
		t.Fatalf("before = %q, sign-in = %q, %d, after = %q", before, stdout, code, after)
	}
}

// TestTheProjectSettingsCanTurnRoutingOffAfterTheSignIn proves the override of the User Settings for one project.
func TestTheProjectSettingsCanTurnRoutingOffAfterTheSignIn(t *testing.T) {
	server, _ := withFakeOpenRouter(t)
	if _, _, code := signIn(t, server); code != 0 {
		t.Fatalf("sign-in exit code = %d", code)
	}

	line := startupRoutingWith(t, "version: 1\nrouting: false\nsource:\n  kind: markdown\n")

	if !strings.HasSuffix(line, "Routing: off for this project") {
		t.Fatalf("Routing line = %q", line)
	}
}

// TestACallbackWithTheWrongStateGivesNoKeyAndDoesNotStopTheSignIn proves that a stray local request can neither give orka a key nor stop the sign-in.
func TestACallbackWithTheWrongStateGivesNoKeyAndDoesNotStopTheSignIn(t *testing.T) {
	server, home := withFakeOpenRouter(t)
	secretsPath := filepath.Join(home, "secrets.yaml")
	var strayStatus int
	var statAfterStray error
	browse := func(address string) {
		strayStatus = visit(strings.Replace(address, "&state=", "&state=not-", 1))
		_, statAfterStray = os.Stat(secretsPath)
		visit(address)
	}

	stdout, stderr, code := signInWith(t, server, browse)

	content, _ := os.ReadFile(secretsPath)
	if strayStatus != http.StatusBadRequest || !os.IsNotExist(statAfterStray) {
		t.Fatalf("stray callback status = %d; secrets.yaml stat after it = %v", strayStatus, statAfterStray)
	}
	if code != 0 || !strings.Contains(string(content), fakeopenrouter.Key) {
		t.Fatalf("sign-in = %q, %q, %d; secrets.yaml = %q", stdout, stderr, code, content)
	}
}

// TestARefusedKeyExchangeGivesAnErrorWithoutTheAnswerBody proves that an OpenRouter refusal cannot put a key in the terminal.
func TestARefusedKeyExchangeGivesAnErrorWithoutTheAnswerBody(t *testing.T) {
	server, home := withFakeOpenRouter(t)
	server.RefuseKeys()

	stdout, stderr, code := signIn(t, server)

	_, err := os.Stat(filepath.Join(home, "secrets.yaml"))
	if code != 1 || !strings.Contains(stderr, "HTTP 403") || !os.IsNotExist(err) {
		t.Fatalf("sign-in = %q, %d; secrets.yaml stat = %v", stderr, code, err)
	}
	if strings.Contains(stdout+stderr, "forbidden") || strings.Contains(stdout+stderr, fakeopenrouter.Key) {
		t.Fatalf("sign-in printed the answer body: %q, %q", stdout, stderr)
	}
}

// TestTheSignOutTurnsRoutingOff proves that orka sign-out openrouter removes the key.
func TestTheSignOutTurnsRoutingOff(t *testing.T) {
	server, home := withFakeOpenRouter(t)
	signIn(t, server)

	stdout, _, code := runOrka(t, t.TempDir(), nil, "sign-out", "openrouter")

	content, _ := os.ReadFile(filepath.Join(home, "secrets.yaml"))
	if code != 0 || !strings.Contains(stdout, "Routing is off.") || strings.Contains(string(content), "key") {
		t.Fatalf("sign-out = %q, %d; secrets.yaml = %q", stdout, code, content)
	}
	if line := startupRouting(t); !strings.HasSuffix(line, "Routing: off") {
		t.Fatalf("Routing line after the sign-out = %q", line)
	}
}

// writeSecrets writes secrets.yaml in the User Settings folder with mode perm.
func writeSecrets(t *testing.T, home, content string, perm os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(home, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(home, "secrets.yaml")
	if err := os.WriteFile(path, []byte(content), perm); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, perm); err != nil {
		t.Fatal(err)
	}
}

// TestTheSignInSetsAnExistingSecretsYamlToMode0600 proves that a secrets.yaml at mode 0400 does not stay at that mode.
func TestTheSignInSetsAnExistingSecretsYamlToMode0600(t *testing.T) {
	server, home := withFakeOpenRouter(t)
	writeSecrets(t, home, "version: 1\n", 0o400)

	stdout, stderr, code := signIn(t, server)

	info, err := os.Stat(filepath.Join(home, "secrets.yaml"))
	if code != 0 || err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("sign-in = %q, %q, %d; secrets.yaml = %v, %v", stdout, stderr, code, info, err)
	}
}

// TestOrkaRefusesASecretsYamlThatOthersCanRead proves that orka does not use a key that other users could copy.
func TestOrkaRefusesASecretsYamlThatOthersCanRead(t *testing.T) {
	_, home := withFakeOpenRouter(t)
	writeSecrets(t, home, "version: 1\nopenrouter:\n  key: sk-or-v1-x\n", 0o644)

	message := refusal(t, project(t, validSettings, nil))

	testproject.AssertContains(t, message, "secrets.yaml: other users can read or change this file: run chmod 600 ")
}

// TestOrkaRefusesASecretsYamlOfAnUnknownVersion proves that orka does not guess at a format that a newer orka wrote.
func TestOrkaRefusesASecretsYamlOfAnUnknownVersion(t *testing.T) {
	_, home := withFakeOpenRouter(t)
	writeSecrets(t, home, "version: 2\n", 0o600)

	message := refusal(t, project(t, validSettings, nil))

	testproject.AssertContains(t, message, "secrets.yaml: version is 2, but this orka reads only version 1")
}

// TestOrkaWarnsWhenSecretsYamlIsInsideAGitRepo proves the warning for a User Settings folder in a dotfiles repo.
func TestOrkaWarnsWhenSecretsYamlIsInsideAGitRepo(t *testing.T) {
	server, home := withFakeOpenRouter(t)
	if err := os.MkdirAll(home, 0o700); err != nil {
		t.Fatal(err)
	}
	testproject.Git(t, home, "init", "--quiet")

	_, stderr, code := signIn(t, server)

	orka := start(t, project(t, validSettings, nil))
	line := orka.waitForLine(t, "Secrets in git: ")
	orka.stop(t)
	if code != 0 || !strings.Contains(stderr, "orka: warning: secrets.yaml is inside a git repo") || !strings.Contains(line, "set ORKA_HOME to a folder outside the repo") {
		t.Fatalf("sign-in stderr = %q, %d; start-up line = %q", stderr, code, line)
	}
}

// shownCode types the code that the sign-in page shows, as a person does.
func shownCode(page string) string { return page }

// TestTheSignInWithNoBrowserWritesTheKeyToSecretsYamlAtMode0600 proves that a person in an SSH session can sign in with a browser on another machine.
func TestTheSignInWithNoBrowserWritesTheKeyToSecretsYamlAtMode0600(t *testing.T) {
	server, home := withFakeOpenRouter(t)

	stdout, stderr, code := signInWithoutBrowser(t, server, shownCode)

	info, err := os.Stat(filepath.Join(home, "secrets.yaml"))
	if code != 0 || err != nil || info.Mode().Perm() != 0o600 || !strings.Contains(stdout, "Routing is on.") {
		t.Fatalf("sign-in = %q, %q, %d; secrets.yaml = %v, %v", stdout, stderr, code, info, err)
	}
	content, _ := os.ReadFile(filepath.Join(home, "secrets.yaml"))
	if string(content) != "version: 1\nopenrouter:\n    key: "+fakeopenrouter.Key+"\n" {
		t.Fatalf("secrets.yaml = %q", content)
	}
}

// TestTheSignInWithNoBrowserSendsNoCallbackURLAndNoState proves that OpenRouter shows the code in place of a redirect to this machine.
func TestTheSignInWithNoBrowserSendsNoCallbackURLAndNoState(t *testing.T) {
	server, _ := withFakeOpenRouter(t)

	signInWithoutBrowser(t, server, shownCode)

	queries := server.AuthQueries()
	if len(queries) != 1 || queries[0].Has("callback_url") || queries[0].Has("state") || queries[0].Get("code_challenge") == "" {
		t.Fatalf("auth queries = %v", queries)
	}
}

// TestTheSignInWithNoBrowserNeverPrintsTheKey proves that the key does not go to the terminal in the sign-in with a code.
func TestTheSignInWithNoBrowserNeverPrintsTheKey(t *testing.T) {
	server, _ := withFakeOpenRouter(t)

	stdout, stderr, _ := signInWithoutBrowser(t, server, shownCode)

	if strings.Contains(stdout+stderr, fakeopenrouter.Key) {
		t.Fatalf("sign-in printed the key: %q, %q", stdout, stderr)
	}
}

// TestAnEmptyCodeStopsTheSignInWithNoBrowserAndWritesNoSecretsYaml proves that Enter with no code does not wait or write a file.
func TestAnEmptyCodeStopsTheSignInWithNoBrowserAndWritesNoSecretsYaml(t *testing.T) {
	server, home := withFakeOpenRouter(t)

	_, stderr, code := signInWithoutBrowser(t, server, func(string) string { return "  " })

	_, err := os.Stat(filepath.Join(home, "secrets.yaml"))
	if code != 1 || !strings.Contains(stderr, "no code was typed: start the sign-in again") || !os.IsNotExist(err) {
		t.Fatalf("sign-in = %q, %d; secrets.yaml stat = %v", stderr, code, err)
	}
}

// TestAWrongCodeGivesAnErrorWithoutTheAnswerBody proves that a refused code in the sign-in with no browser cannot put a key in the terminal.
func TestAWrongCodeGivesAnErrorWithoutTheAnswerBody(t *testing.T) {
	server, home := withFakeOpenRouter(t)
	server.RefuseKeys()

	stdout, stderr, code := signInWithoutBrowser(t, server, shownCode)

	_, err := os.Stat(filepath.Join(home, "secrets.yaml"))
	if code != 1 || !strings.Contains(stderr, "HTTP 403") || !os.IsNotExist(err) {
		t.Fatalf("sign-in = %q, %d; secrets.yaml stat = %v", stderr, code, err)
	}
	if strings.Contains(stdout+stderr, "forbidden") || strings.Contains(stdout+stderr, fakeopenrouter.Key) {
		t.Fatalf("sign-in printed the answer body: %q, %q", stdout, stderr)
	}
}

// TestTheBrowserSignInPrintsTheHintAboutNoBrowser proves that a person with the browser on another machine learns about --no-browser.
func TestTheBrowserSignInPrintsTheHintAboutNoBrowser(t *testing.T) {
	server, _ := withFakeOpenRouter(t)

	stdout, _, _ := signIn(t, server)

	testproject.AssertContains(t, stdout, "orka: if your browser is on another machine, stop and run orka sign-in openrouter --no-browser")
}

// TestOrkaRefusesAnUnknownArgumentToSignInOpenRouter proves that a mistyped flag does not start a sign-in.
func TestOrkaRefusesAnUnknownArgumentToSignInOpenRouter(t *testing.T) {
	_, home := withFakeOpenRouter(t)

	_, stderr, code := runOrka(t, t.TempDir(), nil, "sign-in", "openrouter", "--no-brower")

	_, err := os.Stat(filepath.Join(home, "secrets.yaml"))
	if code != 1 || !strings.Contains(stderr, "use orka sign-in openrouter [--no-browser]") || !os.IsNotExist(err) {
		t.Fatalf("sign-in = %q, %d; secrets.yaml stat = %v", stderr, code, err)
	}
}
