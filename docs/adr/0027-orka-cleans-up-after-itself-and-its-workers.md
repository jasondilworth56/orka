# orka cleans up after itself and its Workers

orka makes things that outlive a Run, such as worktrees, Task Branches, Rex tabs and processes. orka removes each one when nothing needs it any more, and it makes its agents do the same. A project with orka running must not fill up with old worktrees and branches.

## Consequences

orka must know everything that it and its Workers made, and when each thing stops being needed. The list will grow beyond worktrees.
