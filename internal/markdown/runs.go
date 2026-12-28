package markdown

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/jasondilworth56/orka/internal/frontmatter"
	"github.com/jasondilworth56/orka/internal/run"
	"github.com/jasondilworth56/orka/internal/safefile"
	"github.com/jasondilworth56/orka/internal/source"
	"github.com/jasondilworth56/orka/internal/strictyaml"
	"github.com/jasondilworth56/orka/internal/task"
)

// RecordVersion is the only Run Record format that this orka reads and writes.
const RecordVersion = 1

const (
	runsFolder = ".tasks/.runs"
	recordMode = 0o644
	lockWait   = 10 * time.Second
)

var runFileName = regexp.MustCompile(`^(` + task.IDPattern + `)-(` + run.NumberPattern + `)\.md$`)

// recordFields is what a Run Record holds between its two --- lines. The Step and the number are in the file name.
type recordFields struct {
	Version int       `yaml:"version"`
	Worker  string    `yaml:"worker"`
	State   string    `yaml:"state"`
	Outcome string    `yaml:"outcome,omitempty"`
	Started time.Time `yaml:"started"`
	Ended   time.Time `yaml:"ended,omitempty"`
	Links   []string  `yaml:"links,omitempty"`
	Failure string    `yaml:"failure,omitempty"`
}

// SetTaskState changes state: and reason: in the Task file. It returns an error in the chain of safefile.ErrChanged
// if someone changed the file after ListTasks read the Task.
func (markdownSource *Source) SetTaskState(current task.Task, state task.State, reason string) error {
	relativePath := tasksFolder + "/" + current.ID + ".md"
	if !taskFileName.MatchString(current.ID + ".md") {
		return fmt.Errorf("%s: not a Task ID", current.ID)
	}
	content, stamp, err := safefile.ReadStamped(markdownSource.projectFolder, relativePath, maxFileSize)
	if err != nil {
		return fmt.Errorf("%s: %w", relativePath, err)
	}
	if stamp.Marker() != current.Marker {
		return fmt.Errorf("%s: %w", relativePath, safefile.ErrChanged)
	}
	fields := []frontmatter.Field{{Key: "state", Value: string(state)}}
	if reason != "" {
		fields = append(fields, frontmatter.Field{Key: "reason", Value: reason})
	}
	changed, err := frontmatter.SetFields(content, fields)
	if err != nil {
		return fmt.Errorf("%s: %w", relativePath, err)
	}
	if err := safefile.WriteAtomic(markdownSource.projectFolder, relativePath, changed, 0, stamp); err != nil {
		return fmt.Errorf("%s: %w", relativePath, err)
	}
	return nil
}

// ListRuns reads every Run Record. Any file in a Task's runs folder that is not a readable Run Record gives a TaskError with the Task's ID.
func (markdownSource *Source) ListRuns() ([]run.Run, []source.TaskError, error) {
	taskFolders, err := safefile.ReadFolder(markdownSource.projectFolder, runsFolder)
	if errors.Is(err, safefile.ErrNotFound) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, fmt.Errorf("%s: %w", runsFolder, err)
	}

	var runs []run.Run
	var taskErrors []source.TaskError
	for _, taskFolder := range taskFolders {
		if strings.HasPrefix(taskFolder.Name(), ".") {
			continue
		}
		folderPath := runsFolder + "/" + taskFolder.Name()
		taskID := taskID(taskFolder.Name() + ".md")
		if taskID == "" {
			taskErrors = append(taskErrors, source.TaskError{Ref: folderPath, Err: errors.New("not a runs folder: its name must be a Task ID")})
			continue
		}
		taskRuns, folderErrors := markdownSource.readTaskRuns(taskID, folderPath)
		runs = append(runs, taskRuns...)
		taskErrors = append(taskErrors, folderErrors...)
	}
	return runs, taskErrors, nil
}

// readTaskRuns reads the Run Records in the runs folder of one Task.
func (markdownSource *Source) readTaskRuns(taskID, folderPath string) ([]run.Run, []source.TaskError) {
	entries, err := safefile.ReadFolder(markdownSource.projectFolder, folderPath)
	if err != nil {
		return nil, []source.TaskError{{Ref: folderPath, ID: taskID, Err: err}}
	}
	var runs []run.Run
	var taskErrors []source.TaskError
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		recordPath := folderPath + "/" + entry.Name()
		match := runFileName.FindStringSubmatch(entry.Name())
		if match == nil {
			taskErrors = append(taskErrors, source.TaskError{Ref: recordPath, ID: taskID, Err: errors.New("not a Run Record: the name must be <step>-<number>.md")})
			continue
		}
		number, _ := strconv.Atoi(match[2])
		readRun, err := markdownSource.readRecord(recordPath, run.ID(taskID, match[1], number))
		if err != nil {
			taskErrors = append(taskErrors, source.TaskError{Ref: recordPath, ID: taskID, Err: err})
			continue
		}
		runs = append(runs, readRun)
	}
	return runs, taskErrors
}

// CreateRun numbers the Run after the highest Run Record file of its Step, so a Record that orka cannot read still holds its number.
func (markdownSource *Source) CreateRun(newRun run.Run) (run.Run, error) {
	folderPath := runsFolder + "/" + newRun.TaskID
	if !taskFileName.MatchString(newRun.TaskID+".md") || !runFileName.MatchString(newRun.Step+"-1.md") {
		return run.Run{}, fmt.Errorf("%s: not a Task ID and Step that orka can store", newRun.TaskID)
	}
	if err := safefile.MakeFolders(markdownSource.projectFolder, folderPath); err != nil {
		return run.Run{}, fmt.Errorf("%s: %w", folderPath, err)
	}
	unlock, err := markdownSource.lockFolder(folderPath)
	if err != nil {
		return run.Run{}, err
	}
	defer unlock()

	number, err := markdownSource.nextNumber(folderPath, newRun.Step)
	if err != nil {
		return run.Run{}, err
	}
	newRun.ID = run.ID(newRun.TaskID, newRun.Step, number)
	recordPath := folderPath + "/" + newRun.Step + "-" + strconv.Itoa(number) + ".md"
	content, err := encodeRecord(newRun)
	if err != nil {
		return run.Run{}, fmt.Errorf("%s: %w", recordPath, err)
	}
	if err := safefile.CreateNew(markdownSource.projectFolder, recordPath, content, recordMode); err != nil {
		return run.Run{}, fmt.Errorf("%s: %w", recordPath, err)
	}
	return newRun, nil
}

// nextNumber gives one more than the highest number of a Run Record file of step in the folder.
func (markdownSource *Source) nextNumber(folderPath, step string) (int, error) {
	entries, err := safefile.ReadFolder(markdownSource.projectFolder, folderPath)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", folderPath, err)
	}
	highest := 0
	for _, entry := range entries {
		match := runFileName.FindStringSubmatch(entry.Name())
		if match == nil || match[1] != step {
			continue
		}
		if number, _ := strconv.Atoi(match[2]); number > highest {
			highest = number
		}
	}
	if highest >= 999_999_999 {
		return 0, fmt.Errorf("%s: no free Run number for Step %s", folderPath, step)
	}
	return highest + 1, nil
}

// UpdateRun holds a lock on the Task's runs folder while it reads, changes and writes the Run Record.
// orka report and the loop both write Run Records, so neither can write over the other's change.
func (markdownSource *Source) UpdateRun(id string, change func(*run.Run) error) error {
	taskID, step, number, err := run.ParseID(id)
	if err != nil {
		return err
	}
	folderPath := runsFolder + "/" + taskID
	recordPath := folderPath + "/" + step + "-" + strconv.Itoa(number) + ".md"
	unlock, err := markdownSource.lockFolder(folderPath)
	if err != nil {
		return err
	}
	defer unlock()

	current, err := markdownSource.readRecord(recordPath, id)
	if err != nil {
		return fmt.Errorf("%s: %w", recordPath, err)
	}
	changed := current
	changed.Links = append([]string(nil), current.Links...)
	if err := change(&changed); err != nil {
		return err
	}
	changed.ID, changed.TaskID, changed.Step = current.ID, current.TaskID, current.Step
	content, err := encodeRecord(changed)
	if err != nil {
		return fmt.Errorf("%s: %w", recordPath, err)
	}
	if err := safefile.WriteAtomic(markdownSource.projectFolder, recordPath, content, recordMode, safefile.Stamp{}); err != nil {
		return fmt.Errorf("%s: %w", recordPath, err)
	}
	return nil
}

// lockFolder takes an exclusive flock on a real folder and returns the function that releases it.
func (markdownSource *Source) lockFolder(folderPath string) (func(), error) {
	if err := safefile.CheckRealFolder(markdownSource.projectFolder, folderPath); err != nil {
		return nil, fmt.Errorf("%s: %w", folderPath, err)
	}
	folder, err := safefile.Open(markdownSource.projectFolder, folderPath, os.O_RDONLY, 0)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", folderPath, err)
	}
	// Another local user can hold a flock on a folder that git checked out, so orka waits only up to lockWait.
	for deadline := time.Now().Add(lockWait); ; time.Sleep(20 * time.Millisecond) {
		err := syscall.Flock(int(folder.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return func() { _ = folder.Close() }, nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) || time.Now().After(deadline) {
			_ = folder.Close()
			return nil, fmt.Errorf("%s: cannot lock: %w", folderPath, err)
		}
	}
}

// readRecord reads and checks one Run Record.
func (markdownSource *Source) readRecord(recordPath, id string) (run.Run, error) {
	content, err := safefile.ReadRegular(markdownSource.projectFolder, recordPath, maxFileSize)
	if err != nil {
		return run.Run{}, err
	}
	return decodeRecord(string(content), id)
}

// decodeRecord checks the format version first, so a newer Run Record gets the upgrade message and not a list of unknown keys.
func decodeRecord(content, id string) (run.Run, error) {
	header, body, err := frontmatter.Split(content)
	if err != nil {
		return run.Run{}, err
	}
	var versionOnly struct {
		Version int `yaml:"version"`
	}
	if err := yaml.Unmarshal([]byte(header), &versionOnly); err != nil {
		return run.Run{}, fmt.Errorf("the version must be a whole number: %w", err)
	}
	switch {
	case versionOnly.Version == 0:
		return run.Run{}, fmt.Errorf("no version: a Run Record starts with version: %d", RecordVersion)
	case versionOnly.Version > RecordVersion:
		return run.Run{}, fmt.Errorf("this Run Record was written by a newer orka (version %d): upgrade orka", versionOnly.Version)
	case versionOnly.Version != RecordVersion:
		return run.Run{}, fmt.Errorf("this Run Record has an unknown version %d", versionOnly.Version)
	}

	var fields recordFields
	if problems := strictyaml.Decode([]byte("\n"+header), &fields); len(problems) > 0 {
		return run.Run{}, errors.Join(problems...)
	}
	return checkRecord(fields, body, id)
}

// checkRecord turns the fields of a Run Record into a Run, and refuses a Run that this orka cannot handle.
func checkRecord(fields recordFields, body, id string) (run.Run, error) {
	taskID, step, _, err := run.ParseID(id)
	if err != nil {
		return run.Run{}, err
	}
	state, err := run.ParseState(fields.State)
	if err != nil {
		return run.Run{}, err
	}
	if state == run.Queued || state == run.Waiting {
		return run.Run{}, fmt.Errorf("this orka cannot handle a Run in state %s", state)
	}
	var outcome run.Outcome
	if fields.Outcome != "" {
		if outcome, err = run.ParseOutcome(fields.Outcome); err != nil {
			return run.Run{}, err
		}
	}
	if fields.Worker == "" || fields.Started.IsZero() {
		return run.Run{}, errors.New("a Run Record needs worker and started")
	}
	return run.Run{
		ID: id, TaskID: taskID, Step: step, Worker: fields.Worker, State: state, Outcome: outcome,
		Summary: strings.TrimSuffix(body, "\n"), Links: fields.Links, Failure: fields.Failure,
		Started: fields.Started, Ended: fields.Ended,
	}, nil
}

// encodeRecord writes a Run as a Run Record. The YAML encoder escapes every value, so no text from a Worker can add a field.
func encodeRecord(written run.Run) ([]byte, error) {
	var header bytes.Buffer
	encoder := yaml.NewEncoder(&header)
	encoder.SetIndent(2)
	err := encoder.Encode(recordFields{
		Version: RecordVersion, Worker: written.Worker, State: string(written.State), Outcome: string(written.Outcome),
		Started: written.Started.UTC(), Ended: utcOrZero(written.Ended), Links: written.Links,
		Failure: written.Failure,
	})
	if err != nil {
		return nil, err
	}
	record := "---\n" + header.String() + "---\n"
	if written.Summary != "" {
		record += written.Summary + "\n"
	}
	return []byte(record), nil
}

// utcOrZero gives the time in UTC, and keeps a zero time zero so that the field is left out.
func utcOrZero(moment time.Time) time.Time {
	if moment.IsZero() {
		return moment
	}
	return moment.UTC()
}
