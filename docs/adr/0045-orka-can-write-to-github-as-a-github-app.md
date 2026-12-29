# orka can write to GitHub as a GitHub App

On a GitHub Source, orka trusts a comment as a Run Record only if orka's own account wrote it. When orka uses the person's own token, an agent that runs with the person's GitHub sign-in can write such a comment. So orka can sign in as a GitHub App. The app's comments, labels and closes then come from the app's bot account, such as `orka[bot]`, and only that account's comments are Run Records.

The app's ID and private key are in `secrets.yaml` (ADR 0037). `orka sign-in github-app` puts them there. orka signs a short JSON Web Token with the key, finds the app's installation on the repo, and gets an installation token, which it makes again before the token expires. With no app in `secrets.yaml`, orka uses the person's token as before.

## Considered Options

- **A separate GitHub user for orka.** Rejected because it needs a second account and a seat, and its token can do all that the account can do.
- **The key in a file that `secrets.yaml` names.** Rejected because it gives a second private file to check.

## Consequences

The app asks only for issues (read and write) and metadata (read), on the repos where it is installed. Run Records that the person's account wrote stop counting when orka changes to the app. An agent that runs as the same system user can still read `secrets.yaml`, and so the app's key.
