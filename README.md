# orka

orka reads Tasks from a Source and gives each Step of each Task to a Worker. A Worker can be an agent, a person, an agent and a person together, or a shell command. One copy of orka runs in one project folder.

## What orka can do

- Read Tasks from GitHub issues or from Markdown files in a `.tasks` folder.
- Run the Steps that you choose for each Task: triage, design, build, review, docs, pull-request, merge, rebase and unblock.
- Keep the code of each Task on its own Task Branch, and run each Run in its own Worktree.
- Run agents in Claude Code, Pi or OpenCode.
- Let an agent ask a person a Question, and let a person end a Run by hand.
- Take the Priority and the Task Mode from the Source, such as the GitHub labels `priority: high`, `HITL` and `AFK`.
- Merge the pull requests of Tasks one at a time, in a merge queue.
- Choose a model for each agent Run through OpenRouter. This is optional.
- Show a board in the terminal. With `--plain`, it prints one line for each Event.

## Requirements

- Go, at the version in `go.mod`. It is needed only to install orka.
- git, and a git repo for your project.
- For agent Steps: Rex running, and at least one Harness program on your `PATH`: `claude`, `pi` or `opencode`. orka checks both when it starts. If you have no Rex, give each Step to a person or to a shell command.
- For a GitHub Source: a token from `gh auth login`, or from `GITHUB_TOKEN` or `GH_TOKEN`. You can also use a [GitHub App](docs/github-app.md).

## Install

```sh
go install github.com/jasondilworth56/orka@latest
orka --version
```

## Set up a project

1. Go to the project folder. It can be a new repo or an existing one.

   ```sh
   cd my-project
   ```

2. Run `orka init`. It needs a terminal, because it asks questions:

   - where the Tasks live. If `git remote origin` is a GitHub repo, orka offers its issues. If not, the Source is the `.tasks` folder.
   - the Base Branch. Each Task Branch starts from it.
   - the Steps that each Task goes through.
   - who does each Step: an agent, an agent and a person, a person, or a shell command.
   - the Harness, if more than one is installed.

   `orka init` writes `.orka/settings.yaml` and `.orka/schema.json`. With a Markdown Source, it also makes the `.tasks` folder. It does not change a `.orka/settings.yaml` that exists.

3. Tell git to ignore the files that orka keeps for one machine. If git tracks any of them, orka refuses to start.

   ```gitignore
   /.orka/lock
   /.orka/pids
   /.orka/logs/
   /.orka/run-prompts/
   /.orka/locks/
   /.orka/worktrees/
   ```

4. Commit `.orka/settings.yaml` and `.orka/schema.json`, so that everyone who uses the project has the same Steps.

5. Add a Task.
   - **GitHub Source:** open an issue. A new issue is a Ready Task. Add the labels `priority: high|medium|low`, `HITL` or `AFK` if you want them.
   - **Markdown Source:** make a file such as `.tasks/add-a-login-page.md`. The file name is the Task ID. Use lower-case letters, digits and hyphens.

     ```markdown
     ---
     title: Add a login page
     ---
     Add a login page with an email and a password. Show an error if the sign-in fails.
     ```

     The front matter can also have `priority: high|medium|low`, `mode: hitl|afk` and `labels:`. To make a Task from the command line, run `orka task create --title "Add a login page"`.

6. Start orka in the project folder.

   ```sh
   orka
   ```

   If a Source needs a sign-in, orka tells you which one when it refuses to start.

## A first Run

On the board, orka finds the Task and gives it to the Worker of the first Step. That is a Run.

- **An agent Run.** orka starts the Harness in a Rex tab. The agent does the work in a Worktree and ends the Run with `orka report`. orka puts its commits on the Task Branch.
- **A human Run.** orka starts nothing and shows that the Task waits for a person. Do the work, then end the Run:

  ```sh
  orka waiting
  orka report --run add-a-login-page/build-1 --outcome done --summary "Added the page."
  ```

  A Run ID is the Task ID, the Step name and a number.
- **A program Run.** orka runs the shell command. The first time, orka shows the command and asks you to allow it.

When a Run ends, orka starts the next Step of the Task. When the last Step is done, the Task is Done. To stop orka, press Ctrl-C.

## Commands

| Command | What it does |
|---|---|
| `orka` | Starts orka in the current project folder. `--plain` prints one line for each Event in place of the board. |
| `orka init` | Asks questions and writes `.orka/settings.yaml`. |
| `orka task create --title <title> [--body <text>]` | Makes a Task in the Source. |
| `orka waiting` | Lists the human Runs that wait for a person. |
| `orka report --run <id> --outcome done\|failed [--summary <text>] [--link <url>]` | Ends a Run. A Worker can leave out `--run`. |
| `orka runs [--run <id>]` | Prints the earlier Runs of a Task, with their Outcomes and summaries. |
| `orka question ask\|answer` | Asks a person a Question from a Run, or records the answer. |
| `orka sign-in openrouter [--no-browser]` | Signs in to OpenRouter and turns Routing on. |
| `orka sign-in github-app --id <app ID> --private-key <file>` | Gives orka a [GitHub App](docs/github-app.md) to write to GitHub. |
| `orka sign-out openrouter\|github-app` | Removes the key of a service. |
| `orka --version` | Prints the version of orka. |

## Settings

The Project Settings are in `.orka/settings.yaml`. This example gives the build Step to an agent with a person, and the review Step to a person:

```yaml
# yaml-language-server: $schema=schema.json
version: 1
source:
  kind: github
workers:
  claude:
    kind: agent
    harness: claude-code
    person: true
  reviewer:
    kind: human
steps:
  - name: build
    kind: build
    worker: claude
  - name: review
    worker: reviewer
    needs: [build]
```

- The first line points your editor at `.orka/schema.json`, which orka writes. Your editor can then check the file and help you fill it in.
- To change the prompt of a Step Kind, put a file such as `.orka/prompts/build.md` in the project.
- User Settings, such as your OpenRouter key, are in `~/.config/orka`. Set `ORKA_HOME` to an absolute path to use another folder.

## More

- [Set up a GitHub App](docs/github-app.md)
- [Merge pull requests with the merge queue](docs/merge-queue.md)
- [`CONTEXT.md`](CONTEXT.md) names every part of orka.
- [`docs/adr/`](docs/adr/) gives the reasons for each design decision.

To work on orka itself, read [`AGENTS.md`](AGENTS.md) and run `make check` before you push.
