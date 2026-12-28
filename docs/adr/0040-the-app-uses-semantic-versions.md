# The app uses semantic versions

orka releases use semantic versions, such as `v0.1.0`, marked with git tags. Go modules use the tags, so a person can install a known version. The first number says when a change can break something. Before `v1`, anything can change.

## Considered Options

- **Date versions.** Rejected because the version would say nothing about whether an upgrade can break the settings or the Run Records.
- **No releases, only `main`.** Rejected because nobody could install a known good version.
