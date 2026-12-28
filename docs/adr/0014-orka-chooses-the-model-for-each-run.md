# orka chooses the model for each Run, with routing built in

The right model depends on the Task and the Step. A typo fix does not need the model that a security review needs. So orka has routing built in. When a person signs in to OpenRouter during the orka setup, routing is on. Before an agent's Run starts, the Model Chooser asks a decision model to pick one model. It gives the decision model the Task, the Step and the models that the Harness can use. orka keeps a cache of the models of each Harness. orka records the model in the Run Record, so that cost can be compared with Outcomes later.

If routing is not set up, each Harness uses its own default model. The project settings hold only overrides, such as routing off for this project.

## Considered Options

- **The provider chooses**, through a routing endpoint such as OpenRouter's automatic routing. Rejected because it works only for some Harnesses, and orka may not know which model did the work.
- **The agent chooses**, for example with a Haiku subagent in Claude Code. Rejected because each Harness does it differently, and orka can neither control nor record the model.
- **The Model Chooser configured in each project's settings.** Rejected because routing is a part of orka, not of a project. Each project would repeat the same setup.

## Consequences

orka must know the models of each Harness and how to pass a model to it. Pi and OpenCode can list their models. Claude Code cannot, so its list must come from its adapter. A call to the decision model before each Run costs time and money. orka needs settings of its own, apart from the project settings (ADR 0017).
