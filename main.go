// Command orka reads Tasks from a Source and gives each Step of each Task to a Worker.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/jasondilworth56/orka/internal/event"
	"github.com/jasondilworth56/orka/internal/gittrack"
	"github.com/jasondilworth56/orka/internal/lock"
	"github.com/jasondilworth56/orka/internal/loop"
	"github.com/jasondilworth56/orka/internal/markdown"
	"github.com/jasondilworth56/orka/internal/printer"
	"github.com/jasondilworth56/orka/internal/safetext"
	"github.com/jasondilworth56/orka/internal/settings"
	"github.com/jasondilworth56/orka/internal/worker"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// run sends "orka report ..." to report, and otherwise starts orka in the current folder.
// It returns 0 after Ctrl-C or SIGTERM, and 1 if orka refuses to start.
func run(args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 && args[0] == "report" {
		return report(args[1:], stdout, stderr)
	}
	flags := flag.NewFlagSet("orka", flag.ContinueOnError)
	// The flag package prints the bad flag as it is, so refuse prints the error escaped.
	flags.SetOutput(io.Discard)
	if err := flags.Parse(args); err != nil {
		return refuse(stderr, err)
	}
	if flags.NArg() > 0 {
		return refuse(stderr, errors.New("orka takes no arguments"))
	}

	projectFolder, err := os.Getwd()
	if err != nil {
		return refuse(stderr, fmt.Errorf("cannot find the current folder: %w", err))
	}
	loaded, err := settings.Load(projectFolder)
	if err != nil {
		return refuse(stderr, err)
	}
	markdownSource, err := markdown.Open(projectFolder)
	if err != nil {
		return refuse(stderr, err)
	}
	for _, private := range []string{worker.LogsFolder, worker.PIDsPath} {
		if gittrack.Tracked(projectFolder, private) {
			return refuse(stderr, fmt.Errorf("git tracks %s: run git rm -r --cached %s and add it to .gitignore", private, private))
		}
	}
	held, err := lock.Take(projectFolder)
	if err != nil {
		return refuse(stderr, err)
	}
	// The kernel releases the lock when the process ends, so a failed Release changes nothing.
	defer func() { _ = held.Release() }()

	ctx, kill := stopSignals()

	events := make(chan event.Event)
	printed := make(chan struct{})
	go func() {
		printer.Print(stdout, events)
		close(printed)
	}()
	loop.Run(ctx, markdownSource, loop.Config{Settings: loaded, ProjectFolder: projectFolder, Kill: kill}, events)
	<-printed
	return 0
}

// stopSignals returns a context that ends on the first Ctrl-C or SIGTERM, and a channel that closes on the second.
// After the second, orka stops catching the signals, so a third one ends orka at once, even if a pass hangs.
func stopSignals() (context.Context, <-chan struct{}) {
	signals := make(chan os.Signal, 2)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	ctx, cancel := context.WithCancel(context.Background())
	kill := make(chan struct{})
	go func() {
		<-signals
		cancel()
		<-signals
		close(kill)
		signal.Stop(signals)
	}()
	return ctx, kill
}

// refuse writes each line of err to stderr, with text from the project escaped, and returns exit code 1.
func refuse(stderr io.Writer, err error) int {
	for _, line := range strings.Split(err.Error(), "\n") {
		_, _ = fmt.Fprintln(stderr, "orka: "+safetext.Escape(line))
	}
	return 1
}
