# One process, with the loop apart from the screen

`orka` runs as one process in a project folder. The loop draws nothing. It sends Events, and the TUI reads the Events and draws them. The Events are plain data, so a Rex block or the attention layer can read them later with no change to the loop. If orka stops, Runs that live outside orka, such as a Claude Code Run in a Rex tab, keep going.

## Considered Options

- **A background process and a separate screen.** Rejected for now because start, stop, status and stale sockets cost a lot to build. A headless mode of the same loop can give this later.
- **One process, with the TUI calling the loop directly.** Rejected because a Rex block or the attention layer would then need a rewrite.

## Consequences

When orka starts again, it must find the Runs that went on without it.
