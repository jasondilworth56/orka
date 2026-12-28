// Package markdown is the Markdown Source: one file in the Tasks folder for each Task.
package markdown

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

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

var taskFileName = regexp.MustCompile(`^(` + task.IDPattern + `)\.md$`)

// Source reads the Tasks in the Tasks folder of one project.
type Source struct {
	projectFolder string
}

// taskFields is what a Task file can hold between its two --- lines.
type taskFields struct {
	Title  string `yaml:"title"`
	State  string `yaml:"state"`
	Reason string `yaml:"reason"`
}

// Open returns the Markdown Source of projectFolder, or an error if its Tasks folder is not a real folder.
func Open(projectFolder string) (*Source, error) {
	if err := safefile.CheckRealFolder(projectFolder, tasksFolder); err != nil {
		return nil, fmt.Errorf("%s: %w", tasksFolder, err)
	}
	return &Source{projectFolder: projectFolder}, nil
}

// ListTasks reads each Task file. It skips dot-files and gives a TaskError for every other file that is not a Task.
func (markdownSource *Source) ListTasks() ([]task.Task, []source.TaskError, error) {
	entries, err := safefile.ReadFolder(markdownSource.projectFolder, tasksFolder)
	if err != nil {
		return nil, nil, fmt.Errorf("%s: %w", tasksFolder, err)
	}

	var tasks []task.Task
	var taskErrors []source.TaskError
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		relativePath := tasksFolder + "/" + entry.Name()
		readTask, err := markdownSource.readTask(entry.Name(), relativePath)
		if err != nil {
			taskErrors = append(taskErrors, source.TaskError{Ref: relativePath, ID: taskID(entry.Name()), Err: err})
			continue
		}
		tasks = append(tasks, readTask)
	}
	return tasks, taskErrors, nil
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

// readTask reads one Task file and checks it.
func (markdownSource *Source) readTask(fileName, relativePath string) (task.Task, error) {
	id := taskID(fileName)
	if id == "" {
		return task.Task{}, errors.New("not a Task file: a Task file name has lower-case letters, digits and hyphens, then .md")
	}
	content, stamp, err := safefile.ReadStamped(markdownSource.projectFolder, relativePath, maxFileSize)
	if err != nil {
		return task.Task{}, err
	}
	header, _, err := frontmatter.Split(string(content))
	if err != nil {
		return task.Task{}, err
	}

	var fields taskFields
	// The leading newline stands for the opening --- line, so YAML line numbers match the file.
	if problems := strictyaml.Decode([]byte("\n"+header), &fields); len(problems) > 0 {
		return task.Task{}, errors.Join(problems...)
	}
	state, err := task.ParseState(fields.State)
	if err != nil {
		return task.Task{}, err
	}
	if state == task.NotDone && fields.Reason == "" {
		return task.Task{}, errors.New("state is not done, so add a reason, such as punted, split or failed")
	}
	if state != task.NotDone && fields.Reason != "" {
		return task.Task{}, errors.New("a reason is only for state: not done")
	}
	return task.Task{ID: id, Title: fields.Title, State: state, NotDoneReason: fields.Reason, Marker: stamp.Marker()}, nil
}

// taskID returns the Task ID in a Task file name, or empty if the name breaks the rule.
func taskID(fileName string) string {
	match := taskFileName.FindStringSubmatch(fileName)
	if match == nil {
		return ""
	}
	return match[1]
}
