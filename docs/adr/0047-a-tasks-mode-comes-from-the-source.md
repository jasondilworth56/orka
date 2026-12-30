# A Task's mode comes from the Source

A Task can have a Task Mode: `HITL` or `AFK`. The Source gives it. On GitHub, a `HITL` or `AFK` label gives it, in any letter case. In a Markdown Source, the `mode: hitl` or `mode: afk` frontmatter field gives it. Another value in the field is a problem with the Task file, as for `priority:`.

The Task Mode says whether a person joins the agent Runs of the Task. `HITL` adds a person. `AFK` removes the person, so the agent works alone. The Task Mode wins over the `person` value of the Worker, in both directions. A Task with no Task Mode uses the `person` value of the Worker, as before. The Task Mode changes only agent Workers. Human and program Workers do not change.

The Step still names one Worker for every Task. The Worker's kind, Harness and name do not change with the Task Mode.

When orka starts an agent Run, it decides whether a person joins and writes that in the Run Record. The Run keeps that value until it ends, even if a person changes the label during the Run. The Run Record still names the Worker.

If an issue has both the `HITL` and the `AFK` label, orka starts no Run of the Task. It sends one Event that names both labels. When a person removes one of the labels, the Task can start a Run again.

This ADR changes the acceptance criteria of Task 51. The Project Settings get no map from a label to a Worker, so the start-up check gets nothing new to refuse.

## Considered Options

- **A map from a label to a Worker on each Step, with a default Worker.** Rejected because the need is only "does a person join". A whole second Worker is more than that need, and the settings would be harder to read.
- **A person label on the Worker in the Project Settings.** Rejected for the same reason, and because a person would have to keep the settings and the Source in step.

## Consequences

`HITL` and `AFK` become label names that orka owns on GitHub. A project that uses them for another purpose gets a change of behaviour.

An `AFK` Task on a Worker with `person: true` runs alone, so the alone-time limit applies to it.

The Run Record now holds whether a person joins, and it is in the Source, where an agent can write. So the alone-time limit does not read the Run Record. orka keeps the value in memory when it starts the Run, and the limit reads that value. The limit applies only to the tabs that this copy of orka started, so the value is always in memory.

`orka question ask` reads the value from the Run Record, because it runs in a different process. An agent that sets the value to true can record a Question. orka accepts this, because the Run still ends at the alone-time limit.

The Run Record format goes to version 2 (ADR 0041), because an older orka refuses the new field. orka still reads version 1, where no person joins.
