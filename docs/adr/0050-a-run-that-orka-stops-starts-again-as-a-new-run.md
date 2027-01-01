# A Run that orka stops starts again as a new Run

This ADR changes ADR 0047 (a Waiting agent Run gets a new session at the next start). ADR 0047 says "A Running Run fails, as before". A Running Run no longer fails as before.

When orka stops, each Running Run fails with the field `orka_stopped` set to true. The same is true for a Run that never started, and for a Waiting program Run. The Failure text still says why, such as "orka stopped while the Run was running".

A Run with `orka_stopped` does not count. Its Step has no Run that counts, so its Task stays In Progress. At the next start, orka starts a new Run of the same Step, with a new Run Branch and a new Worktree. A rebase Run and an unblock Run start again in the same way.

A Run that failed for another reason still makes its Task Not Done. That includes a stale Run, a Run that reached the alone-time limit, and a Run that orka could not start. A Waiting agent Run still gets a new session, as ADR 0047 says. A human Run and a Merge Queue Run stay open, as before.

A Run that never started no longer sends its Task back to Ready. The Task stays In Progress, so it does not start again at its first Step.

## Considered Options

- **A new session in the old Worktree.** Rejected because nobody knows the state of that Worktree after a stop. A rebase that stopped halfway leaves a half-done merge, and the new session would have to find it and judge it.
- **Match the Failure text, with no new field.** Rejected because an agent can write the same text in the Source, and then its Run would not count. The tab capture also adds text to the Failure.
- **Keep "back to Ready" for a Run that never started.** Rejected because the Task then starts again at its first Step, which is the fault of Task 127.
- **Only agent Runs.** Rejected because one rule for each Run that orka stops is simpler, and a Running program Run cost a person the same reopen.
- **Fail the Run and leave the Task Not Done, as before.** Rejected because a person must reopen the Task, and the Steps that were Done run again with no need.

## Consequences

The Run Record format goes to version 3 (ADR 0041), because an older orka refuses the new field. orka still reads versions 1 and 2, where no Run is marked. A Run Record with `orka_stopped` on a Run that is not Failed is refused.

The new Run has no memory of the stopped Run. Its commits stay on the Run Branch of the stopped Run and do not join the Task Branch. The prompt of the new Run tells the agent how to read earlier Runs, so the agent can read the Run Record of the stopped Run.

A Run that orka stopped does not hide the Run that sent the Task back. The new Run of the Step still gets its Outcome and summary.

A program command can run twice. There is no maximum of new Runs, because each stop needs a crash or a person.

The Run Records of Tasks that are already Not Done do not change. A person still reopens those by hand.
