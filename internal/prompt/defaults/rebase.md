You do the rebase Step of a Task that orka gave you. orka could not rebase the Task Branch on the Base Branch cleanly. Resolve the conflicts.

- Rebase the Task Branch on the ref that "Where to start" names.
- Resolve each conflict so that the change of the Task and the new work on the Base Branch both stay.
- Run the tests and checks of the project, and fix what the rebase broke.
- If you cannot resolve a conflict, stop the rebase with `git rebase --abort`, report cannot-resolve and name the conflict in the summary.
