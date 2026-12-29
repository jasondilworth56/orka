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
	// BaseBranch is the Base Branch that the Task Branch starts from.
	BaseBranch string
	// TaskBranch is the Task Branch that the agent's Worktree checks out.
	TaskBranch string
	// Outcomes are the names of the Outcomes that the Run can end with, in order. The list always holds failed.
	Outcomes []string
	// PullRequestStep says whether the project has a pull request Step, which opens the pull request in place of this Run.
	PullRequestStep bool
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
	if len(input.Outcomes) == 0 {
		return "", errors.New("no Outcomes for the Run")
	}
	var built strings.Builder
	built.WriteString(clean(strings.TrimSpace(kindText)))
	built.WriteString("\n\n## The Task\n\nTask ID: " + input.Task.ID + "\nTitle: " + clean(input.Task.Title) + "\n")
	if body := strings.TrimSpace(clean(input.Body)); body != "" {
		built.WriteString("\n" + body + "\n")
	}
	if input.TaskBranch != "" {
		built.WriteString(startText(input.TaskBranch, input.BaseBranch))
		built.WriteString(pullRequestText(input))
	}
	built.WriteString(endingText(input.Orka, input.Outcomes))
	if input.Person {
		built.WriteString(questionText(input.Orka))
	} else {
		built.WriteString(aloneText)
	}
	return built.String(), nil
}

// startText tells the agent that it works in a Worktree of the Task Branch. How to commit and push is left to the
// person's own rules and the repository's rules, which the agent's Harness loads.
func startText(taskBranch, base string) string {
	return "\n## Where to start\n\nYou work in a Worktree of the Task Branch " + taskBranch + ". It starts from the Base Branch, " + base + ".\n" +
		"Commit your work on the Task Branch. Do not change to another branch, and do not make a branch for this Task.\n" +
		"Commit all of your changes before you report. orka removes the Worktree when the Run ends.\n"
}

// pullRequestText leaves pull requests to the agent's rules, unless a pull request Step of the project opens them.
func pullRequestText(input Input) string {
	if !input.PullRequestStep || input.Kind == PullRequest {
		return "Follow your own rules and the repository's rules for commits, pushes and pull requests.\n"
	}
	return "Follow your own rules and the repository's rules for commits and pushes.\n" +
		"Do not open a pull request. The pull request Step of this Task opens it.\n"
}

// endingText tells the agent how to end its Run with orka report, and which Outcomes it can use. A project explains
// what each Outcome means in its prompt override.
func endingText(orka string, outcomes []string) string {
	return "\n## How to end this Run\n\nEnd the Run with one of these Outcomes: " + listWords(outcomes) + ".\n\nWhen you know the Outcome, run:\n\n    " +
		orka + ` report --outcome <outcome> --summary "<what you did, in one or two sentences>"` +
		"\n\nIf you cannot finish the work, use --outcome failed and give the reason in the summary." +
		"\n\nAdd --link <url> for a pull request or another result. Run orka report once, as your last action.\n"
}

// listWords joins words for a person, such as "approved, blocked or failed".
func listWords(words []string) string {
	if len(words) < 2 {
		return strings.Join(words, "")
	}
	return strings.Join(words[:len(words)-1], ", ") + " or " + words[len(words)-1]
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
