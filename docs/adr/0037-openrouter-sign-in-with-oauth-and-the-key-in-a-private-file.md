# OpenRouter sign-in uses OAuth, and the key lives in a private file

A person turns on Routing by signing in to OpenRouter with OAuth. The flow gives orka an API key, and orka keeps it in `secrets.yaml` in the User Settings folder (ADR 0036), with permissions that let only that person read it. Later secrets, such as a token for a Source, go in the same file. orka warns if the file is inside a git repo.

## Considered Options

- **The system keychain.** Rejected because a Linux server with no desktop often has none, and it needs a new dependency.
- **The keychain where there is one, and the file elsewhere.** Rejected because it gives two ways to build and test.
- **Environment variables only.** Rejected because orka would get the key from OAuth and then not keep it.

## Consequences

The key is plain text on the disk.
