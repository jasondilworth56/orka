# Design: Outcomes for each Step (Task 25)

## Goal

Each Step has a list of Outcomes. The list comes from the Step's `outcomes:` in the Project Settings, or from its Step Kind. `orka report` refuses an Outcome that is not on the list. The agent's prompt names the list.

ADRs: 0013 (each Step names its own Outcomes), 0020 (Step Kinds give the default Outcomes). Tasks 26, 27 and 28 add "back to", its maximum and the unblock Step. This design leaves room for them and builds none of them.

## Decisions from the person

1. Each Outcome can carry a rule: `next` or `stop`. A plain name gets the default rule: `done` goes on, and every other Outcome stops. Task 26 adds the "back to" rule.
2. orka always adds `failed` to the end of each Step's list. Its rule is always `stop`.
3. The Step Kind defaults do not change in this Task. A triage Step gets done, split, punted and failed. Every other Step gets done and failed. Task 26 changes the review defaults.

## What exists now

- `run.OutcomesFor(kind)` gives the Step Kind defaults. `settings.StepOutcomes(step)` calls it.
- `checkStepOutcome` in `report.go` refuses an Outcome that is not in `StepOutcomes`. The board's number keys use the same list. So the first acceptance criterion is half done: the list does not come from the settings yet.
- `run.ParseOutcome` accepts only done, split, punted and failed. `orka report` and the Run Record reader both use it.
- `prompt.endingText` always names done and failed.
- `loop/flow.go` goes on after `done`. After `split` or `punted`, it stops the Task with that Not Done Reason. After any other Outcome, it stops the Task with the reason `failed`.

## Settings shape

```yaml
steps:
  - name: review
    kind: review
    worker: solo
    needs: [build]
    outcomes:
      - approved: next
      - changes-needed: stop
      - blocked        # plain name: the default rule, stop
```

- `outcomes` is optional. If a Step has no `outcomes`, it gets its Step Kind's defaults. A Step with no Step Kind, such as a human Step, gets done and failed.
- Each item is a plain name, or a map with one key: the name and its rule.
- The order of the list is the order that a person sees. The board gives key 1 to the first Outcome.
- orka adds `failed` to the end, with the rule `stop`. A person can write `failed` in the list, but only as a plain name or as `failed: stop`.

### The name rule for an Outcome

An Outcome name is `[a-z0-9][a-z0-9-]{0,31}`: lower case, digits and hyphens, 32 characters at most. Two reasons:

- The name goes into a shell command in the prompt, so it holds no spaces or special characters.
- A `stop` Outcome becomes the Task's Not Done Reason. The GitHub Source refuses a reason longer than 35 characters or with a comma (`internal/github/source.go`, `maxReason`).

So CONTEXT.md's "changes needed" is written `changes-needed` in the settings.

### Start-up checks in `settings.check`

orka refuses these, with the path in the message, such as `steps[2].outcomes[1]`:

- a name that breaks the name rule
- the same name two times in one Step
- a rule other than `next` or `stop`
- a map item with more or less than one key
- `failed` with the rule `next`
- an empty `outcomes:` list. Leave the key out to use the defaults.
- more than nine Outcomes, with `failed` counted, because the board has keys 1 to 9 only

## Data shapes

### `internal/run`

```go
// Outcome is the result that ends a Run. Its name follows OutcomePattern.
type Outcome string

const OutcomePattern = `[a-z0-9][a-z0-9-]{0,31}`

// ParseOutcome reads an Outcome name and refuses one that breaks OutcomePattern.
func ParseOutcome(text string) (Outcome, error)
```

- `ParseOutcome` checks the name rule only. It no longer checks a fixed list. The Run Record reader keeps its call. Only `orka report` and the board check the Outcome against the Step's list, from the settings.
- The `Outcomes` variable goes. The four constants stay, because the loop and the defaults use them.
- `OutcomesFor(kind)` stays as the Step Kind defaults.

### `internal/settings`

```go
// Rule says what the loop does after a Run ends with an Outcome.
type Rule string

const (
	RuleNext Rule = "next" // the Steps that need this Step can start
	RuleStop Rule = "stop" // the Task becomes Not Done, with the Outcome as the reason
)

// StepOutcome is one Outcome of a Step, with its rule.
type StepOutcome struct {
	Name run.Outcome
	Rule Rule
}

type Step struct {
	// ... the fields of today
	Outcomes StepOutcomes `yaml:"outcomes"`
}

// StepOutcomes is the outcomes list as written. Its UnmarshalYAML reads each item as a plain name or as a map
// with one key, and keeps the line of each item for the check.
type StepOutcomes []StepOutcome
```

`StepOutcomes` needs its own `UnmarshalYAML(*yaml.Node)`, because an item is a string or a map. The default rule fills in at decode time: `done` gets `next`, and every other plain name gets `stop`.

Two methods on `Settings` give the result:

```go
// StepOutcomes gives the Outcomes of the named Step, with failed at the end. The type of today stays, so report.go
// and the board do not change.
func (loaded Settings) StepOutcomes(stepName string) []run.Outcome

// OutcomeRule gives the rule of an Outcome of the named Step. An Outcome that is not on the list gives RuleStop.
func (loaded Settings) OutcomeRule(stepName string, outcome run.Outcome) Rule
```

A private helper, `stepOutcomeList(step Step) []StepOutcome`, gives the list with its rules. It uses the settings list or the defaults, then adds `failed`. Both methods use it.

### `internal/prompt`

`run` imports `prompt` (for `prompt.Triage`), so `prompt` cannot import `run`. `Input` gets plain strings:

```go
type Input struct {
	// ... the fields of today
	// Outcomes are the names of the Outcomes that the Run can end with, in order. The last one is failed.
	Outcomes []string
}
```

`loop/runs.go` fills the list from `loop.config.Settings.StepOutcomes(step.Name)`.

## The prompt

`endingText` changes from two fixed commands to the Step's list. For the review example above:

```
## How to end this Run

End the Run with one of these Outcomes: approved, changes-needed, blocked or failed.

When you know the Outcome, run:

    orka report --outcome <outcome> --summary "<what you did, in one or two sentences>"

If you cannot finish the work, use --outcome failed and give the reason in the summary.

Add --link <url> for a pull request or another result. Run orka report once, as your last action.
```

`run.ListOutcomes` gives the words "approved, changes-needed, blocked or failed". The prompt does not give the rules, because the agent does not need them. A project explains what each Outcome means in its prompt override. The default prompts already explain the default Outcomes. `triage.md` explains split and punted.

If the prompt holds the full command for each Outcome, a long list makes a long prompt. So the prompt gives one template with `<outcome>`.

## The loop

`loop/flow.go` asks the settings for the rule. It no longer tests for the names `done`, `split` and `punted`:

- `isDoneWithDone(run)` becomes "the Run is Done and the rule of its Outcome is `next`". `readFlow` gets the settings, so it can call `OutcomeRule(step, outcome)`.
- `stopReason(run)` becomes: if the Run is Done and the rule is `stop`, the reason is the Outcome name. If the Run is Failed, the reason is `failed`. That gives the same result as today for the defaults: split, punted and failed.

## orka report

- `checkReport` keeps the name check through `ParseOutcome`. Its "no outcome" message stops naming done and failed. It says "no outcome: give --outcome with an Outcome of the Step".
- `checkStepOutcome` stays as it is. Its message already names the Step's list.
- The board needs no change. It reads `StepOutcomes`, which now holds the settings list.

## The schema

`settings.Schema` adds `outcomes` to a Step:

```json
"outcomes": {
  "description": "The Outcomes that a Run of the Step can end with, in order. ...",
  "type": "array",
  "minItems": 1,
  "maxItems": 9,
  "items": { "oneOf": [
    { "type": "string", "pattern": "^[a-z0-9][a-z0-9-]{0,31}$" },
    { "type": "object", "minProperties": 1, "maxProperties": 1,
      "propertyNames": { "pattern": "^[a-z0-9][a-z0-9-]{0,31}$" },
      "additionalProperties": { "enum": ["next", "stop"] } }
  ]}
}
```

## Tests

Through real seams where possible. The test names below are sentences, as AGENTS.md asks.

- settings: "a Step with no outcomes gets the Outcomes of its Step Kind and failed"
- settings: "a Step with outcomes gets that list in order with failed at the end"
- settings: "a plain Outcome name other than done gets the rule stop"
- settings: "a plain done gets the rule next"
- settings: one test for each start-up check above
- report (`main_*_test.go`): "orka report refuses an Outcome that the Step's settings do not list"
- report: "orka report accepts an Outcome from the Step's settings list"
- report: "orka report accepts failed on a Step whose list does not name it"
- prompt: "the prompt names each Outcome of the Step in order"
- loop: "an Outcome with the rule next starts the Steps that need its Step"
- loop: "an Outcome with the rule stop makes the Task Not Done with the Outcome as its reason"
- runrecord: "a Run Record with an Outcome that is not a built-in name is read"
- schema: the existing schema test covers `outcomes`

## Commits for the build Step

1. `feat(run)`: an Outcome is any name that follows the name rule.
2. `feat(settings)`: a Step lists its Outcomes with rules, with the start-up checks and the schema.
3. `feat(loop)`: the loop follows the rule of each Outcome.
4. `feat(prompt)`: the prompt names the Outcomes of the Step.
5. `docs`: CONTEXT.md writes Outcome names with hyphens in the settings, if the person agrees (see the questions).

## Risks

- **Old Run Records.** A person can change or remove an Outcome after a Run ended with it. `OutcomeRule` gives `stop` for an Outcome that is not on the list, so the Task stops with that name as the reason. It does not go on by mistake. A person must then reopen the Task.
- **Settings change during a Run.** `orka report` reads the settings when it runs, as it does now. An agent that got an old list can get a refusal. The message names the new list, so the agent can try again.
- **Mixed YAML items.** A string or a map in one list needs a custom `UnmarshalYAML`. `strictyaml.Decode` turns `yaml.TypeError` messages into orka's words. Errors from a custom unmarshaller do not come back as a `TypeError`. The build must check that an error from `StepOutcomes` still comes back with its line. Another way: decode `outcomes` as `[]yaml.Node`, and read the nodes in `check`.
- **Not Done Reasons.** CONTEXT.md lists punted, split and failed as examples. Now any `stop` Outcome can be a reason, such as `rejected`. The board and the GitHub label `orka:not done: <reason>` show it as it is. The 32-character limit keeps it under GitHub's 35.
- **Task 26.** "back to" adds a third rule form, such as `changes-needed: back to build`, and later a maximum. The map value is a string now. Task 26 can parse more forms from it, or change it to a map. Nothing in this design stops either way.

## Questions that the code and the Task do not answer

1. Should CONTEXT.md say that an Outcome name is written with hyphens in the settings, such as `changes-needed`? The glossary writes "changes needed" with a space.
2. CONTEXT.md gives "Not Done Reason" the examples punted, split and failed. Now any `stop` Outcome becomes a reason. Should the glossary entry say so?
3. Is nine the correct maximum? The limit comes from the board's keys 1 to 9 only. A different key scheme would remove it.
