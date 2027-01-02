// Package markdown is the Markdown Source: one file in the Tasks folder for each Task.
package markdown

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/jasondilworth56/orka/internal/frontmatter"
	"github.com/jasondilworth56/orka/internal/safefile"
	"github.com/jasondilworth56/orka/internal/source"
	"github.com/jasondilworth56/orka/internal/strictyaml"
	"github.com/jasondilworth56/orka/internal/task"
)

const (
	tasksFolder = ".tasks"
	maxFileSize = 1 << 20
)

var (
	taskFileName = regexp.MustCompile(`^(` + task.IDPattern + `)\.md$`)
	taskIDRule   = regexp.MustCompile(`^` + task.IDPattern + `$`)
	parentLine   = regexp.MustCompile(`^[ \t]*parent[ \t]*:[ \t]*(.*?)(?:[ \t]+#.*)?[ \t]*$`)
)

// Source reads the Tasks in the Tasks folder of one project.
type Source struct {
	projectFolder string
}

// taskFields is what a Task file can hold between its two --- lines.
type taskFields struct {
	Title    string   `yaml:"title"`
	State    string   `yaml:"state"`
	Reason   string   `yaml:"reason"`
	Priority string   `yaml:"priority"`
	Mode     string   `yaml:"mode"`
	Labels   []string `yaml:"labels"`
	Parent   string   `yaml:"parent"`
}

// Open returns the Markdown Source of projectFolder, or an error if its Tasks folder is not a real folder.
func Open(projectFolder string) (*Source, error) {
	if err := safefile.CheckRealFolder(projectFolder, tasksFolder); err != nil {
		return nil, fmt.Errorf("%s: %w", tasksFolder, err)
	}
	return &Source{projectFolder: projectFolder}, nil
}

// ListTasks reads each Task file. It skips dot-files and gives a TaskError for every other file that is not a Task.
// A Task that another file names as its parent is not a Task: its children are.
func (markdownSource *Source) ListTasks() ([]task.Task, []source.TaskError, error) {
	entries, err := safefile.ReadFolder(markdownSource.projectFolder, tasksFolder)
	if err != nil {
		return nil, nil, fmt.Errorf("%s: %w", tasksFolder, err)
	}

	var tasks []task.Task
	var taskErrors []source.TaskError
	parents := map[string]bool{}
	parentOf := map[string]string{}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		relativePath := tasksFolder + "/" + entry.Name()
		readTask, parentID, err := markdownSource.readTask(entry.Name(), relativePath)
		if parentID != "" {
			parents[parentID] = true
			parentOf[taskID(entry.Name())] = parentID
		}
		if err != nil {
			taskErrors = append(taskErrors, source.TaskError{Ref: relativePath, ID: taskID(entry.Name()), Err: err})
			continue
		}
		tasks = append(tasks, readTask)
	}
	inCycle := parentCycleMembers(parentOf)
	tasks = slices.DeleteFunc(tasks, func(listed task.Task) bool {
		if inCycle[listed.ID] {
			taskErrors = append(taskErrors, source.TaskError{
				Ref: tasksFolder + "/" + listed.ID + ".md", ID: listed.ID,
				Err: fmt.Errorf("parent %q names this Task as its own parent: remove one of the parent fields", parentOf[listed.ID]),
			})
			return true
		}
		return parents[listed.ID]
	})
	return tasks, taskErrors, nil
}

// parentCycleMembers gives the Tasks that are in a loop of parent fields. Without this, each of them is the parent of
// another, so all of them would leave the list and no error would say why.
func parentCycleMembers(parentOf map[string]string) map[string]bool {
	members := map[string]bool{}
	for start := range parentOf {
		current := start
		for steps := 0; steps <= len(parentOf); steps++ {
			current = parentOf[current]
			if current == start {
				members[start] = true
				break
			}
		}
	}
	return members
}

// TaskBody reads the body of one Task file, the text after its frontmatter.
func (markdownSource *Source) TaskBody(id string) (string, error) {
	relativePath := tasksFolder + "/" + id + ".md"
	if taskID(id+".md") != id {
		return "", fmt.Errorf("%s: not a Task ID", id)
	}
	content, err := safefile.ReadRegular(markdownSource.projectFolder, relativePath, maxFileSize)
	if err != nil {
		return "", fmt.Errorf("%s: %w", relativePath, err)
	}
	_, body, err := frontmatter.Split(string(content))
	if err != nil {
		return "", fmt.Errorf("%s: %w", relativePath, err)
	}
	return body, nil
}

// readTask reads one Task file and checks it. It also gives the parent that the file names, even when the file has
// another problem, so one bad child file does not make its parent a Task again.
func (markdownSource *Source) readTask(fileName, relativePath string) (task.Task, string, error) {
	id := taskID(fileName)
	if id == "" {
		return task.Task{}, "", errors.New("not a Task file: a Task file name has lower-case letters, digits and hyphens, then .md")
	}
	content, stamp, err := safefile.ReadStamped(markdownSource.projectFolder, relativePath, maxFileSize)
	if err != nil {
		return task.Task{}, "", err
	}
	parentID := lenientParent(string(content), id)
	header, _, err := frontmatter.Split(string(content))
	if err != nil {
		return task.Task{}, parentID, err
	}

	var fields taskFields
	// The leading newline stands for the opening --- line, so YAML line numbers match the file.
	if problems := strictyaml.Decode([]byte("\n"+header), &fields); len(problems) > 0 {
		return task.Task{}, parentID, errors.Join(problems...)
	}
	if fields.Parent != "" && parentID == "" {
		return task.Task{}, "", fmt.Errorf("parent %q is not the ID of another Task", fields.Parent)
	}
	state, err := task.ParseState(fields.State)
	if err != nil {
		return task.Task{}, parentID, err
	}
	priority, err := task.ParsePriority(fields.Priority)
	if err != nil {
		return task.Task{}, parentID, err
	}
	mode, err := task.ParseMode(fields.Mode)
	if err != nil {
		return task.Task{}, parentID, err
	}
	if state == task.NotDone && fields.Reason == "" {
		return task.Task{}, parentID, errors.New("state is not done, so add a reason, such as punted, split or failed")
	}
	if state != task.NotDone && fields.Reason != "" {
		return task.Task{}, parentID, errors.New("a reason is only for state: not done")
	}
	return task.Task{ID: id, Title: fields.Title, State: state, NotDoneReason: fields.Reason, Priority: priority, Mode: mode, Labels: fields.Labels, Marker: stamp.Marker(), URL: filepath.Join(markdownSource.projectFolder, relativePath)}, parentID, nil
}

// lenientParent finds the first parent line after the opening --- line of a Task file, and gives empty unless it names
// another Task. It reads lines and not YAML, so a syntax error or a missing closing --- line does not hide the parent.
func lenientParent(content, id string) string {
	lines := strings.Split(strings.ReplaceAll(strings.TrimPrefix(content, "\ufeff"), "\r", "\n"), "\n")
	if strings.TrimSpace(lines[0]) != "---" {
		return ""
	}
	for _, line := range lines[1:] {
		if strings.TrimSpace(line) == "---" {
			return ""
		}
		match := parentLine.FindStringSubmatch(line)
		if match == nil {
			continue
		}
		parentID := unquote(match[1])
		if !taskIDRule.MatchString(parentID) || parentID == id {
			return ""
		}
		return parentID
	}
	return ""
}

// unquote removes one pair of matching single or double quotes from value.
func unquote(value string) string {
	for _, quote := range []string{`"`, "'"} {
		if len(value) >= 2 && strings.HasPrefix(value, quote) && strings.HasSuffix(value, quote) {
			return value[1 : len(value)-1]
		}
	}
	return value
}

// taskID returns the Task ID in a Task file name, or empty if the name breaks the rule.
func taskID(fileName string) string {
	match := taskFileName.FindStringSubmatch(fileName)
	if match == nil {
		return ""
	}
	return match[1]
}

// SetWaiting does nothing: a Task file has no Waiting Label.
func (markdownSource *Source) SetWaiting(string, task.Wait) error {
	return nil
}

// CreateTask writes a new Task file, named after the title, in Ready. A parentID goes in its parent field.
func (markdownSource *Source) CreateTask(title, body, parentID string) (task.Task, error) {
	if parentID != "" && !taskIDRule.MatchString(parentID) {
		return task.Task{}, fmt.Errorf("%q is not a Task ID", parentID)
	}
	header, err := yaml.Marshal(struct {
		Title  string `yaml:"title"`
		Parent string `yaml:"parent,omitempty"`
	}{Title: title, Parent: parentID})
	if err != nil {
		return task.Task{}, err
	}
	content := "---\n" + string(header) + "---\n" + body
	if body != "" && !strings.HasSuffix(body, "\n") {
		content += "\n"
	}
	base := slug(title)
	for attempt := 1; attempt < 100; attempt++ {
		id := base
		if attempt > 1 {
			id = fmt.Sprintf("%s-%d", base[:min(len(base), 60)], attempt)
		}
		if !taskFileName.MatchString(id + ".md") {
			return task.Task{}, fmt.Errorf("orka cannot make a Task ID from the title %q", title)
		}
		err := safefile.CreateNew(markdownSource.projectFolder, tasksFolder+"/"+id+".md", []byte(content), 0o644)
		if err == nil {
			return task.Task{ID: id, Title: title, State: task.Ready, URL: filepath.Join(markdownSource.projectFolder, tasksFolder, id+".md")}, nil
		}
		if !errors.Is(err, fs.ErrExist) {
			return task.Task{}, fmt.Errorf("%s/%s.md: %w", tasksFolder, id, err)
		}
	}
	return task.Task{}, fmt.Errorf("no free Task file name for %q", title)
}

// slug turns a title into a Task ID: lower-case letters and digits, with hyphens between words.
func slug(title string) string {
	var built strings.Builder
	for _, character := range strings.ToLower(title) {
		switch {
		case (character >= 'a' && character <= 'z') || (character >= '0' && character <= '9'):
			built.WriteRune(character)
		case built.Len() > 0 && !strings.HasSuffix(built.String(), "-"):
			built.WriteByte('-')
		}
	}
	id := strings.Trim(built.String(), "-")
	if len(id) > 64 {
		id = strings.TrimRight(id[:64], "-")
	}
	if id == "" {
		return "task"
	}
	return id
}
