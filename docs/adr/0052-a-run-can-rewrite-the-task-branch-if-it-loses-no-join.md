# A Run can rewrite the Task Branch if it loses no join

This ADR changes ADR 0044 (writing Runs commit on a Run Branch, and orka joins it). ADR 0044 says that orka rebases the commits of the Run onto the Task Branch. A Run Branch that rewrote the Task Branch does not join by a rebase.

A review finding can ask for a different commit history, such as smaller commits. A build agent then splits or squashes commits that are already on the Task Branch. Its Run Branch no longer holds its Start Commit, which is the Task Branch tip at the time orka made the Run Branch. A rebase would replay the rewritten commits on top of the commits that they replace, and it would get a conflict on each pass. This stopped Task 109.

orka gets the Start Commit from the oldest entry of the reflog of the Run Branch. A Run Branch that holds its Start Commit joins by a rebase, as before. A Run Branch that does not hold it is a rewrite. orka replaces the Task Branch with a rewrite only if the rewrite holds each later join. A later join is a commit that came on the Task Branch after the Run started, from a parallel Run. A cherry-picked commit counts as held. orka then pushes the Task Branch with a lease.

If a rewrite loses a later join, `orka report` refuses a report that joins, and names the commits. The agent can cherry-pick them and report again. The loop checks the same before the join. If the rewrite still loses a later join, the Task waits with the Waiting Label `cannot join` (ADR 0051), and the Event names the commits.

## Considered Options

- **Never rewrite.** Rejected because a reviewer could then never get smaller commits.
- **A rewrite Step.** Rejected because a person rejected a special Step for this. The build agent must be able to follow the reviewer.
- **Always accept a rewrite.** Rejected because it can drop the work of a parallel Run.

## Consequences

If git has no Start Commit for a Run Branch, orka joins it by a rebase, as before. This happens when `core.logAllRefUpdates` is off, or when git expired the oldest reflog entries. The `cannot join` label stays as the fallback.

orka cannot tell a rewrite that drops the work of its own Task on purpose from one that drops it by mistake. The review Step after the build sees the result.
