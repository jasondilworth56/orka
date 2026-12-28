// Package settings reads and checks the Project Settings in .orka/settings.yaml.
package settings

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/jasondilworth56/orka/internal/safefile"
	"github.com/jasondilworth56/orka/internal/strictyaml"
	"github.com/jasondilworth56/orka/internal/task"
)

// FormatVersion is the only settings format that this orka reads.
const FormatVersion = 1

const (
	// DefaultInterval is the time between two passes of the loop when the settings give none.
	DefaultInterval = 30 * time.Second
	// MinInterval stops a typo such as 30ms from making orka read the Source without a pause.
	MinInterval = 5 * time.Second
)

// A Worker or Step name becomes part of a Run ID and a file name, so it follows the Task ID rule.
var nameRule = regexp.MustCompile(`^` + task.IDPattern + `$`)

const nameRuleText = "use lower-case letters, digits and hyphens, and start with a letter or digit"

const (
	orkaFolder   = ".orka"
	settingsPath = ".orka/settings.yaml"
	maxFileSize  = 1 << 20
)

var errEmpty = fmt.Errorf("the file is empty: add version: %d as the first line", FormatVersion)

// Settings are the Project Settings of one project.
type Settings struct {
	Version int `yaml:"version"`
	// IntervalText is the interval as written. Load reads it into Interval.
	IntervalText string        `yaml:"interval"`
	Interval     time.Duration `yaml:"-"`
	// Debug makes orka write a log file of each Run's output.
	Debug   bool              `yaml:"debug"`
	Source  Source            `yaml:"source"`
	Workers map[string]Worker `yaml:"workers"`
	Steps   []Step            `yaml:"steps"`
}

// Worker is one named Worker. In this version every Worker is a Program Worker that runs a shell command.
type Worker struct {
	Kind    string `yaml:"kind"`
	Command string `yaml:"command"`
}

// Step is one Step, with the name of the Worker that does it.
type Step struct {
	Name   string `yaml:"name"`
	Worker string `yaml:"worker"`
}

// Source names the kind of Source that holds the project's Tasks.
type Source struct {
	Kind string `yaml:"kind"`
}

// Load reads .orka/settings.yaml in projectFolder and runs the start-up check.
// It returns every error that it finds, joined, unless the version is bad.
func Load(projectFolder string) (Settings, error) {
	// A missing orka Folder falls through, so the message names the settings file.
	if err := safefile.CheckRealFolder(projectFolder, orkaFolder); err != nil && !errors.Is(err, safefile.ErrNotFound) {
		return Settings{}, fmt.Errorf("%s: %w", settingsPath, err)
	}
	content, err := safefile.ReadRegular(projectFolder, settingsPath, maxFileSize)
	if err != nil {
		return Settings{}, fmt.Errorf("%s: %w", settingsPath, err)
	}

	document, err := readOneDocument(content)
	if err != nil {
		return Settings{}, fmt.Errorf("%s: %w", settingsPath, err)
	}
	if err := checkVersion(document); err != nil {
		return Settings{}, fmt.Errorf("%s: %w", settingsPath, err)
	}

	var loaded Settings
	problems := strictyaml.Decode(content, &loaded)
	// Any problem except an unknown key can leave fields empty, so the check would report problems that are not there.
	if onlyUnknownKeys(problems) {
		problems = append(problems, check(&loaded)...)
	}
	for index, problem := range problems {
		problems[index] = fmt.Errorf("%s: %w", settingsPath, problem)
	}
	return loaded, errors.Join(problems...)
}

// readOneDocument parses content as exactly one YAML document whose top is a map.
func readOneDocument(content []byte) (*yaml.Node, error) {
	decoder := yaml.NewDecoder(bytes.NewReader(content))
	var document yaml.Node
	if err := decoder.Decode(&document); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, errEmpty
		}
		return nil, err
	}
	if len(document.Content) == 0 || document.Content[0].ShortTag() == "!!null" {
		return nil, errEmpty
	}
	var second yaml.Node
	if err := decoder.Decode(&second); !errors.Is(err, io.EOF) {
		return nil, strictyaml.ErrSecondDocument
	}
	top := document.Content[0]
	if top.Kind != yaml.MappingNode {
		return nil, fmt.Errorf("line %d: the settings must be a map of keys, such as version: %d", top.Line, FormatVersion)
	}
	return top, nil
}

// checkVersion refuses settings whose version is missing, is not a whole number or is not FormatVersion.
func checkVersion(top *yaml.Node) error {
	version := valueOf(top, "version")
	if version == nil {
		return fmt.Errorf("no version: add version: %d as the first line", FormatVersion)
	}
	number, err := strconv.ParseInt(version.Value, 0, 64)
	if version.Kind != yaml.ScalarNode || version.ShortTag() != "!!int" || err != nil {
		return fmt.Errorf("line %d: version must be a whole number, such as %d", version.Line, FormatVersion)
	}
	if number > FormatVersion {
		return fmt.Errorf("line %d: settings version %d is newer than this orka reads (%d): upgrade orka", version.Line, number, FormatVersion)
	}
	if number != FormatVersion {
		return fmt.Errorf("line %d: settings version %d is not known: use version: %d", version.Line, number, FormatVersion)
	}
	return nil
}

// valueOf returns the value of key in a YAML map, or nil if the map has no such key.
func valueOf(mapping *yaml.Node, key string) *yaml.Node {
	for index := 0; index+1 < len(mapping.Content); index += 2 {
		if mapping.Content[index].Value == key {
			return mapping.Content[index+1]
		}
	}
	return nil
}

// onlyUnknownKeys reports whether every problem is an unknown key.
func onlyUnknownKeys(problems []error) bool {
	for _, problem := range problems {
		var unknownKey *strictyaml.UnknownKeyError
		if !errors.As(problem, &unknownKey) {
			return false
		}
	}
	return true
}

// check is the part of the start-up check that the YAML decode cannot do. It also fills Interval.
func check(loaded *Settings) []error {
	var problems []error
	problems = append(problems, checkSource(loaded.Source)...)
	problems = append(problems, readInterval(loaded)...)
	problems = append(problems, checkWorkers(loaded.Workers)...)
	problems = append(problems, checkSteps(loaded.Steps, loaded.Workers)...)
	return problems
}

// checkSource refuses a Source kind that orka does not know.
func checkSource(source Source) []error {
	switch source.Kind {
	case "markdown":
		return nil
	case "":
		return []error{errors.New("source.kind is missing: use markdown")}
	}
	return []error{fmt.Errorf("unknown source.kind %q: use markdown", source.Kind)}
}

// readInterval reads IntervalText into Interval, with DefaultInterval when it is empty.
func readInterval(loaded *Settings) []error {
	if loaded.IntervalText == "" {
		loaded.Interval = DefaultInterval
		return nil
	}
	interval, err := time.ParseDuration(loaded.IntervalText)
	if err != nil {
		return []error{fmt.Errorf("interval %q is not a duration: use a number and a unit, such as 30s or 2m", loaded.IntervalText)}
	}
	if interval < MinInterval {
		return []error{fmt.Errorf("interval %s is shorter than the minimum: use %s or more", loaded.IntervalText, MinInterval)}
	}
	loaded.Interval = interval
	return nil
}

// checkWorkers checks each Worker, in the order of the names.
func checkWorkers(workers map[string]Worker) []error {
	var problems []error
	for _, name := range slices.Sorted(maps.Keys(workers)) {
		worker := workers[name]
		if !nameRule.MatchString(name) {
			problems = append(problems, fmt.Errorf("worker name %q: %s", name, nameRuleText))
		}
		switch worker.Kind {
		case "program":
		case "":
			problems = append(problems, fmt.Errorf("workers.%s.kind is missing: use program", name))
		default:
			problems = append(problems, fmt.Errorf("unknown workers.%s.kind %q: use program", name, worker.Kind))
		}
		if worker.Command == "" {
			problems = append(problems, fmt.Errorf("workers.%s.command is missing: give the shell command that does the Run", name))
		}
	}
	return problems
}

// checkSteps checks each Step and that it names a Worker that exists.
func checkSteps(steps []Step, workers map[string]Worker) []error {
	var problems []error
	if len(steps) > 1 {
		problems = append(problems, fmt.Errorf("steps has %d Steps: this orka runs only one Step", len(steps)))
	}
	for index, step := range steps {
		if !nameRule.MatchString(step.Name) {
			problems = append(problems, fmt.Errorf("steps[%d].name %q: %s", index, step.Name, nameRuleText))
		}
		if step.Worker == "" {
			problems = append(problems, fmt.Errorf("steps[%d].worker is missing: name a Worker from workers", index))
			continue
		}
		if _, known := workers[step.Worker]; !known {
			problems = append(problems, fmt.Errorf("steps[%d].worker %q is not in workers", index, step.Worker))
		}
	}
	return problems
}
