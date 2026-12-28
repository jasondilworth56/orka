# Agents report a result with a typed command

An agent that orka starts, such as Claude Code or Pi, ends its Run with `orka report`, or with the same thing as a tool. The report holds an outcome, a summary and optional links. The command writes straight into the Run Record in the Source, so it works when the loop is not running. If the process exits with no report, the Run is Failed. Each other kind of Worker adapter has its own way to see that a Run is done, such as a key in orka for a Human Worker.

## Considered Options

- **A result file in the project folder.** Rejected because it works only on one machine, and an agent in a Rex tab often waits at its prompt and does not exit.
- **A comment with a marker in the Source.** Rejected because prose with a marker is easy to get wrong.

## Consequences

Every agent needs to know the command, through a skill or a prompt. The loop and the command can write the same Run Record at the same time, so orka must handle that clash.
