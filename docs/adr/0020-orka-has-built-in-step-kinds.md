# orka has built-in Step Kinds

Each Step in the Project Settings chooses a Step Kind from a list in orka, such as triage, design, build, review, docs or merge. The Step Kind gives the default prompt and the default Outcomes. A project can override the prompt with a file in `.orka/prompts`. orka knows what each kind of work is, so its defaults can be good.

## Considered Options

- **One general default prompt for every Step.** Rejected because most Steps would then need an override to do good work.
- **A built-in default flow.** Rejected because orka would need a strong view of how all work flows, and a project that differs a lot would change many parts.

## Consequences

orka must keep the list of Step Kinds. A Step that fits no kind needs its own prompt.
