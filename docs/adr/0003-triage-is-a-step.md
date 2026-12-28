# Triage is a Step

Triage decides whether a new Task is done as it is, split into smaller Tasks, or not done. orka makes triage a Step, so the settings name its Worker the same as for any other Step: a human, a program or a HITL Worker. If a project has no triage Step, its new Tasks go straight to the other Steps.

## Considered Options

- **Triage outside orka.** People triage in the Source, and orka acts only on Ready Tasks. Rejected because an agent could then not triage through orka.
- **Many triage Steps before Ready.** Rejected for now. It adds a second kind of Step before anything needs more than one.

## Consequences

A Source adapter must be able to create Tasks, because a triage Run can split a Task.
