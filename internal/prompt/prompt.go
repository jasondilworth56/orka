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
	// TaskBranch is the Task Branch that the Run Branch starts from.
	TaskBranch string
	// RunBranch is the Run Branch that the agent's Worktree checks out.
	RunBranch string
	// RebaseOnto is the ref of the Base Branch that a rebase Run rebases the Task Branch on. A rebase Run has no Run
	// Branch, because its Worktree checks out the Task Branch.
	RebaseOnto string
	// Outcomes are the names of the Outcomes that the Run can end with, in order. The list always holds failed.
	Outcomes []string
	// PullRequestStep says whether the project has a pull request Step, which opens the pull request in place of this Run.
	PullRequestStep bool
	// EarlierRuns says that earlier Runs on the Task exist, so the prompt tells the agent how to read their output.
	EarlierRuns bool
	// SentBack says that a Run sent the Task back to this Step, so the prompt tells the agent to act on its findings.
	SentBack bool
	// Questions are the Questions of a Run that orka continues in a new session, in order. It is empty for a new Run.
	Questions []PastQuestion
}

// PastQuestion is a Question that the Run asked before orka stopped, with its answer, which is empty while it is open.
// It is a plain copy, because prompt cannot import run.
type PastQuestion struct {
	Text    string
	Options []string
	Answer  string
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
	if input.EarlierRuns {
		built.WriteString(earlierRunsText(input.Orka))
	}
	if input.SentBack {
		built.WriteString(sentBackText(input.Orka))
	}
	if input.Kind == Design {
		built.WriteString(splitText(input.Orka))
	}
	switch {
	case input.RebaseOnto != "":
		built.WriteString(rebaseStartText(input))
	case input.RunBranch != "":
		built.WriteString(startText(input))
		built.WriteString(pullRequestText(input))
	}
	built.WriteString(endingText(input.Orka, input.Outcomes))
	if input.Person {
		built.WriteString(questionText(input.Orka))
	} else {
		built.WriteString(aloneText)
	}
	if len(input.Questions) > 0 {
		built.WriteString(continuedText(input.Orka, input.Questions))
	}
	return built.String(), nil
}

// earlierRunsText tells the agent that orka runs prints the output of earlier Runs. The command reads the Run Records
// of the Source, so this text is the same for each kind of Source.
func earlierRunsText(orka string) string {
	return "\n## Earlier Runs\n\nEarlier Runs on this Task left output in their Run Records, such as a design or review findings. To read it, run:\n\n    " +
		orka + " runs\n\nThe command prints each earlier Run with its Outcome, summary and links.\n"
}

// splitText tells a design agent what to do with a Task that is too large. The text is here, and not in the default
// prompt, because it holds the real orka command, and a prompt override keeps it.
func splitText(orka string) string {
	return "\n## If the Task is too large\n\nIf the Task is too large for one pull request, split it. Make each smaller Task with `" + orka +
		" task create --title <title> --body <body>`. Then report done. orka makes them children of this Task and gives this Task no more Steps.\n"
}

// sentBackText tells the agent that a Run sent the Task back to this Step. A Run with no change and no reason would
// only send the Task back again.
func sentBackText(orka string) string {
	return "\n## Why this Run comes again\n\nThe latest Run that sent the Task back to this Step left findings. Read them with `" + orka + " runs`.\n" +
		"Act on each finding. If you do not change the code for a finding, say why in your summary, one reason for each finding.\n" +
		"Do not report done only because earlier commits exist or because `make check` passes. The findings say what is still wrong.\n"
}

// startText tells the agent that it works in a Worktree of its Run Branch, and that orka pushes the Task Branch.
func startText(input Input) string {
	return "\n## Where to start\n\nYou work in a Worktree of the Run Branch " + input.RunBranch + ". It starts from the Task Branch " +
		input.TaskBranch + ", which starts from the Base Branch, " + input.BaseBranch + ".\n" +
		"Commit your work on the Run Branch. Do not change to another branch, and do not push.\n" +
		"Commit all of your changes before you report. When you report, orka puts your commits on the Task Branch, pushes it, and removes the Worktree.\n" +
		"If you rewrite commits that are on the Task Branch, keep each commit that joined the Task Branch after you started. If you do not, orka refuses the report.\n"
}

// rebaseStartText tells a rebase agent that it works in a Worktree of the Task Branch, and what to rebase it on.
func rebaseStartText(input Input) string {
	return "\n## Where to start\n\nYou work in a Worktree of the Task Branch " + input.TaskBranch + ". orka could not rebase it on " +
		input.RebaseOnto + ", the latest Base Branch, because of a conflict.\n" +
		"Rebase the Task Branch on " + input.RebaseOnto + " in this Worktree. Do not change to another branch, and do not push.\n" +
		"Finish or stop the rebase before you report. When you report, orka pushes the Task Branch and removes the Worktree.\n"
}

// pullRequestText leaves commits and pull requests to the agent's rules, which its Harness loads, unless a pull request
// Step of the project opens the pull request.
func pullRequestText(input Input) string {
	if !input.PullRequestStep || input.Kind == PullRequest {
		return "A pull request for this Task is for the Task Branch. Follow your own rules and the repository's rules for commits and pull requests.\n"
	}
	return "Follow your own rules and the repository's rules for commits.\n" +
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

// questionText tells the agent how to ask the person here, and to record each Question and its answer.
func questionText(orka string) string {
	return "\n## Questions\n\nA person works with you in this session. Ask the person each decision that you need, one Question at a time:\n\n" +
		"1. Run:\n\n       " + orka + ` question ask --text "<the question>" --option "<first option>" --option "<second option>"` +
		"\n\n2. Ask the person here, and wait for the answer.\n" +
		"3. When the person answers, run:\n\n       " + orka + ` question answer --text "<the answer>"` +
		"\n\nDo not only write a question in your reply or in a file. Do not report until the person has answered each Question.\n"
}

// continuedText tells an agent in a new session of an earlier Run where its work is, and which Questions the Run asked.
// The open Question is already in the Run Record, so a second orka question ask would record it twice.
func continuedText(orka string, questions []PastQuestion) string {
	var text strings.Builder
	text.WriteString("\n## This Run continues\n\norka stopped during this Run and started this new session. " +
		"Your work so far is in this Worktree, committed and uncommitted.\n\nQuestions so far:\n")
	for index, question := range questions {
		fmt.Fprintf(&text, "\n%d. %s\n", index+1, clean(question.Text))
		if len(question.Options) > 0 {
			text.WriteString("   Options: " + clean(strings.Join(question.Options, ", ")) + "\n")
		}
		if question.Answer != "" {
			text.WriteString("   Answer: " + clean(question.Answer) + "\n")
		} else {
			text.WriteString("   No answer yet.\n")
		}
	}
	if questions[len(questions)-1].Answer == "" {
		text.WriteString("\nThe last Question has no answer. Ask the person again in this session. Do not run " + orka +
			" question ask for it. When the person answers, run " + orka + " question answer.\n")
	}
	return text.String()
}

const aloneText = "\n## Questions\n\nYou work alone. Nobody reads this session. Do not ask questions. " +
	"If you must decide something that the Task does not decide, choose the option that you recommend, and give the choice and the reason in your summary. " +
	"If you are blocked, report failed with the reason.\n"

// clean removes control and bidi characters except newline and tab, so text from the Task cannot control the person's terminal.
func clean(text string) string {
	return strings.Map(func(character rune) rune {
		if character != '\n' && character != '\t' && safetext.IsUnsafe(character) {
			return -1
		}
		return character
	}, strings.ToValidUTF8(text, "\uFFFD"))
}
