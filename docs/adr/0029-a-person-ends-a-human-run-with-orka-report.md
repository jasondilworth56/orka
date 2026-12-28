# A person ends a human Run with `orka report`

A person ends a Human Worker's Run with the same typed command that agents use, `orka report`, and gives an Outcome from the Step's list. The TUI key is a front for the same command. The command writes to the Run Record in the Source, so it works from any machine that has orka and the repo, and when the loop is not running.

## Considered Options

- **A key in the orka screen only.** Rejected because the person would have to be at the machine where the loop runs.
- **A comment or label in the Source.** Rejected for the same reason as ADR 0009: prose with a marker is easy to get wrong.
- **orka checks for evidence of the Outcome**, such as a merged branch. Rejected for now, because many human Steps leave no evidence.
