# orka merges pull requests in a Merge Queue

A merge Step with an agent costs tokens each time, but nearly all of the work is to wait for CI and then merge. So orka has a Merge Queue, a Worker kind that orka runs itself. A Run of a Step whose Worker is the Merge Queue is a place in the queue. orka starts no process for it.

The loop takes the queued Runs one at a time, by the Priority of the Task and then by start time. For each pull request, orka updates the branch through the GitHub API when it is behind, waits for the checks and merges. Each merge moves the Base Branch, and so puts the other ready pull requests behind it. If orka merged them all at the same time, each one would update its branch and run CI again after each merge, and they would race. One at a time, each pull request is updated once, after the merge before it. GitHub has its own merge queue, but not for the repos of a personal account.

If a pull request has conflicts, orka merges the Base Branch into a Worktree of the Task Branch, and starts Claude Code with no tab to resolve them. One Run does this once. orka checks the agent's work and pushes it.

This changes three earlier decisions for the merge Step only:

- orka itself reaches the code host, as the Worker of the merge Step. The Source still knows nothing of the code (ADR 0016, ADR 0042).
- The update of the branch and the fix of a conflict add a merge commit to the Task Branch. They do not rebase it (ADR 0026). The GitHub API updates a branch only with a merge commit, and a merge keeps the commits that reviewers saw.
- A conflict at the merge goes to an agent inside the merge Run, not to the rebase Step (ADR 0028). The Run then goes on to merge, with no extra Run and no wait for the loop.

## Considered Options

- **The merge Step Kind with an agent Worker.** Rejected because it uses tokens to wait and to call the API.
- **A command, `orka merge`, that a Program Worker runs for each pull request.** Rejected because two such Runs merge at the same time and race, as above.
- **GitHub's merge queue.** Rejected because it is not available for the repos of a personal account.
- **A conflict goes to the rebase Step.** Rejected because the merge Run would end, and a second merge Run would wait for CI again.

## Consequences

A Merge Queue Run has no process. It does not count against `max_agent_runs` or the maximum of program Runs, and a drain does not wait for it. After a restart, orka puts each open Merge Queue Run back in the queue. The Merge Queue works only with a GitHub Source.

The GitHub App needs Pull requests (read and write), Contents (read and write) and Checks (read), in addition to Issues and Metadata (ADR 0045). A person must accept these permissions on each installation.
