# Priority comes from the Source

A Ready Task can have a Priority: `high`, `medium` or `low`. The Source gives it. On GitHub, a `priority: high`, `priority: medium` or `priority: low` label gives it. In a Markdown Source, the `priority:` frontmatter field gives it. A Task with no Priority starts after `medium` and before `low`.

When a place for a Run becomes free, In Progress Tasks still come first, as ADR 0025 says. Then Ready Tasks start in order of Priority. Inside each Priority, the Task number decides.

This ADR changes the order inside the Ready Tasks that ADR 0025 left to the Source.

## Considered Options

- **A priority in the Project Settings.** Rejected, as ADR 0025 rejected it. A person would have to keep the settings and the Source in step.
- **The order of the Source alone.** Rejected because a person could not make an urgent Task start first without changing its number.

## Consequences

A Priority label change can change the order of Ready Tasks between two passes. This is intended.

A new `high` Task still waits behind all the In Progress Tasks.
