# `orka init` asks questions

`orka init` asks a short set of questions in a form: the Source, the Steps to use, and the Worker for each Step. Each answer starts with what orka finds by itself: the Source from the git remote, the Harnesses on the PATH and the base branch. It then writes `.orka/settings.yaml` with a rebase Step (ADR 0028), and `.orka/schema.json` (ADR 0033). It does not change `.gitignore`.

## Considered Options

- **No questions, a file from what orka finds.** Rejected because a person would have to read and change YAML before the first run.
- **A few ready flows**, such as all agents, mixed and all human. Rejected because orka would have to keep several flows up to date, and many projects would still need edits.

## Consequences

The form must keep up with new settings.
