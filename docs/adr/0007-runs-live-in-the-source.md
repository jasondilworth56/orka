# Runs live in the Source

orka needs its Run records after a restart, and later every copy of orka must see them. So the Source adapter writes each Run into the Source, and orka keeps nothing of its own except the lock file. orka can also keep a local cache, but only one that it can delete and build again from the Source.

A Markdown Source keeps each Run in its own file in `.tasks/.runs/<task-id>/`, next to the Task files. Two machines could share those files only through git commits and conflicts, so a Markdown Source supports one copy of orka only. This is a limit of that Source, not of the design in ADR 0006.

## Considered Options

- **Runs in a local file in the project folder.** Rejected because another machine cannot see it, which prevents claims on each Run.

## Consequences

orka makes many calls to the Source, and the Source shows some clutter. A person can edit a Run record by hand and break it.

## Hidden data on GitHub and OneDev

GitHub does not show HTML comments in Markdown. OneDev runs rendered Markdown through Jsoup's `Cleaner` (`HtmlUtils.sanitize`), which drops comments. So on both Sources, a data block inside `<!-- -->` stays in the raw comment for orka and does not show on the page.
