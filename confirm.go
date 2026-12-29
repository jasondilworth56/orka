package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	"github.com/jasondilworth56/orka/internal/safetext"
	"github.com/jasondilworth56/orka/internal/settings"
	"github.com/jasondilworth56/orka/internal/usersettings"
)

// confirmCommands shows each program Worker command that the person has not allowed in this project folder, and
// asks for a yes before orka runs it, as direnv allow does. A yes adds the commands to allowed.yaml.
func confirmCommands(projectFolder string, loaded settings.Settings, stdin io.Reader, stderr io.Writer) error {
	folder, err := usersettings.Folder()
	if err != nil {
		return err
	}
	allowed, _, err := usersettings.ReadAllowed(folder)
	if err != nil {
		return err
	}
	workerNames := unallowedWorkers(projectFolder, loaded, allowed)
	if len(workerNames) == 0 {
		return nil
	}
	hashes := make([]string, len(workerNames))
	for index, workerName := range workerNames {
		command := loaded.Workers[workerName].Command
		hashes[index] = usersettings.CommandHash(projectFolder, command)
		_, _ = fmt.Fprintf(stderr, "orka: workers.%s.command is new or changed:\n  %s\n", workerName, safetext.Escape(command))
	}
	_, _ = fmt.Fprintln(stderr, "orka: a yes covers the text of each command, not the files that it runs.")
	_, _ = fmt.Fprint(stderr, "orka: allow these commands? [y/N] ")
	if !readYes(stdin) {
		_, _ = fmt.Fprintln(stderr)
		return notAllowed(workerNames)
	}
	return usersettings.AllowCommands(folder, hashes)
}

// unallowedWorkers gives the names of the program Workers whose command allowed does not hold, in name order.
func unallowedWorkers(projectFolder string, loaded settings.Settings, allowed usersettings.Allowed) []string {
	var workerNames []string
	for _, workerName := range slices.Sorted(maps.Keys(loaded.Workers)) {
		worker := loaded.Workers[workerName]
		if worker.Kind == "program" && !allowed.Has(projectFolder, worker.Command) {
			workerNames = append(workerNames, workerName)
		}
	}
	return workerNames
}

// notAllowed gives one error line for each Worker whose command the person did not allow.
func notAllowed(workerNames []string) error {
	problems := make([]error, len(workerNames))
	for index, workerName := range workerNames {
		problems[index] = fmt.Errorf("workers.%s.command is not allowed: start orka in a terminal and answer y to allow it", workerName)
	}
	return errors.Join(problems...)
}

// readYes reads one line from stdin and reports whether it is y or yes, in any case. An empty stdin is a no.
func readYes(stdin io.Reader) bool {
	line, _ := bufio.NewReader(stdin).ReadString('\n')
	answer := strings.ToLower(strings.TrimSpace(line))
	return answer == "y" || answer == "yes"
}
