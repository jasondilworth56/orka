# Set up a GitHub App for orka

orka can write to GitHub as its own GitHub App, in place of your own account. Its Run Record comments, labels and closes then come from the app, such as `orka[bot]`. With no app, orka uses your own token from `GITHUB_TOKEN`, `GH_TOKEN` or `gh auth token`. ADR 0045 gives the reasons.

## Make the app

1. On GitHub, open **Settings**, then **Developer settings**, then **GitHub Apps**, then **New GitHub App**. For an organisation, open the organisation's settings.
2. Give the app a name, such as `orka`. Its bot account takes this name, such as `orka[bot]`.
3. Give any homepage URL, such as the repo of your project.
4. Clear **Webhook: Active**. orka reads GitHub at an interval, and it needs no webhook.
5. Under **Repository permissions**, set these permissions. Give no other permissions.
   - **Issues**: **Read and write**. orka writes its Run Records, labels and closes.
   - **Pull requests**: **Read and write**. The merge queue reads a pull request, updates its branch and merges it.
   - **Contents**: **Read and write**. GitHub needs it for the merge.
   - **Checks**: **Read-only**. The merge queue reads the checks of a pull request.
   - **Metadata**: **Read-only**. This is the default.
6. Under **Where can this GitHub App be installed?**, select **Only on this account**.
7. Select **Create GitHub App**.
8. Write down the **App ID** at the top of the app's page.
9. Under **Private keys**, select **Generate a private key**. Your browser downloads a `.pem` file.

## Install the app

1. On the app's page, select **Install App**.
2. Select your account or organisation.
3. Select **Only select repositories**, and select each repo where orka works.
4. Select **Install**.

## Give the app to orka

Run this command with the App ID and the key file:

```sh
orka sign-in github-app --id 123456 --private-key ~/Downloads/orka.2026-12-29.private-key.pem
```

orka keeps the App ID and a copy of the key in `secrets.yaml` in the User Settings folder, `~/.config/orka` or `$ORKA_HOME`. Only you can read that file. It is not in the repo. orka warns you if git can see it. After the command, delete the downloaded key file.

If you installed the app before it asked for **Pull requests**, **Contents** and **Checks**, add them on the app's page. Then accept the new permissions on each installation. Until you do, each merge queue Run fails with a permission error.

## Change from your own account to the app

orka counts only the app's comments as Run Records. The Run Records that your account wrote stop counting. Change to the app when no Run is open.

To use your own token again, run `orka sign-out github-app`.

## What the app does not change

- Agents still use your own GitHub sign-in to push branches and open pull requests.
- When the merge queue pushes the fix of a conflict, git uses your own sign-in.
- An agent that runs as your system user can read `secrets.yaml`, and so the app's key.
