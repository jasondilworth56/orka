# Started Tasks get free places first

When a place for an agent Run becomes free, Runs of In Progress Tasks come before the first Run of a Ready Task. Inside each group, the order of the Source decides. Work then gets finished, not only started, and the board stays short.

## Considered Options

- **Only the order of the Source.** Rejected because a nearly done Task would get no special place.
- **A priority in the Project Settings.** Rejected because it adds a setting whose rules can be hard to predict.

## Consequences

A new urgent Task waits behind all the started work.
