# Writing Runs commit on a Run Branch, and orka joins it

A Run that writes code works on its own Run Branch, which starts from the Task Branch. When the Run ends, orka rebases the Run's commits onto the Task Branch, with the same code that keeps Task Branches rebased (ADR 0026). If the rebase has a conflict, the Task goes to the rebase Step (ADR 0028). Writing Steps can then run fully in parallel.

## Considered Options

- **One writing Run at a time for each Task.** Rejected because writing Steps such as tests and docs would have to take turns.
- **Only reading Runs in parallel.** Rejected because it would forbid parallel writing in every flow.

## Consequences

orka must remove each Run Branch after it joins (ADR 0027). A conflict between two parallel Runs stops the Task until a rebase Run ends.
