package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/jasondilworth56/orka/internal/github"
	"github.com/jasondilworth56/orka/internal/usersettings"
)

const maxPrivateKeySize = 16 << 10

// signInGitHubApp keeps a GitHub App's ID and private key in secrets.yaml, so that orka writes to GitHub as the app:
// orka sign-in github-app --id <app ID> --private-key <file>.
func signInGitHubApp(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("sign-in github-app", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	appID := flags.Int64("id", 0, "the App ID that GitHub shows on the app's settings page")
	keyPath := flags.String("private-key", "", "the private key file that GitHub gave for the app")
	if err := flags.Parse(args); err != nil {
		return refuse(stderr, err)
	}
	if flags.NArg() > 0 || *appID <= 0 || *keyPath == "" {
		return refuse(stderr, errors.New("use orka sign-in github-app --id <app ID> --private-key <file>"))
	}
	key, err := readPrivateKey(*keyPath)
	if err != nil {
		return refuse(stderr, err)
	}
	folder, err := usersettings.Folder()
	if err != nil {
		return refuse(stderr, err)
	}
	secrets, stamp, err := usersettings.ReadSecrets(folder)
	if err != nil {
		return refuse(stderr, err)
	}
	secrets.GitHubApp = &usersettings.GitHubApp{ID: *appID, PrivateKey: string(key)}
	if err := usersettings.WriteSecrets(folder, secrets, stamp); err != nil {
		return refuse(stderr, err)
	}
	_, _ = fmt.Fprintf(stdout, "orka: orka now writes to GitHub as the GitHub App %d. orka keeps a copy of the key, so you can delete %s.\n", *appID, *keyPath)
	warnIfInGit(folder, stderr)
	return 0
}

// readPrivateKey reads the key file, and refuses a file that is not an app private key.
func readPrivateKey(keyPath string) ([]byte, error) {
	file, err := os.Open(keyPath) //nolint:gosec // The person names the file to read.
	if err != nil {
		return nil, err
	}
	defer file.Close()
	key, err := io.ReadAll(io.LimitReader(file, maxPrivateKeySize))
	if err != nil {
		return nil, err
	}
	if _, err := github.ParsePrivateKey(key); err != nil {
		return nil, fmt.Errorf("%s: %w", keyPath, err)
	}
	return key, nil
}

// signOutGitHubApp removes the GitHub App from secrets.yaml, so that orka uses the person's own token again.
func signOutGitHubApp(stdout, stderr io.Writer) int {
	folder, err := usersettings.Folder()
	if err != nil {
		return refuse(stderr, err)
	}
	secrets, stamp, err := usersettings.ReadSecrets(folder)
	if err != nil {
		return refuse(stderr, err)
	}
	if secrets.GitHubApp != nil {
		secrets.GitHubApp = nil
		if err := usersettings.WriteSecrets(folder, secrets, stamp); err != nil {
			return refuse(stderr, err)
		}
	}
	_, _ = fmt.Fprintln(stdout, "orka: orka writes to GitHub with your own token.")
	return 0
}
