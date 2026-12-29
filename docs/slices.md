# The slices

Each slice is one pull request that you can run and see working. Slices 0 to 2 use a Markdown Source and a script as the Worker, so the core can be tested with no network and no agents. On 2026-12-28 the order changed, so that orka can work on itself as soon as possible.

| # | Slice | What you can do after it | Status |
|---|---|---|---|
| 0 | **Repo setup**: Go module, `golangci-lint` with `varnamelen`, CI on GitHub Actions, `AGENTS.md` | Push code and see CI check it. | Done (PR #1) |
| 1 | **Skeleton**: `.orka/settings.yaml` with `version: 1`, the start-up check, the lock file, a Markdown Source that lists Tasks, Events printed as plain lines | Run `orka` in a folder and see its Tasks. A second copy refuses to start. | Done (PR #2) |
| 2 | **First Run**: one Step, a Program Worker that runs a shell command, `orka report`, Run Records, the interval setting | Run a Task through one Step to Done, with a script as the Worker. | Done (PR #3) |
| 3 | **Real agents**: Claude Code in Rex tabs, the Step Kinds build, design, review and docs with default prompts, prompt overrides, the Question commands, HITL Workers. One agent Run at a time, because all Runs share the project folder until the git slice. | Give a real Task to a real agent, and answer its Question. | Done (PR #4) |
| 4 | **GitHub Source**: Task States, Waiting Labels and Not Done Reasons as labels, Run Records as comments with hidden data, creating Tasks | Run orka on a GitHub repo's issues, and on orka itself. | Next (#5) |
| 5 | **TUI and humans**: the Bubble Tea screen over Events, Human Workers, the TUI key as a front for `orka report`, `orka waiting` | See the board, and end a human Run from the screen or from another terminal. | Done (#10) |
| 6 | **More Harnesses and Step Kinds**: Pi and OpenCode in Rex tabs, and default prompts for triage, pull request, merge, unblock and rebase | Give a Task to Pi, and use every built-in Step Kind. | |
| 7 | **Flow**: `needs`, branches, joins, the maximum of agent Runs as a setting, started Tasks first, the triage Step, the pull request Step | Run a Task through parallel Steps and a join. | |
| 8 | **Outcomes and loops**: Outcomes for each Step, "back to", running again everything after it, stopping Runs, the maximum with its default, the unblock Step | Watch a review fail, loop, reach its limit and wait for unblock. | |
| 9 | **Git**: Task Branches with readable names, a Worktree for each Run, Run Branches and joins, rebasing on the base branch, the rebase Step, cleanup, more than one agent Run at a time | Run a Task whose Steps commit code, with nothing left behind. | |
| 10 | **Editor help**: orka writes `.orka/schema.json` | Get autocomplete and errors in Zed. | |
| 11 | **`orka init`**: the form, finding the Source, Harnesses and base branch, the default rebase and pull request Steps | Set up a new project in one command. | |
| 12 | **Routing**: OpenRouter OAuth, `secrets.yaml`, the model cache, the Model Chooser, overrides | Let orka choose a model for each Run. | |
| 13 | **First release**: a `v0.1.0` tag, install with `go install` | Install a known version on another machine. | |

After slice 4, orka can work its own GitHub issues, so slices 5 to 13 can be its first real Tasks. Each slice from 4 on is a parent issue on GitHub, with one sub-issue for each part. Until the flow slice, each Task has one Step, so the agent in that Step also opens the pull request.

The triage Step and the pull request Step moved from the GitHub slice to the flow slice, because each needs a second Step. Pi, OpenCode and the other Step Kinds moved out of the agents slice into slice 5.

The OneDev Source is not in the list. It needs a custom State Mapping. It can come later.

## Added during the slices

- **Command confirmation** (from slice 2): before orka runs a project's commands for the first time, or after they change, it shows them and asks, as `direnv allow` does. It needs User Settings, so it goes with the Routing slice or earlier.

## Known gaps, accepted for now

- A crash in the few milliseconds between a process start and the PID write can leave two Workers on one Task.
- A child process that stays in a Run's process group after `sh` exits is not stopped.
- The Events of the pass in progress can be lost when orka stops.
- At start-up, orka can kill an unrelated process group if the kernel gave a recorded PID to a new group.
- If the orka binary is inside the project folder, an agent can rebuild it, and its code then runs under the allow rule for `orka report` with no prompt.
- An agent with no person cannot answer Claude Code's trust dialog in a folder that Claude Code has not seen. orka ends such a Run after 2 hours.
- The person's own Claude Code settings decide what an agent may run beyond `orka report`, `orka question` and `orka runs`. In auto mode, they also decide those.
- With no GitHub App, orka uses the person's own GitHub account. A comment by that account with orka's hidden block counts as a Run Record, and an agent that runs with the person's GitHub sign-in can write one. The GitHub App closes this gap (`docs/github-app.md`).
- An agent that runs as the person's system user can read `secrets.yaml`, and so the GitHub App's key.
- The local lock covers one machine. `orka report` on another machine can still write a Run Record at the same time as the loop (ADR 0043).
