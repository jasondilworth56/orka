# A human is a Worker, not a separate kind of thing

The amount of human work in a project changes from project to project. So the project settings name a Worker for each Step, and a person is one kind of Worker. A Worker is a Human Worker (a person alone), a Program Worker (a program alone) or a HITL Worker (a program and a person together in one tab or block). A project can have many Human Workers. To move a project between "all human" and "all agents", change only the Workers in the settings.

## Considered Options

- **A Gate between Steps.** Workers are always programs, and a human is a yes or no check. Rejected because triage and merge are work, not checks, and because the settings would then need two models.
- **Humans outside orka.** orka drives only programs, and people act in the Source directly. Rejected because orka could not show what waits for a human, and a project that people do themselves would get nothing from orka.

## Consequences

A Human Worker's Run has no process. orka must get the "done" signal from the person.
