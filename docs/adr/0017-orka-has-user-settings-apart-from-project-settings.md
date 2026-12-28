# orka has User Settings, apart from Project Settings

Some setup belongs to the person who runs orka, not to a project. The first example is the OpenRouter sign-in that turns on routing (ADR 0014). So orka has two kinds of settings. User Settings hold the setup for every project on that person's machine. Project Settings hold the Source, the Workers and the Steps of one project, plus overrides of User Settings where a project needs them.

## Consequences

The settings format and the versioning decisions apply to both kinds. A secret, such as an OpenRouter key, must not go into Project Settings, because Project Settings are in the repo by default.
