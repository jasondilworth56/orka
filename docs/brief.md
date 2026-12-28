# orka: the starting brief

This brief records where the idea stands at the start. It comes from a conversation with Jason on 28 December 2026. It is a starting point to question, not a set of agreed decisions.

## The idea

Jason wants to put tasks somewhere and have them done. The tasks come from a place that can change. The work is done by a worker that can change. Each project needs a different amount of Jason in the work. He does some projects himself, and agents do others completely. Most projects are between the two.

`orka` is one app. Jason starts it in a project folder. Several copies can run at the same time, one for each project.

## The shape so far

Each pass of the loop does these steps:

1. Read the tasks from the source.
2. Look at the state of each task.
3. Ask the project settings which step comes next, and who does it.
4. Give that step to that worker.
5. Write the result back to the source.

The parts are:

- **Source**: where the tasks live. Examples are OneDev issues, GitHub issues, a Markdown file and Gaffer.
- **Worker**: who does a step. Examples are Pi in a Rex tab, Claude Code, a OneDev AI user and Jason himself.
- **Project settings**: the steps for one project, and who does each one. The settings file is in the repo by default. An option on the command line can give another path.
- **The loop**: the same for every project. It knows nothing about a project except its settings.

## Things that Jason said

- The app is a CLI or TUI first.
- Later, Jason hopes that it can be a Rex block. That block could open other blocks, for example to show the work visually.
- It can send a signal to a central attention layer. That layer is out of scope for now, but the design must not prevent it.
- For a repo that is not his, Jason can keep the settings file out of git.
- `orka` is a working name. It can change before the app is public.

## Ideas raised, not decided

- Keep the loop apart from the screen. The loop reports what changed. The TUI, and later a Rex block, show those reports.
- If two copies start in the same folder, they could take the same task. A lock file could prevent that.
- If two folders share one source, the source must record which copy has taken a task.
- A source adapter could have four jobs: list tasks, claim a task, change a state and add a comment.
- A worker adapter could have two jobs: start a step and report the result.
- One shared list of task states could connect everything. A first list to question is: new, ready, in progress, waiting for me, done, and failed.

## Open decisions

Jason decides each of these. Do not choose for him.

- The language and the TUI framework.
- The architecture of each part, and how the parts connect.
- The task states, and how each source maps its own states to them.
- The settings file: its format, its name, and what it can express.
- Versioning of the app and of the settings file.
- A command that initialises a project.
- How a worker reports a result, and how `orka` knows that a step is done.
- How a worker asks Jason a question, and how the answer gets back.
- What `orka` keeps across a restart, and where it keeps it.
- The words for each thing, recorded in `CONTEXT.md`.

## Related work

- `~/repos/gaffer` is Jason's central web app for his projects. Its `CONTEXT.md` and `docs/principles.md` show how he has made similar decisions before. `orka` is a separate project.
- `~/.agents/plugins` holds Jason's Pi Roam plugins, `design-before-code` and `pi-ask`. They show the kind of step and question that a worker can need.
- Jason's skills include `design-before-code`, `grill-with-docs`, `code-review` and `decision-request`. A project's steps could use them.
