# A Running agent Run that orka stops starts again

This ADR replaces the sentence "A Running Run fails, as before" in ADR 0047 (a waiting agent Run gets a new session).

When orka stops, a Running agent Run fails, with the Failure "orka stopped while the Run was running". Its Task stays In Progress. At the next start, orka starts a new Run of the same Step for that Task, in a new Worktree. The failed Run counts for nothing, so its Step has no Run that counts.

A Run that failed for another reason still makes its Task Not Done, as before.

This ADR covers agent Runs only. A Running program Run still makes its Task Not Done, because no decision yet says how a program starts again.

## Considered Options

- **A new session in the old Worktree.** Rejected because nobody knows the state of that Worktree after a stop. A rebase that stopped halfway leaves a half-done merge, and the new session would have to find it and judge it.
- **Fail the Run and leave the Task Not Done, as before.** Rejected because a person must reopen the Task, and the Task starts again at its first Step. The Steps that were Done run again with no need.

## Consequences

The new Run has no memory of the stopped Run. Its commits stay on the Run Branch of the stopped Run and do not join the Task Branch. The prompt of the new Run tells the agent how to read earlier Runs, so the agent can read the Run Record of the stopped Run.

A stopped rebase Run starts again in the same way. orka rebases a Task Branch before the Steps that are still to start, so the conflict comes back and the rebase Step starts again.

Each stop of orka costs one new Run for each agent Run that was Running. The Run Records keep the stopped Runs as Failed, with the reason, so the history stays true.
