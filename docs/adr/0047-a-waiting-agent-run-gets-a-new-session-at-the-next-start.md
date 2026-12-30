# A Waiting agent Run gets a new session at the next start

When orka stops, it closes the tab of each agent Run. A Running Run fails, as before. A Waiting agent Run stays open, with its Question. At the next start, orka opens a new session for the same Run ID, in the same Worktree. The prompt holds the normal Step prompt, the Run's Questions and their answers, and tells the agent to ask the open Question again.

orka does this only at start-up. If the tab of the new session closes while orka runs, the Run fails, so orka cannot start sessions again and again.

A person stops such a Run through the Source. If the Task is not In Progress at the next start, orka fails the Run and opens no tab. If the Worktree of the Run is gone, orka fails the Run too.

A Program Worker gets no prompt, so a Waiting program Run fails when orka stops, with a failure that says why.

This ADR says how orka does what the last sentence of ADR 0010 allows.

## Considered Options

- **Resume the Harness's own session, such as `claude --resume`.** Rejected because orka would have to keep a session ID for each Harness, and not every Harness can resume. A new session needs nothing new in the Run Record.
- **Fail a Waiting Run when orka stops, as before.** Rejected because the Run lost its work and its Question.
- **A command to fail a Waiting Run.** Rejected because closing the Task in the Source already says that a person does not want the work.

## Consequences

The new agent has no memory of the earlier session. It can do work again or make a different choice. The commits and the files in the Worktree reduce this.

Waiting agent Runs get their tabs at start-up before Ready Tasks start, and they count toward the maximum of agent Runs.
