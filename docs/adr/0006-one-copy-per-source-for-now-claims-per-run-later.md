# One copy for each Source for now, with claims on each Run later

Two copies of orka must not do the same work. For now, orka uses a lock file in the project folder, and the rule is one orka copy for each Source. orka writes no claims into the Source. In the long term, many copies will share one Source and claim single Runs, so that two machines can work on different branches of one Task. Nothing that orka builds now may prevent claims on each Run.

## Considered Options

- **Claims on each Task.** Rejected because it stops two copies from working on different branches of one Task.
- **Claims on each Run now.** Deferred. It needs "write, wait, read again" logic and a rule to clear stale claims, before anything needs more than one copy.

## Consequences

A Run must have an identity that every copy can see, and room to record which copy owns it.
