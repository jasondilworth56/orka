package prompt

import (
	"embed"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/jasondilworth56/orka/internal/safefile"
	"github.com/jasondilworth56/orka/internal/safetext"
	"github.com/jasondilworth56/orka/internal/task"
)

const (
	overridesFolder = ".orka/prompts"
	maxOverride     = 64 << 10
)

//go:embed defaults/*.md
var defaults embed.FS

// Prompts holds the prompt text of each Step Kind that the project uses, read once when orka starts.
type Prompts struct {
	texts map[string]string
}

// Input is what one agent Run needs in its prompt.
type Input struct {
	Kind string
	Task task.Task
	Body string
	// Person says whether a person joins the agent, so that it may ask Questions.
	Person bool
	// Orka is the command that runs this orka, so the agent runs the same version.
	Orka string
	// BaseBranch is the Base Branch that the agent starts its work from.
	BaseBranch string
}

// Load reads the prompt of each kind: the file .orka/prompts/<kind>.md if the project has one, or else the default.
// orka reads the files only here, so a later change, such as from git pull, cannot give an agent text that the check did not see.
func Load(projectFolder string, kinds []string) (Prompts, []error) {
	prompts := Prompts{texts: map[string]string{}}
	var problems []error
	for _, kind := range kinds {
		text, err := loadOne(projectFolder, kind)
		if err != nil {
			problems = append(problems, err)
			continue
		}
		prompts.texts[kind] = text
	}
	return prompts, problems
}

// loadOne reads the override of one kind, or its default if the project has no override.
func loadOne(projectFolder, kind string) (string, error) {
	if !IsKind(kind) {
		return "", fmt.Errorf("unknown Step Kind %q", kind)
	}
	overridePath := overridesFolder + "/" + kind + ".md"
	content, err := safefile.ReadRegular(projectFolder, overridePath, maxOverride)
	if errors.Is(err, safefile.ErrNotFound) {
		defaultText, readErr := defaults.ReadFile("defaults/" + kind + ".md")
		return string(defaultText), readErr
	}
	if err != nil {
		return "", fmt.Errorf("%s: %w", overridePath, err)
	}
	if !utf8.Valid(content) {
		return "", fmt.Errorf("%s: is not UTF-8 text", overridePath)
	}
	if strings.TrimSpace(string(content)) == "" {
		return "", fmt.Errorf("%s: is empty: write the prompt, or delete the file to use the default", overridePath)
	}
	return string(content), nil
}

// Build gives the whole prompt of one Run: the kind's text, the Task, and the commands that end the Run.
func (prompts Prompts) Build(input Input) (string, error) {
	kindText, loaded := prompts.texts[input.Kind]
	if !loaded {
		return "", fmt.Errorf("no prompt for Step Kind %q", input.Kind)
	}
	var built strings.Builder
	built.WriteString(clean(strings.TrimSpace(kindText)))
	built.WriteString("\n\n## The Task\n\nTask ID: " + input.Task.ID + "\nTitle: " + clean(input.Task.Title) + "\n")
	if body := strings.TrimSpace(clean(input.Body)); body != "" {
		built.WriteString("\n" + body + "\n")
	}
	if input.BaseBranch != "" {
		built.WriteString(startText(input.BaseBranch))
	}
	built.WriteString(endingText(input.Orka))
	if input.Person {
		built.WriteString(questionText(input.Orka))
	} else {
		built.WriteString(aloneText)
	}
	return built.String(), nil
}

// startText tells the agent where its work starts. How to commit, branch and open a pull request is left to the
// person's own rules and the repository's rules, which the agent's Harness loads.
func startText(base string) string {
	return "\n## Where to start\n\nThe Base Branch is " + base + ". If this work needs a new branch, fetch " + base + " and make the new branch from it. " +
		"Do not start from another branch that has work which is not merged.\n" +
		"Follow your own rules and the repository's rules for commits, branches and pull requests.\n"
}

// endingText tells the agent how to end its Run with orka report.
func endingText(orka string) string {
	return "\n## How to end this Run\n\nWhen the work is done, run:\n\n    " + orka + ` report --outcome done --summary "<what you did, in one or two sentences>"` +
		"\n\nIf you cannot finish the work, run:\n\n    " + orka + ` report --outcome failed --summary "<the reason>"` +
		"\n\nAdd --link <url> for a pull request or another result. Run orka report once, as your last action.\n"
}

// questionText tells the agent how to record a Question that it asks the person here.
func questionText(orka string) string {
	return "\n## Questions\n\nA person works with you in this session. Before you ask the person a decision, run:\n\n    " + orka +
		` question ask --text "<the question>" --option "<first option>" --option "<second option>"` +
		"\n\nThen ask the person here. When the person answers, run:\n\n    " + orka + ` question answer --text "<the answer>"` + "\n"
}

const aloneText = "\n## Questions\n\nYou work alone. Nobody reads this session. Do not ask questions. If you are blocked, report failed with the reason.\n"

// clean removes control and bidi characters except newline and tab, so text from the Task cannot control the person's terminal.
func clean(text string) string {
	return strings.Map(func(character rune) rune {
		if character != '\n' && character != '\t' && safetext.IsUnsafe(character) {
			return -1
		}
		return character
	}, strings.ToValidUTF8(text, "\uFFFD"))
}
