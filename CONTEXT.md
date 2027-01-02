# orka

orka reads Tasks from a Source and gives each Step of each Task to a Worker. A Worker can be a program or a person. One copy of orka runs in one project folder.

## Language

### The work

**Task**:
One piece of work that must go from not done to done. A Task lives in a Source.
_Avoid_: issue, ticket, item

**Parent Task**:
A Task that a person or an agent split into smaller Tasks. It holds no work of its own, so orka gives it no Steps. The smaller Tasks are its children.
_Avoid_: epic, sub-issue parent

**Source**:
The place where the Tasks of a project live, such as OneDev issues, GitHub issues or the Markdown files in a Tasks folder.
_Avoid_: tracker, backend, provider

**Tasks folder**:
The `.tasks` folder in a project, where a Markdown Source keeps one file for each Task. The file name gives the Task its identity.
_Avoid_: tasks dir, issues folder

**Task Label**:
A name that a person puts on a Task in the Source, such as a GitHub issue label or an entry in the `labels:` list of a Task file. A Step can run only for Tasks that have a given Task Label.
_Avoid_: tag

**Priority**:
How soon a Ready Task should start, compared with other Ready Tasks. It comes from the Source, such as a `priority:` label on GitHub.
_Avoid_: rank, importance

**Task Mode**:
Whether a person joins the agent Runs of a Task: **HITL** adds a person, and **AFK** lets the agent work alone. It comes from the Source, such as a `HITL` label on GitHub. With no Task Mode, the Worker decides.
_Avoid_: autonomy, attended

**Step**:
A kind of work that the Project Settings name once, such as "design", "build" or "review". Steps can form loops and branches, so a Step does not have a fixed position in a sequence.
_Avoid_: stage, phase, job

**Step Kind**:
A kind of work that orka knows, such as triage, design, build, review, docs, pull request, merge, unblock or rebase. Each Step has one Step Kind, which gives its default prompt and default Outcomes.
_Avoid_: type, template

**Run**:
One time that a Worker does a Step on a Task. If a Task goes through a loop, one Step can have many Runs on that Task.
_Avoid_: job, attempt, execution

**Outcome**:
The result that ends a Run, such as "approved" or "changes needed". Each Step names its own Outcomes. orka gives the Outcome "skipped" to a Step that does not run, because the Task lacks the Task Label that the Step needs.
_Avoid_: result, status, verdict

**Question**:
Something that a Worker asks a person during a Run, with its options. The Worker asks it in its own place. The Run Record holds a copy of the Question and of its answer.
_Avoid_: decision request, prompt, ask

**Run Record**:
The data that orka keeps on one Run in the Source. It shares a comment with the Run's output, with the data hidden under the output.
_Avoid_: state comment, metadata

### Workers

**Worker**:
Who does a Run. A Worker is one of four kinds: a **Human Worker**, a **Program Worker**, a **HITL Worker** or the **Merge Queue**. The Project Settings name one Worker for each Step. A Task Mode can change whether a person joins an agent Worker.
_Avoid_: agent, assignee, executor

**Human Worker**:
A person who does a whole Run alone. A project can have many Human Workers. orka starts nothing for the Run. It shows that the Task waits for a human and waits for that person's signal.
_Avoid_: user, gate, approver, "me"

**Program Worker**:
A program that does a Run with no help, such as an agent in a Harness.
_Avoid_: bot, agent

**HITL Worker**:
A program and a person that do one Run together. orka opens a tab or block where the program works and the person gives input alongside it. An agent Worker is a HITL Worker when its Project Settings say that a person joins, or when the Task Mode is HITL. The Task Mode AFK makes it a Program Worker.
_Avoid_: pair, assisted worker

**Merge Queue**:
The Worker inside orka that merges the pull requests of Tasks, one at a time. A Run of a Step whose Worker is the Merge Queue is a place in the queue. orka starts no process for it, and the Run stays Running until its pull request merges or fails.
_Avoid_: merge bot, merger, auto-merge

**Harness**:
The program that runs an agent, such as Claude Code, Pi or OpenCode. A Harness limits which models a Run can use.
_Avoid_: agent, tool, CLI

**Model Chooser**:
The part of orka that picks the model for one agent Run. When Routing is on, it asks a decision model, with the Task, the Step and the Harness's models. When Routing is off, the Harness uses its own default model.
_Avoid_: router, model picker

**Routing**:
The orka feature that lets the Model Chooser pick a model for each Run. A person turns it on when they sign in to OpenRouter during the orka setup.
_Avoid_: model selection, auto mode

### States

**Task State**:
Where a Task is on its own board. It is one of: **Ready**, **In Progress**, **Done** or **Not Done**. A new Task starts in Ready. If the project has a triage Step, the first Run of the Task is a triage Run.
_Avoid_: status, column, "Awaiting Triage"

**Not Done Reason**:
A mark on a Not Done Task that says why it stopped, such as punted, split or failed.
_Avoid_: resolution, close reason

**Waiting Label**:
A mark on an In Progress Task that says what it waits for, such as a human, or a problem that orka found and cannot repair alone, such as a Task Branch that it cannot rebase. It comes from the states of the Task's open Runs, or from that problem. A Task has one Waiting Label at a time, and orka's problem wins over a human.
_Avoid_: blocker, flag

**Run State**:
Where one Run is. It is one of: **Queued**, **Running**, **Waiting**, **Done** or **Failed**. A Task can have many open Runs at the same time, one for each branch.
_Avoid_: status

**State Mapping**:
The rule that turns a Source's own states into Task States, such as "OneDev Closed = Done".
_Avoid_: state map, translation

### Code

**Base Branch**:
The git branch that each Run starts from, and that the work of a Task goes back to, such as `main` or `staging`. The Project Settings can name it. If they do not, it is the repo's default branch.
_Avoid_: target branch, trunk

**Task Branch**:
The one git branch that holds the code work of a Task. It has a short name that a person can read.
_Avoid_: feature branch, issue branch

**Run Branch**:
A short git branch for one Run that writes code. It starts from the Task Branch, and orka joins it back when the Run ends.
_Avoid_: sub-branch, temp branch

**Start Commit**:
The Task Branch tip at the time orka made a Run Branch. A Run Branch that no longer holds its Start Commit rewrote the Task Branch.
_Avoid_: base commit, fork point

**Worktree**:
A git worktree made for one Run, of its Task Branch or of its Run Branch.
_Avoid_: workspace, checkout

### The app

**Project Settings**:
The settings of one project: its Source, Workers and Steps, and any overrides of User Settings. They are in the orka Folder.
_Avoid_: config, workflow file

**orka Folder**:
The `.orka` folder in a project. It holds the Project Settings, the schema that orka writes and any prompt overrides. It is in the repo by default.
_Avoid_: config folder, dot folder

**User Settings**:
The settings of the person who runs orka, for all of their projects, such as the Routing setup.
_Avoid_: global config, app settings

**Drain**:
A state that a person starts on the board, so that orka can be replaced. orka starts no new Run, and it exits when its agent and program Runs end. Human Runs stay open, because they go on without orka.
_Avoid_: shutdown, quit, stop

**Event**:
A report from the loop that something changed, such as "Run started" or "Task done". The screen, and later a Rex block or the attention layer, show Events. They never ask the loop directly.
_Avoid_: message, notification, update

## Example dialogue

> **Dev:** Task #42 is In Progress, but nothing is running. What is it waiting for?
>
> **Domain expert:** Its Waiting Label says "human". The security review Step has a HITL Worker, and the agent asked a Question in its Rex tab. The Run State is Waiting until someone answers.
>
> **Dev:** And the logic review?
>
> **Domain expert:** That Run ended with the Outcome "changes needed", which sends the Task back to build. When the new build Run is Done, both reviews and the docs Step get new Runs. Results on the old Task Branch don't count.
>
> **Dev:** What if build and review keep failing?
>
> **Domain expert:** The "back to" rule has a maximum. At that point orka starts no more loops and starts an unblock Run. The Project Settings say whether a person or an agent does it.

## Flagged ambiguities

- In Gaffer, **Step** means the events between two pieces of agent text. In orka, **Step** means a kind of work in the Project Settings. The two words are not related. Inside a Run, a Worker can have its own steps, such as the steps of `design-before-code`. Those are not orka Steps.
