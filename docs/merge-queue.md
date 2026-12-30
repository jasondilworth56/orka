# Merge pull requests with the merge queue

The merge queue of orka merges the pull requests of Tasks, one at a time, with no agent in almost every case. It costs no tokens. It starts an agent only if a pull request has conflicts. ADR 0048 gives the reasons.

## Set it up

Give the merge Step the Worker kind `merge-queue`. The Step has no Step Kind.

```yaml
workers:
  queue: { kind: merge-queue }
steps:
  - { name: merge, worker: queue, needs: [human-review] }
```

Put the merge Step after the Steps that review the work, so that only reviewed work merges.

## What you need

- A GitHub Source. orka refuses a merge queue with a Markdown Source.
- If orka writes to GitHub as a GitHub App, the app needs **Pull requests**, **Contents** and **Checks**. See [the GitHub App setup](github-app.md).
- For a conflict, `claude` on the `PATH`, and a git sign-in that can push to origin with no password prompt.

## What it does

A Run of the merge Step is a place in the queue. orka starts no process for it, and the Run stays Running until its pull request merges or fails. orka takes the Runs one at a time, by the Priority of the Task and then by the time that the Run started.

For each Run, orka finds the open pull request of the Task Branch. Then it does these steps again until the pull request merges:

1. If the pull request is behind its base branch, orka asks GitHub to update the branch.
2. If the checks still run, orka waits 20 seconds and looks again.
3. If a check fails, the Run ends with the Outcome `failed` and the name of the check.
4. If the checks pass, orka merges the pull request. It uses a merge commit if the repo allows it. If not, it uses the method that the repo allows.
5. If GitHub refuses the merge, such as after the base branch moved, orka looks again. After five refusals, the Run fails.

If the pull request has conflicts, orka merges the base branch into a Worktree of the Task Branch. Then it starts Claude Code with no tab, and tells it to resolve the conflicts, keep both sides, run `make check` or `make test` and commit. orka checks that no conflict is left and that the merge is committed. Then it pushes the Task Branch and removes the Worktree. orka does this once in each Run. A second conflict ends the Run with the Outcome `failed`.

The Run ends with the Outcome `done` and the link of the merged pull request. If the pull request is already merged, the Run ends at once with its link. If the pull request does not merge in two hours, the Run fails.

## Restarts and drains

A merge queue Run has no process, so it does not count against `max_agent_runs`, and a drain does not wait for it. When orka stops, the Run stays Running. The next copy of orka puts it back in the queue.

Each Run writes what the merge queue does to its log file in `.orka/logs` when `debug: true` is in the Project Settings.
