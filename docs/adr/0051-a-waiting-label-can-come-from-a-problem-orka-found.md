# A Waiting Label can come from a problem that orka found

ADR 0002 gives an In Progress Task its Waiting Labels from its open Runs. Some problems stop a Task too, and no open Run shows them. When orka cannot rebase a Task Branch, or cannot join a Run Branch, the Task waits, and a person sees only an In Progress Task with no open Run.

A Waiting Label can also come from such a problem. The name of the reason goes in the label, such as `orka:waiting: cannot rebase`. A Task has one Waiting Label at a time. A problem that orka found wins over a human Run that waits, because the human cannot move the Task while the problem stays. When the problem goes away, orka removes the label.

## Consequences

The Source holds the reason in its label, so `SetWaiting` takes the reason and not a yes or no. A Markdown Source still keeps no label.
