# Design: Run Branches, and orka joins them (Task 32)

## Goal

Each agent Run works on its own Run Branch, which starts from the Task Branch. When the Run ends with a good Outcome, orka rebases the Run's commits onto the Task Branch and moves the Task Branch to the result. Then orka removes the Worktree and the Run Branch.

Acceptance criteria:

- A Done Run's commits reach the Task Branch.
- Parallel Runs join one after the other.

ADRs: 0026 (a Task Branch, and a Worktree for each Run), 0027 (cleanup), 0028 (rebase conflicts go to a rebase Step), 0044 (this Task). Task 33 builds the rebase Step. Task 34 builds the full cleanup. Task 35 lets two agent Runs of one Task be open at the same time. This design leaves room for them and builds none of them.

## What exists now

- `taskbranch.Ensure` finds or makes the Task Branch, under `refs/heads/orka/`.
- `worktree.Add(projectFolder, runID, taskBranch)` checks out the Task Branch in `.orka/worktrees/<task>/<step>-<n>`. Before that, `removeLeftOn` removes any Worktree in that folder that has the Task Branch checked out. This is safe only because a Task has one agent Run at a time.
- `loop.startAgent` calls `Ensure`, builds the prompt, then calls `worktree.Add`.
- `loop.endTab` closes the tab and calls `removeWorktree`. `closeEndedTabs`, `processEnded` and the "worked alone too long" path all go through `endTab`.
- `loop.startRuns` keeps one agent Run open for each Task (`tasksWithAnAgent`).
- The prompt (`prompt.startText`) tells the agent to commit on the Task Branch, and to follow its own rules for pushes and pull requests.
- `orka report` always sets the Run State to Done, also for the Outcome `failed`. A Run is Failed only when orka fails it.

## Which Runs get a Run Branch

Each agent Run gets a Run Branch. A Run that reads only, such as a review, makes no commits, so its join changes nothing. Then orka needs no new setting to mark a Step as a writing Step. Program and Human Runs work in the project folder, and this Task does not change them.

## The name of a Run Branch

`orka-runs/<task-id>/<step>-<n>`, such as `orka-runs/32/build-1`. It is the Run ID with a prefix.

The prefix cannot be under `orka/`. git cannot hold `orka/32` and `orka/32/build-1` at the same time, because one ref would be a file and the other a folder. A Task Branch with no slug has the name `orka/32`. `taskbranch.find` also reads every branch under `orka/`, and must not see a Run Branch as a Task Branch.

The name comes from the parsed parts of the Run ID, as `run.FilePath` does. orka checks it with `settings.CheckBranchName` before it goes into a prompt.

## Start of a Run

In `loop.startAgent`, after `taskbranch.Ensure`:

1. `runbranch.Make(projectFolder, runID, taskBranch)` runs `git branch --no-track <run branch> <task branch>`. If the Run Branch exists already, `Make` fails. Run numbers do not repeat, so an existing Run Branch is an error.
2. `worktree.Add(projectFolder, runID, runBranch)` checks out the Run Branch, not the Task Branch.
3. The prompt names the Run Branch and the Task Branch.

If a later step fails, orka removes the Worktree and the Run Branch, which has no commits yet.

`removeLeftOn` goes. No Worktree checks out the Task Branch now, so nothing is left on it.

## The join

The join happens when the tab of a Done Run closes, in `endTab`, before orka removes the Worktree. The Worktree is the place where the rebase runs. `runbranch.Join(projectFolder, worktreeFolder, taskBranch)` does these steps:

1. Read the tip of the Task Branch: `git rev-parse refs/heads/<task branch>`. Keep it as `before`.
2. If a worktree outside `.orka/worktrees` has the Task Branch checked out, refuse. A person could have it open in the main checkout, and a moved branch would leave their files out of date.
3. In the Run's Worktree, run `git rebase <task branch>`. git finds the point where the Run Branch started. It skips a commit that is on the Task Branch already. If the Worktree has changes that are not committed, git refuses, and orka keeps the Worktree, as it does now.
4. If the rebase stops on a conflict, run `git rebase --abort`. Keep the Worktree and the Run Branch. Give a `JoinFailed` Event. See Question 2.
5. Move the Task Branch: `git update-ref refs/heads/<task branch> HEAD <before>`. git moves the branch only if it is still at `before`, so a change from a person between step 1 and step 5 is not lost.
6. Remove the Worktree, then `git branch -D <run branch>`. The Run Branch tip is now an ancestor of the Task Branch, so nothing is lost. orka checks this with `git merge-base --is-ancestor` before the delete.

If the Run has no commits, steps 3 and 5 change nothing.

A Run that ends with the Outcome `failed`, and a Run that orka fails, do not join. See Question 3.

### Why the rebase runs in the Run's Worktree

The Task Branch is not checked out anywhere, so orka cannot use `git merge --ff-only` on it. `git replay` can rebase without a worktree, but git calls it experimental. The Run's Worktree exists already, and git refuses to rebase over changes that are not committed. That is the check that orka needs.

### "One after the other"

The loop is one goroutine. `closeEndedTabs` handles the ended Runs of a pass in order of Run ID, and each join ends before the next starts. A second Run that started from the same Task Branch tip rebases onto the first Run's result, so its commits come after the first Run's commits.

`closeEndedTabs` runs before `settle` and `startRuns` in a pass. So the next Step's Run starts on a Task Branch that has the joined commits.

### A join that orka did not finish

orka can stop between a report and the join. Then the Run is Done and its Run Branch still exists. git holds the fact: a Run Branch of an ended Run is a Run Branch that is not joined. orka needs no new field in the Run Record.

On each pass, before `settle`, `joinLeftRunBranches` lists `refs/heads/orka-runs/`. For each Run Branch of a Done Run with no tab, it makes a Worktree of the Run Branch if there is none, and joins it. orka adds the Task of a Run Branch that it cannot join to `blocked`, so `settle` and `startRuns` skip that Task. Then the Task cannot go to Done with commits that are not on the Task Branch.

## Data shapes and interfaces

New package `internal/runbranch`:

```go
// Prefix holds each Run Branch, apart from the Task Branches under orka/.
const Prefix = "orka-runs/"

// Name gives the Run Branch of a Run, such as orka-runs/32/build-1.
func Name(runID string) (string, error)

// Make makes the Run Branch of a Run from the tip of the Task Branch.
func Make(projectFolder, runID, taskBranch string) (string, error)

// Join rebases the Run Branch in its Worktree onto the Task Branch, and moves the Task Branch to the result.
func Join(projectFolder, worktreeFolder, taskBranch string) error

// ErrConflict is the error of a Join that stopped on a conflict. The Run Branch is as it was before the Join.
var ErrConflict = errors.New(...)

// Delete deletes a joined Run Branch. It refuses one whose commits are not on the Task Branch.
func Delete(projectFolder, runID, taskBranch string) error

// Left gives the Run ID of each Run Branch that exists.
func Left(projectFolder string) ([]string, error)
```

Changes to existing code:

- `worktree.Add(projectFolder, runID, branch)`: the last parameter is any branch. `removeLeftOn` and its helpers go.
- `prompt.Input` gets `RunBranch`. `startText` names both branches. See the prompt below.
- `event.JoinFailed` is a new Event kind, with the Run ID in `Ref` and the reason in `Message`.
- `loop.endTab` takes the Run, so it knows if the Run is Done. It joins before `removeWorktree`.
- `loop.pass` calls `joinLeftRunBranches` after `closeEndedTabs`, and adds to `blocked`.

The join needs the Task Branch name at the end of the Run. `taskbranch.Ensure` gives it again, from git, with no new field.

## The prompt

`startText` becomes:

> You work in a Worktree of the Run Branch orka-runs/32/build-1. It starts from the Task Branch orka/32-fix-login, which starts from the Base Branch, main.
> Commit your work on the Run Branch. Do not change to another branch.
> Commit all of your changes before you report. When you report, orka puts your commits on the Task Branch and removes the Worktree.

The push line depends on Question 1.

## Tests

Integration tests through real git, with `testproject`, in `internal/runbranch`:

- A Done Run's commits reach the Task Branch.
- Two Run Branches from one Task Branch tip both reach the Task Branch, the second after the first.
- A conflict leaves the Task Branch and the Run Branch as they were.
- A Run with no commits leaves the Task Branch as it was.
- A Worktree with changes that are not committed does not join.
- The Task Branch does not move when a person has it checked out.
- The Task Branch does not move when it changed during the join.
- `Delete` refuses a Run Branch whose commits are not on the Task Branch.
- A Run Branch name does not clash with a Task Branch that has no slug.

Loop tests, with the fake Rex:

- An agent Run starts in a Worktree of its Run Branch.
- When an agent Run reports done, its commits are on the Task Branch before the next Step starts.
- A Done Run whose Run Branch was not joined is joined on the next pass after a restart.
- A Task with a Run Branch that does not join does not go to Done.

The second acceptance criterion needs two Runs of one Task that start from one tip. Until Task 35, the loop opens one agent Run of a Task at a time. So the `runbranch` test proves the order, and Task 35 adds the loop test. See Question 4.

## Risks

- **A person or an agent pushes the Run Branch.** The prompt says what to do, but an agent can follow its own push rules. Then `orka-runs/...` branches appear on origin. Question 1 decides who pushes.
- **The agent changes branch or rewrites the history of the Run Branch.** The rebase still works if the commits come after the start point. If the agent resets to a commit before the start point, the rebase gives the Task Branch tip, and the join changes nothing. If the agent checks out another branch, the join rebases that branch. orka could check that the Worktree's HEAD is still the Run Branch, and refuse if not.
- **Parallel Runs and a GitHub pull request.** If the Task Branch is pushed after the first join, a later join adds commits on top. That is a fast-forward on origin, so no force push is needed. A rebase on the Base Branch (Task 33) does need a force push, but that is Task 33.
- **Run Branches of Failed Runs collect.** Until Task 34, they stay in the repo. `git branch --list 'orka-runs/*'` shows them.
- **Two Markdown Tasks can share one Task Branch (issue 69).** Then two Tasks join onto one branch. This design does not make it worse, and it does not repair it.

## Questions

**1. Who pushes the Task Branch?**

Today the build agent pushes the Task Branch and can open a pull request. On a Run Branch, a plain `git push` pushes the Run Branch, and the joined commits are only local.

- **A.** orka pushes the Task Branch after each join, if the repo has `origin`. Agents do not push. The pull request Step only opens the pull request. *Recommended*: one place pushes, and origin never sees a Run Branch.
- **B.** The agent pushes with `git push origin HEAD:<task branch>`. This breaks when two Runs run in parallel, because the second join changes the commit IDs and origin then needs a force push.
- **C.** Nobody pushes in this Task. The pull request Step pushes the Task Branch before it opens the pull request. Task 33 or a later Task decides more.

**2. What happens on a conflict before Task 33 builds the rebase Step?**

- **A.** orka keeps the Run Branch, gives a `JoinFailed` Event, and blocks the Task. A person resolves the conflict by hand and deletes the Run Branch, or Task 33 later starts a rebase Run. *Recommended*: nothing is lost, and the Task cannot go to Done without the commits.
- **B.** orka marks the Task Not Done with the reason `failed`.
- **C.** Build the rebase Step in this Task as well.

**3. Do the commits of a Run that does not end well join?**

This covers a Run that reports the Outcome `failed`, and a Run that orka fails.

- **A.** They do not join. orka keeps the Run Branch, and Task 34 decides when to delete it. *Recommended*: a failed Run's half-done work does not reach the Task Branch, and nothing is lost.
- **B.** They do not join, and orka deletes the Run Branch at once.
- **C.** They join, the same as a Done Run.

A Run with a stop Outcome such as `changes-needed` is a Done Run with a good report. This design joins it. Say if it should not.

**4. How does this Task prove that parallel Runs join one after the other?**

- **A.** A `runbranch` integration test with two Run Branches from one tip. Task 35 adds the loop test when it lets two agent Runs of one Task be open. *Recommended*: Task 35 already owns the parallel loop.
- **B.** Lift the limit of one agent Run for each Task in this Task, and take that part out of Task 35.

## What the build did

Nobody answered the questions before the build Run. The build took each recommended option: 1A, 2A, 3A and 4A. A person can change each one in review.

The build differs from the design in these points:

- `endTab` does not join. A new pass step, `finishRunBranches`, deals with each Run Branch of an ended Run that has no tab. It also does the join after a restart, so one path does both.
- For a Run that does not join, `finishRunBranches` removes the Worktree and keeps the Run Branch.
- `Join` refuses when any worktree has the Task Branch checked out, also one in `.orka/worktrees`. A Worktree from before this change can still have the Task Branch checked out.
- `Join` refuses when the Worktree does not have the Run Branch checked out.
- orka pushes the Task Branch after each join that finishes, also when the Task Branch did not move. A push that failed before then goes again.
- A Worktree that orka cannot remove after a join gives a `WorktreeKept` Event, and blocks the Task. A failed push gives a `TaskBranchNotPushed` Event, and does not block the Task.
- The default build and docs prompts no longer tell the agent to push and open a pull request. The pull request Step does that.
