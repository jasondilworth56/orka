# Steps can use skills and plugins, with plugins first

A Step can use the skills and the plugins of its Worker's Harness, as well as its prompt. Where a Harness has a plugin for the work, the plugin comes first. A plugin is more deterministic than a skill, and it uses fewer tokens.

## Consequences

Plugins and skills belong to a Harness, so a Step that needs one depends on its Worker's Harness. orka's start-up check must find out whether the plugin or skill is there.
