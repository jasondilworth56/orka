package settings

import (
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strconv"

	"go.yaml.in/yaml/v3"

	"github.com/jasondilworth56/orka/internal/prompt"
	"github.com/jasondilworth56/orka/internal/run"
	"github.com/jasondilworth56/orka/internal/safefile"
)

const schemaPath = ".orka/schema.json"

// SourceKinds are the kinds of Source that this orka reads.
var SourceKinds = []string{"markdown", "github"}

// WorkerKinds are the kinds of Worker that this orka knows.
var WorkerKinds = []string{"program", "agent", "human", MergeQueue}

// Harnesses are the Harnesses that an agent Worker can use.
var Harnesses = []string{"claude-code", "pi", "opencode"}

// Schema gives the JSON Schema of the Project Settings, so an editor can check .orka/settings.yaml.
// The Worker names and Step names of project become the lists that a Step's worker and needs take.
func Schema(project Settings) []byte {
	workerNames := slices.Sorted(maps.Keys(project.Workers))
	stepNames := stepNamesOf(project.Steps)
	worker := object("A Worker that does Steps.", []string{"kind"}, map[string]any{
		"kind":    enum("program runs a command, agent runs an agent in a Harness, human is a person, merge-queue is the merge queue of orka, which merges GitHub pull requests one at a time.", WorkerKinds),
		"command": text("The shell command that does the Run. Only for kind: program."),
		"harness": enum("The Harness that runs the agent. Only for kind: agent.", Harnesses),
		"person":  boolean("true if a person joins the agent. The Task Mode HITL or AFK wins over it. Only for kind: agent, which must give it."),
	})
	step := object("A Step, with the Worker that does it.", []string{"name", "worker"}, map[string]any{
		"name":   pattern("The name of the Step.", nameRule.String()),
		"kind":   enum("The Step Kind. Only for a Step whose Worker is an agent, which must give it, or for triage, pull-request, rebase or unblock. Only the triage Step and the rebase Step have no needs. orka starts the rebase Step when a rebase on the Base Branch has a conflict. A \"back to\" rule needs an unblock Step, which orka starts when the rule reaches its maximum.", prompt.Kinds),
		"worker": nameFrom("The name of a Worker from workers.", workerNames),
		"needs": map[string]any{
			"description": "The names of the Steps that must be Done before this Step starts. A Step that needs no Step starts first.",
			"type":        "array",
			"items":       nameFrom("The name of a Step from steps.", stepNames),
		},
		"outcomes": outcomesSchema(stepNames),
		"only_with_label": map[string]any{
			"description": "A Task Label. The Step runs only for a Task that has this label. For any other Task, orka skips the Step, and the Steps that need it start. Not for a rebase or unblock Step.",
			"type":        "string",
			"minLength":   1,
			"maxLength":   maxLabelLength,
		},
	})
	source := object("The Source that holds the Tasks.", []string{"kind"}, map[string]any{
		"kind": enum("The kind of Source.", SourceKinds),
		"repo": pattern("owner/name of the GitHub repo. Only for kind: github. If it is empty, orka reads git remote origin.", RepoPattern.String()),
	})
	settings := object("The Project Settings of orka.", []string{"version", "source"}, map[string]any{
		"version":  map[string]any{"description": "The settings format.", "const": FormatVersion},
		"interval": text("The time between two passes of the loop, such as 30s or 2m. The minimum is " + MinInterval.String() + "."),
		"debug":    boolean("true to write a log file of the output of each Run."),
		"max_agent_runs": map[string]any{
			"description": "The maximum of agent Runs at the same time. Human Runs do not count. The default is " + strconv.Itoa(DefaultMaxAgentRuns) + ".",
			"type":        "integer",
			"minimum":     1,
		},
		"routing": map[string]any{
			"description": "false turns Routing off for this project. Only orka sign-in openrouter turns it on.",
			"type":        "boolean",
			"const":       false,
		},
		"source":      source,
		"base_branch": pattern("The Base Branch. If it is empty, orka uses the default branch of the repo.", branchName.String()),
		"workers": map[string]any{
			"description":          "The Workers, by name.",
			"type":                 "object",
			"propertyNames":        map[string]any{"pattern": nameRule.String()},
			"additionalProperties": worker,
		},
		"steps": map[string]any{"description": "The Steps.", "type": "array", "items": step},
	})
	settings["$schema"] = "http://json-schema.org/draft-07/schema#"
	content, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		panic(err)
	}
	return append(content, '\n')
}

// WriteSchema writes Schema to .orka/schema.json. It writes nothing if the project has no orka Folder.
func WriteSchema(projectFolder string) error {
	if err := safefile.CheckRealFolder(projectFolder, orkaFolder); errors.Is(err, safefile.ErrNotFound) {
		return nil
	}
	return safefile.WriteAtomic(projectFolder, schemaPath, Schema(readNames(projectFolder)), 0o644, safefile.Stamp{})
}

// readNames reads what it can of the settings with no start-up check, so settings that orka refuses still give their names.
func readNames(projectFolder string) Settings {
	var project Settings
	content, err := safefile.ReadRegular(projectFolder, settingsPath, maxFileSize)
	if err != nil {
		return project
	}
	// A type error leaves only the bad field empty, so the names around it still arrive.
	_ = yaml.Unmarshal(content, &project)
	return project
}

// outcomesSchema gives the schema of a Step's outcomes list: each item is a name, or a map of one name to its rule.
func outcomesSchema(stepNames []string) map[string]any {
	name := "^" + run.OutcomePattern + "$"
	rules := []string{string(RuleNext), string(RuleStop)}
	return map[string]any{
		"description": "The Outcomes that a Run of the Step can end with, in order. Give a name, or a name and its rule: " +
			"next lets the Steps that need this Step start, stop makes the Task Not Done, and {back to: <Step>} sends the Task back to a Step " +
			"that this Step needs, which runs again with every Step after it. A plain done goes on, and every other plain name stops. " +
			"orka adds failed at the end. If the key is missing, the Step gets the Outcomes of its Step Kind.",
		"type":     "array",
		"minItems": 1,
		"maxItems": maxOutcomes,
		"items": map[string]any{"oneOf": []any{
			map[string]any{"type": "string", "pattern": name},
			map[string]any{
				"type":          "object",
				"minProperties": 1,
				"maxProperties": 1,
				"propertyNames": map[string]any{"pattern": name},
				"additionalProperties": map[string]any{"oneOf": []any{
					map[string]any{"type": "string", "enum": rules},
					object("Send the Task back to an earlier Step, at most max times.", []string{backToKey}, map[string]any{
						backToKey: nameFrom("The name of a Step that this Step needs.", stepNames),
						maxKey:    whole("How many times the rule sends the Task back. The default is "+strconv.Itoa(DefaultBackToMax)+".", 1),
					}),
				}},
			},
		}},
	}
}

// stepNamesOf gives each Step name once, sorted.
func stepNamesOf(steps []Step) []string {
	names := make([]string, 0, len(steps))
	for _, step := range steps {
		names = append(names, step.Name)
	}
	slices.Sort(names)
	return slices.Compact(names)
}

// nameFrom gives the schema of a string that names one of names, or of any string if there are no names.
func nameFrom(description string, names []string) map[string]any {
	if len(names) == 0 {
		return text(description)
	}
	return enum(description, names)
}

// object gives the schema of a YAML map that holds only the given keys.
func object(description string, required []string, properties map[string]any) map[string]any {
	return map[string]any{
		"description":          description,
		"type":                 "object",
		"required":             required,
		"properties":           properties,
		"additionalProperties": false,
	}
}

// enum gives the schema of a string that must be one of values.
func enum(description string, values []string) map[string]any {
	return map[string]any{"description": description, "type": "string", "enum": values}
}

// pattern gives the schema of a string that must match a regular expression.
func pattern(description, expression string) map[string]any {
	return map[string]any{"description": description, "type": "string", "pattern": expression}
}

// text gives the schema of any string.
func text(description string) map[string]any {
	return map[string]any{"description": description, "type": "string"}
}

// whole gives the schema of a whole number that is at least minimum.
func whole(description string, minimum int) map[string]any {
	return map[string]any{"description": description, "type": "integer", "minimum": minimum}
}

// boolean gives the schema of true or false.
func boolean(description string) map[string]any {
	return map[string]any{"description": description, "type": "boolean"}
}
