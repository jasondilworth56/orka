package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"runtime"

	"github.com/jasondilworth56/orka/internal/openrouter"
	"github.com/jasondilworth56/orka/internal/usersettings"
)

// signIn signs the person in to a service and keeps the key in secrets.yaml: orka sign-in openrouter [--no-browser].
// It turns Routing on. It never prints the key.
func signIn(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) > 0 && args[0] == "github-app" {
		return signInGitHubApp(args[1:], stdout, stderr)
	}
	noBrowser := len(args) == 2 && args[1] == "--no-browser"
	if len(args) == 0 || args[0] != "openrouter" || (len(args) > 1 && !noBrowser) {
		return refuse(stderr, errors.New("use orka sign-in openrouter [--no-browser], or orka sign-in github-app --id <app ID> --private-key <file>"))
	}
	folder, err := usersettings.Folder()
	if err != nil {
		return refuse(stderr, err)
	}
	// Read first, so that a secrets.yaml that orka refuses stops the sign-in before the person does it.
	secrets, stamp, err := usersettings.ReadSecrets(folder)
	if err != nil {
		return refuse(stderr, err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	key, err := signInToOpenRouter(ctx, noBrowser, stdin, stdout)
	if err != nil {
		return refuse(stderr, err)
	}
	secrets.OpenRouter = &usersettings.OpenRouter{Key: key}
	if err := usersettings.WriteSecrets(folder, secrets, stamp); err != nil {
		return refuse(stderr, err)
	}
	_, _ = fmt.Fprintln(stdout, "orka: signed in to OpenRouter. Routing is on.")
	warnIfInGit(folder, stderr)
	return 0
}

// signInToOpenRouter gives the key from the sign-in with a browser on this machine, or from a code that the person types.
func signInToOpenRouter(ctx context.Context, noBrowser bool, stdin io.Reader, stdout io.Writer) (string, error) {
	if noBrowser {
		return openrouter.SignInWithCode(ctx, openRouterURL(), stdin, stdout)
	}
	_, _ = fmt.Fprintln(stdout, "orka: if your browser is on another machine, stop and run orka sign-in openrouter --no-browser")
	return openrouter.SignIn(ctx, openRouterURL(), openBrowser, stdout)
}

// signOut removes the key of a service from secrets.yaml: orka sign-out openrouter. It turns Routing off.
func signOut(args []string, stdout, stderr io.Writer) int {
	if len(args) == 1 && args[0] == "github-app" {
		return signOutGitHubApp(stdout, stderr)
	}
	if len(args) != 1 || args[0] != "openrouter" {
		return refuse(stderr, errors.New("use orka sign-out openrouter, or orka sign-out github-app"))
	}
	folder, err := usersettings.Folder()
	if err != nil {
		return refuse(stderr, err)
	}
	secrets, stamp, err := usersettings.ReadSecrets(folder)
	if err != nil {
		return refuse(stderr, err)
	}
	if secrets.OpenRouter == nil {
		_, _ = fmt.Fprintln(stdout, "orka: not signed in to OpenRouter. Routing is off.")
		return 0
	}
	secrets.OpenRouter = nil
	if err := usersettings.WriteSecrets(folder, secrets, stamp); err != nil {
		return refuse(stderr, err)
	}
	_, _ = fmt.Fprintln(stdout, "orka: signed out of OpenRouter. Routing is off.")
	_, _ = fmt.Fprintln(stdout, "orka: the key still works at OpenRouter. To stop it, delete the key \"orka\" at https://openrouter.ai/settings/keys")
	return 0
}

// openRouterURL gives the address of OpenRouter. ORKA_OPENROUTER_URL points orka at another one, for tests.
func openRouterURL() string {
	if address := os.Getenv("ORKA_OPENROUTER_URL"); address != "" {
		return address
	}
	return openrouter.BaseURL
}

// openBrowser asks the system to open address in the browser.
func openBrowser(address string) error {
	opener := "xdg-open"
	if runtime.GOOS == "darwin" {
		opener = "open"
	}
	return exec.Command(opener, address).Run() //nolint:gosec // The address is orka's own sign-in address.
}

// warnIfInGit warns on stderr when git can see secrets.yaml in folder.
func warnIfInGit(folder string, stderr io.Writer) {
	if usersettings.GitCanSeeSecrets(folder) {
		_, _ = fmt.Fprintln(stderr, "orka: warning: "+usersettings.GitWarning)
	}
}
