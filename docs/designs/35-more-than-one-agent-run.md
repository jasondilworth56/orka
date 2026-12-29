# Design: more than one agent Run at a time (Task 35)

## Goal

orka can have two or more agent Runs open at the same time, each in its own Worktree. The only limit is `max_agent_runs` from the Project Settings (ADR 0024). Two Runs of one Task can be open together, as ADR 0044 says.

Acceptance criterion:

- Two agent Runs can be open at the same time in their own Worktrees.

ADRs: 0024 (one maximum for each project), 0026 (a Worktree for each Run), 0027 (cleanup), 0028 (rebase conflicts), 0044 (Run Branches).

## What exists now

Two limits keep agent Runs to one at a time.

1. **The default maximum.** `settings.DefaultMaxAgentRuns` is 1 (`internal/settings/settings.go:33`). Its comment says why: "every Run works in the project folder until each Run gets its own worktree". Task 31 gave each agent Run its own Worktree, so that reason is gone. A project can already set `max_agent_runs: 2`, and then two Runs of two different Tasks open together. `TestTheSettingsCanLetTwoAgentRunsBeOpenAtATime` proves this.
2. **One agent Run for each Task.** `loop.startRuns` skips a Task that has an open agent Run or a live tab (`agentBusy`, from `tasksWithAnAgent`, `internal/loop/runs.go:94-163`). This limit came in commit 2bfd26f, because each agent Run checked out the one Task Branch, and git lets only one worktree check out a branch. `worktree.removeLeftOn` depends on the same rule (`internal/worktree/worktree.go:67-68`). `TestATaskHasOneAgentRunOpenAtATime` pins it.

Task 32 (pull request 76, not merged yet) gives each agent Run its own Run Branch. No Worktree checks out the Task Branch after that, so the reason for limit 2 is gone too. Pull request 76 removes `removeLeftOn`, but it keeps `agentBusy`. Its design leaves the parallel loop test to this Task (its Question 4A).

## Approach

This Task removes limit 2 and changes the default of limit 1. It builds on pull request 76.

1. **Remove the limit for each Task.** In `startRuns`, delete `agentBusy` and `tasksWithAnAgent`. An agent Step then waits only for `openAgents >= maxAgents`. Remove the line of the `startRuns` doc comment that says "A Task has one agent Run open at a time".
2. **Change the default maximum.** Set `DefaultMaxAgentRuns` to the value that Question 2 gives, and write a comment with the new reason: cost and rate limits (ADR 0024), not the project folder.
3. **Change the schema description.** The description of `max_agent_runs` in `internal/settings/schema.go:57` takes the default from the constant, so it changes with no edit. orka writes `.orka/schema.json` again at start.

Nothing else in the loop needs a change:

- Each Run has its own Run ID, so its Worktree folder, Run Branch, prompt file, Rex tab label and capture file are already different from those of another Run.
- `taskbranch.Ensure` runs in the one loop goroutine. When two Runs of one Task start in one pass, the first makes the Task Branch and the second finds it.
- `finishRunBranches` joins ended Runs one after the other, in order of Run ID (pull request 76). A Run that started from an older tip rebases onto the newer tip.
- A join conflict blocks the Task (pull request 76, its answer 2A), until Task 33 starts a rebase Run.
- Started Tasks still come first (ADR 0025). With no limit for each Task, a Task with three parallel agent Steps can take three places before a Ready Task gets one. ADR 0025 asks for that.

## Data shapes and interfaces

No new types, fields, Events or settings. The changes are:

| Where | Change |
|---|---|
| `settings.DefaultMaxAgentRuns` | The value from Question 2, with a new comment. |
| `loop.startRuns` | No `agentBusy` check. |
| `loop.tasksWithAnAgent` | Deleted. |

## Tests

Loop tests with the fake Rex, through real git:

- **Two agent Runs of one Task are open at the same time in their own Worktrees.** One Task, two agent Steps that need nothing, `max_agent_runs: 2`. The fake agent writes `pwd` and `git branch --show-current`. Both Runs start before either reports. The two folders are different, and each is on its own Run Branch. This is the acceptance criterion.
- **Two parallel agent Runs of one Task both put their commits on the Task Branch.** Each fake agent commits a different file and reports done. After both join, the Task Branch has both commits, one after the other. This is the loop test that pull request 76 left to this Task.
- **The maximum of agent Runs also counts the Runs of one Task.** One Task, three agent Steps that need nothing, `max_agent_runs: 2`. Only two Runs start until one ends.
- **The default lets N agent Runs be open at a time.** Only if Question 2 changes the default.

Existing tests that pin the old behaviour:

- `TestATaskHasOneAgentRunOpenAtATime` pins limit 2, which this Task removes on purpose. The first new test above takes its place. This reverses a decision. It does not weaken a test.
- `TestOnlyOneAgentRunIsOpenAtATime` uses the default. If the default changes, the test sets `max_agent_runs: 1` and gets a new name and docstring: "the maximum of one agent Run keeps a second Run Queued". Its present docstring says "two agents never work in the one project folder", which is no longer the reason.

## Risks

- **Cost and rate limits.** A higher default can open more agents than a person expects, on a project with no `max_agent_runs`. ADR 0024 is about this. Question 2 decides.
- **Conflicts between parallel Runs.** Two Runs of one Task that change the same lines conflict at the join. Until Task 33, the Task then waits for a person. With one Run for each Task, this could not happen.
- **Rebases on the Base Branch get fewer chances.** ADR 0026 says that orka rebases a Task Branch only when no Run of the Task is going. With parallel Runs, a busy Task has fewer such moments. Task 33 must deal with this. This Task does not make it worse for a Task with one agent Step at a time.
- **Pull request 76 is not merged.** If this Task merges first, two agent Runs of one Task try to check out the one Task Branch, and the second fails to start. So this Task must merge after pull request 76. See Question 1.
- **Many Rex tabs in one session.** Each agent Run opens a tab. A higher default means more tabs. This is a nuisance, not a fault.

## Questions

**1. How does this Task depend on pull request 76?**

The limit for each Task can go only after Run Branches are on `main`.

- **A.** Wait until pull request 76 merges, then rebase the Task Branch on `main` and build. *Recommended*: the pull request of this Task then holds only this Task's change.
- **B.** Build now on top of the branch of pull request 76, and merge after it.
- **C.** Build only the default change now, and make a new Task for the limit for each Task.

**2. What is the new default of `max_agent_runs`?**

The old reason for 1 is gone. The reason for a default now is cost, rate limits and the number of Rex tabs (ADR 0024).

- **A.** Keep 1. Change only its comment. A project must set `max_agent_runs` to get parallel Runs.
- **B.** 2. The acceptance criterion holds with no setting, and the cost stays small. *Recommended*.
- **C.** 3 or more.

**3. Does the Task text mean limit 1 or limit 2?**

"The fixed maximum of one agent Run goes away" can mean the default of 1, or the limit of one agent Run for each Task. This design removes limit 2 and asks about limit 1 in Question 2. Say if the Task meant only one of them.
