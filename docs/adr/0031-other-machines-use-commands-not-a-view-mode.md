# Other machines use commands, not a view mode

Only one copy of orka runs the loop for a Source (ADR 0006). On another machine, a person uses `orka waiting` to list the human Runs that wait, and `orka report` to end one. There is no TUI mode without a loop, so nobody can start a second loop by mistake.

## Considered Options

- **A view mode of the TUI** with no loop. Deferred, because a person could forget the flag and start a second loop.
