# Each Step names its own Outcomes

Steps end in different ways. An approval is approved or rejected, a review is passed, changes needed or blocked, and a triage is ready, split or not worth doing. So each Step lists its own Outcomes in the settings, and each Outcome can have its own rule, such as "changes needed: back to build". `orka report` refuses an Outcome that is not on the Step's list. orka gives the list to the agent in its prompt.

## Considered Options

- **One fixed list for all Steps**, such as passed and failed. Rejected because the settings read less clearly, and two kinds of failure could not go to two different places.
- **A fixed list that each Step can rename.** Rejected for the same second reason.
