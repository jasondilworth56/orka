# Rebase conflicts go to a rebase Step

When orka cannot rebase a Task Branch cleanly, it stops the rebase and starts a Run of the project's rebase Step. rebase is a Step Kind with the Outcomes "resolved" and "can't resolve". "Can't resolve" sends the Task to the unblock Step (ADR 0022). Each project names the Worker for its rebase Step, and the init command puts a rebase Step into new Project Settings by default.

## Considered Options

- **The unblock Step.** Rejected because a conflict and a stuck loop need different prompts and can need different Workers.
- **Leave the Task Branch on the old base.** Rejected because the branch would drift, and the conflict could grow before anyone sees it.
- **Workers in User Settings, with one rebase Worker for every project.** Rejected because a project's Workers would then come from two places.
- **A default agent Worker that the project marks.** Rejected in favour of an explicit rebase Step.
