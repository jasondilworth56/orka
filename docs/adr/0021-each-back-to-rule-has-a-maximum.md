# Each "back to" rule has a maximum

A loop that never ends costs tokens on every round, and with ADR 0012 each round runs every later Step again. So each "back to" rule in the Project Settings has a maximum number of times, such as "changes needed: back to build, at most 2 times". Different loops cost different amounts, so each rule gets its own limit.

## Considered Options

- **One maximum for each Task.** Rejected because a cheap approval loop and an expensive build loop would share one number.
- **A maximum cost for each Task.** Rejected because the cost is not known when Routing is off, and a loop with a person costs time, not money.

## A rule with no maximum

If a rule gives no maximum, orka uses its built-in default. The file stays short, but a reader cannot see that limit in the file. A required `max`, and a project default with overrides, were both rejected as extra values to write.
