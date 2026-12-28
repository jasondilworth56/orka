# States on the Task and on each Run

Branches will be common. For example, a code logic review, a security review and the documentation can run on one Task at the same time. So one state per Task cannot say where the Task is. Each Task has a small Task State (Ready, In Progress, Done, Not Done), and each Run has its own Run State (Queued, Running, Waiting, Done, Failed). An In Progress Task gets Waiting Labels from its open Runs, so a person can see what it waits for. A Not Done Task gets a Not Done Reason, such as punted, split or failed.

## Considered Options

- **The Step is the state**, like a column on a board. Rejected because a Task can then be at only one Step, which prevents branches.
- **One shared state on the Task, plus its current Step.** Rejected for the same reason.

## Consequences

The Source must hold more than one value for each Task, or orka must keep the Runs itself. Decision 6, what orka keeps across a restart, decides which.
