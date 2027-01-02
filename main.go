// Command orka reads Tasks from a Source and gives each Step of each Task to a Worker.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/charmbracelet/x/term"

	"github.com/jasondilworth56/orka/internal/event"
	"github.com/jasondilworth56/orka/internal/gittrack"
	"github.com/jasondilworth56/orka/internal/harness"
	"github.com/jasondilworth56/orka/internal/lock"
	"github.com/jasondilworth56/orka/internal/loop"
	"github.com/jasondilworth56/orka/internal/modelchooser"
	"github.com/jasondilworth56/orka/internal/printer"
	"github.com/jasondilworth56/orka/internal/prompt"
	"github.com/jasondilworth56/orka/internal/safetext"
	"github.com/jasondilworth56/orka/internal/settings"
	"github.com/jasondilworth56/orka/internal/source"
	"github.com/jasondilworth56/orka/internal/tui"
	"github.com/jasondilworth56/orka/internal/usersettings"
	"github.com/jasondilworth56/orka/internal/worker"
	"github.com/jasondilworth56/orka/internal/worktree"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

// run sends each command, such as "orka report ...", to its function, and otherwise starts orka in the current folder.
// It returns 0 after Ctrl-C or SIGTERM, and 1 if orka refuses to start.
func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) > 0 && args[0] == "report" {
		return report(args[1:], stdout, stderr)
	}
	if len(args) > 0 && args[0] == "runs" {
		return earlierRuns(args[1:], stdout, stderr)
	}
	if len(args) > 0 && args[0] == "question" {
		return question(args[1:], stdout, stderr)
	}
	if len(args) > 0 && args[0] == "waiting" {
		return waiting(args[1:], stdout, stderr)
	}
	if len(args) > 0 && args[0] == "task" {
		return task(args[1:], stdout, stderr)
	}
	if len(args) > 0 && args[0] == "init" {
		return initProject(args[1:], stdin, stdout, stderr)
	}
	if len(args) > 0 && args[0] == "sign-in" {
		return signIn(args[1:], stdin, stdout, stderr)
	}
	if len(args) > 0 && args[0] == "sign-out" {
		return signOut(args[1:], stdout, stderr)
	}
	flags := flag.NewFlagSet("orka", flag.ContinueOnError)
	// The flag package prints the bad flag as it is, so refuse prints the error escaped.
	flags.SetOutput(io.Discard)
	plain := flags.Bool("plain", false, "print a plain line for each Event in place of the board")
	showVersion := flags.Bool("version", false, "print the version of orka and stop")
	if err := flags.Parse(args); err != nil {
		return refuse(stderr, err)
	}
	if *showVersion {
		_, _ = fmt.Fprintln(stdout, buildVersion())
		return 0
	}
	if flags.NArg() > 0 {
		return refuse(stderr, errors.New("orka takes no arguments"))
	}

	projectFolder, err := os.Getwd()
	if err != nil {
		return refuse(stderr, fmt.Errorf("cannot find the current folder: %w", err))
	}
	// The schema comes first, so an editor can help a person fix settings that orka refuses.
	if err := settings.WriteSchema(projectFolder); err != nil {
		return refuse(stderr, fmt.Errorf(".orka/schema.json: %w", err))
	}
	loaded, err := settings.Load(projectFolder)
	if err != nil {
		return refuse(stderr, err)
	}
	taskSource, err := openSource(projectFolder, loaded)
	if err != nil {
		return refuse(stderr, err)
	}
	for _, private := range []string{worker.LogsFolder, worker.PIDsPath, worker.PromptsFolder, ".orka/locks", worktree.Folder} {
		if gittrack.Tracked(projectFolder, private) {
			return refuse(stderr, fmt.Errorf("git tracks %s: run git rm -r --cached %s and add it to .gitignore", private, private))
		}
	}
	agents, err := checkAgents(projectFolder, loaded, taskSource)
	if err != nil {
		return refuse(stderr, err)
	}
	userRouting, err := routingSetup(loaded)
	if err != nil {
		return refuse(stderr, err)
	}
	if err := confirmCommands(projectFolder, loaded, stdin, stderr); err != nil {
		return refuse(stderr, err)
	}
	held, err := lock.Take(projectFolder)
	if err != nil {
		return refuse(stderr, err)
	}
	// The kernel releases the lock when the process ends, so a failed Release changes nothing.
	defer func() { _ = held.Release() }()

	ctx, kill, press := stopSignals()
	drain, startDrain := drainSignal()

	events := make(chan event.Event)
	shown := make(chan struct{})
	go func() {
		show(events, press, startDrain, tui.Actions{HumanStep: loaded.HumanStep, StepOutcomes: loaded.StepOutcomes, Report: boardReport(projectFolder, loaded), Open: openAddress}, stdout, stderr, *plain)
		close(shown)
	}()
	for _, userEvent := range userRouting.events {
		events <- userEvent
	}
	config := loop.Config{Settings: loaded, ProjectFolder: projectFolder, Kill: kill, Drain: drain, Prompts: agents.prompts, Programs: agents.programs, Orka: agents.orka, BaseBranch: agents.base,
		Chooser: userRouting.chooser, CacheFolder: userRouting.cacheFolder, Merger: mergeQueueSetup(loaded, taskSource)}
	drained := loop.Run(ctx, taskSource, config, events)
	<-shown
	// The board has left the terminal's alternate screen, so this line stays on screen after orka exits.
	if drained {
		_, _ = fmt.Fprintln(stdout, "orka has drained: no agent or program Run is open. It is safe to start the new version of orka.")
	}
	return 0
}

// drainSignal returns a channel that closes when the person starts a drain, and the function that starts it.
// Starting a drain again does nothing.
func drainSignal() (<-chan struct{}, func()) {
	drain := make(chan struct{})
	var once sync.Once
	return drain, func() { once.Do(func() { close(drain) }) }
}

// show draws the board on a terminal, and prints plain lines when plain is set or stdout is not a terminal.
// If the board fails, orka stops and prints the rest of the Events as plain lines.
func show(events <-chan event.Event, press, startDrain func(), actions tui.Actions, stdout, stderr io.Writer, plain bool) {
	file, isFile := stdout.(*os.File)
	if plain || !isFile || !term.IsTerminal(file.Fd()) {
		printer.Print(stdout, events)
		return
	}
	if err := tui.Run(events, press, startDrain, actions, stdout); err != nil {
		_, _ = fmt.Fprintln(stderr, "orka: the board failed, so orka stops: "+safetext.Escape(err.Error()))
		press()
		printer.Print(stdout, events)
	}
}

// agentSetup is what the loop needs to start agent Runs.
type agentSetup struct {
	prompts  prompt.Prompts
	programs map[string]string
	orka     string
	base     string
}

// checkAgents is the part of the start-up check for agent Steps: rex reaches its server, the program of each Harness is installed,
// and every prompt override can be used. A project with no agent Step needs none of them.
func checkAgents(projectFolder string, loaded settings.Settings, opened source.Source) (agentSetup, error) {
	kinds := loaded.AgentKinds()
	if len(kinds) == 0 {
		return agentSetup{}, nil
	}
	var setup agentSetup
	problems := []error{worker.CheckRex()}
	programs := map[string]string{}
	for _, harnessName := range loaded.AgentHarnesses() {
		program := harness.Program(harnessName)
		path, err := exec.LookPath(program)
		if err != nil {
			problems = append(problems, fmt.Errorf("cannot find %s, which an agent Step needs: %w", program, err))
		}
		programs[harnessName] = path
	}
	orka, err := os.Executable()
	if err != nil {
		problems = append(problems, fmt.Errorf("cannot find the path of this orka: %w", err))
	}
	base, err := baseBranch(projectFolder, loaded, opened)
	if err != nil {
		problems = append(problems, err)
	}
	prompts, promptProblems := prompt.Load(projectFolder, kinds)
	setup.prompts, setup.programs, setup.orka, setup.base = prompts, programs, orka, base
	return setup, errors.Join(append(problems, promptProblems...)...)
}

// routing is the Routing setup of this copy of orka, with its start-up Events.
type routing struct {
	// chooser is nil when Routing is off.
	chooser     *modelchooser.Chooser
	cacheFolder string
	events      []event.Event
}

// routingSetup reads the User Settings, and makes the Model Chooser if Routing is on and the Project Settings do not turn it off.
// Its Events say whether Routing is on, and warn if git can see secrets.yaml.
func routingSetup(loaded settings.Settings) (routing, error) {
	folder, err := usersettings.Folder()
	if err != nil {
		return routing{}, err
	}
	secrets, _, err := usersettings.ReadSecrets(folder)
	if err != nil {
		return routing{}, err
	}
	now := time.Now()
	if secrets.OpenRouter == nil || secrets.OpenRouter.Key == "" {
		return routing{events: []event.Event{{Time: now, Kind: event.Routing, Message: "off"}}}, nil
	}
	var setup routing
	if usersettings.GitCanSeeSecrets(folder) {
		setup.events = append(setup.events, event.Event{Time: now, Kind: event.SecretsInGit, Message: usersettings.GitWarning})
	}
	if loaded.RoutingOff() {
		setup.events = append([]event.Event{{Time: now, Kind: event.Routing, Message: "off for this project"}}, setup.events...)
		return setup, nil
	}
	setup.cacheFolder, err = usersettings.CacheFolder()
	if err != nil {
		return routing{}, err
	}
	setup.chooser = &modelchooser.Chooser{BaseURL: openRouterURL(), Key: secrets.OpenRouter.Key}
	setup.events = append([]event.Event{{Time: now, Kind: event.Routing, Message: "on"}}, setup.events...)
	return setup, nil
}

// stopSignals returns a context that ends on the first Ctrl-C or SIGTERM, and a channel that closes on the second.
// After the second, orka stops catching the signals, so a third one ends orka at once, even if a pass hangs.
// The board gets Ctrl-C as a key, because Bubble Tea puts the terminal in raw mode, so it calls press in place of a signal.
func stopSignals() (context.Context, <-chan struct{}, func()) {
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
	press := func() {
		select {
		case signals <- os.Interrupt:
		default:
		}
	}
	return ctx, kill, press
}

// refuse writes each line of err to stderr, with text from the project escaped, and returns exit code 1.
func refuse(stderr io.Writer, err error) int {
	for _, line := range strings.Split(err.Error(), "\n") {
		_, _ = fmt.Fprintln(stderr, "orka: "+safetext.Escape(line))
	}
	return 1
}
