# A branch for each Task, and a worktree for each Run

orka keeps the code work of each Task on one Task Branch, and gives each Run its own worktree of that branch. Runs that go at the same time then cannot clash in one folder. A Task Branch has a short name that a person can read, not only a Task number. orka keeps each Task Branch rebased on the latest base branch where it can, with no setting on any Step. orka rebases a Task Branch only when no Run of that Task is going.

orka now does work in git itself. This does not break ADR 0016, which keeps the Source away from the code.

## Considered Options

- **One worktree for each Task.** Rejected because two Runs that write at the same time would share one folder.
- **The Worker manages the code, and orka only records the branch.** Rejected because each Worker would do it differently, and orka could not stop two Workers from using one branch.

## Consequences

Two Runs that write at the same time make two sets of commits, and orka must join them. Many worktrees use disk space, so orka must remove them (ADR 0027).

Only a GitHub Source gives a Task Branch a slug, such as `orka/7-fix-login`, because each GitHub ID is a number. In a Markdown Source, a Task Branch is `orka/<ID>`. A Markdown ID can start with a number, so a slug could make two Tasks share one Task Branch.
