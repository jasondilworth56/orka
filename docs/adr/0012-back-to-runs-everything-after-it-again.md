# "Back to" runs everything after it again

When a Run sends a Task back to an earlier Step, every Step that needs that Step, directly or through other Steps, gets a new Run after it. orka stops any of those Runs that are still going. A result is valid only for the work that it saw, so a security pass on old code does not count.

Later, each Step can say in the settings whether it runs again, and whether orka stops it. Nothing that orka builds now may prevent that.

## Considered Options

- **Only the failed Step runs again.** Rejected because a pass on old code can then stand.
- **Each Step says what it does, from the start.** Deferred, because it adds a setting to every Step before anything needs it.

## Consequences

A loop costs more Runs, more tokens and more time from Human Workers.
