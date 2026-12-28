# Default prompts in orka, with overrides in the orka Folder

orka has sensible default prompts, so that a project needs no prompts of its own to start. A project can override a prompt with a file. A project keeps its Project Settings in a `.orka` folder: one settings file, and a `prompts` folder only when the project has overrides. When orka starts, it checks the orka Folder and refuses to start if it cannot use what is there.

## Considered Options

- **A prompt for each Step in each project.** Rejected because prompts would repeat across projects.
- **Only skills.** Rejected because a skill must be installed on each machine, and orka cannot check it from the repo.
