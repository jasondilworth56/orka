# A split Task becomes a Parent Task

An agent can find that a Task is too large for one pull request. The design prompt tells it to make smaller Tasks with `orka task create` and to report done. Inside a Run of a design Step, where `ORKA_RUN` is set, `orka task create` makes each new Task a child of the Task of the Run. The Task of the Run is then a Parent Task.

A Parent Task holds no work of its own, so it is not a Task. orka lists it no more, gives it no more Steps and writes no Task State to it. It does not become Not Done. The open Run of the parent ends with its own report as before.

A Run of any other Step makes a Task with no parent. A triage Run that splits a Task reports `--outcome split`, and the Task becomes Not Done with the reason split (ADR 0003). A review or build Run that files a follow-up Task must not hide its own Task, or the later Steps, such as pull request, would never run.

The link lives in the child:

- On GitHub, the new issue is a sub-issue of the issue of the Run's Task. The GitHub Source already treats an issue with sub-issues as not a Task.
- In a Markdown Source, the Task file of the child has a `parent: <task-id>` field. The Source lists no Task that another file names as its parent. A child file with another problem still hides its parent, so one bad edit does not start work on a split Task. Two files that name each other as parent are both a Task error, so a loop of parent fields does not hide both Tasks without a reason.

On GitHub, orka does not keep a parent issue for one more pass. The Source keeps a Task at work for one pass when it leaves the lists, so a short bad read does not look like a deletion. A parent does not leave the lists. orka reads it and drops it. If the Source kept it, the loop could start a build Run on the Task that an agent just split.

## Considered Options

- **A `--parent` flag on `orka task create`.** Rejected because the Task asks only for the Run's Task, and `ORKA_RUN` gives it. A flag can come when something needs it.
- **Move the split Task to Not Done with the reason "split".** Rejected because the Task says that it must not become Not Done, and a Task with children is already not a Task.
- **Link the new Tasks from a Run of every Step.** Rejected because a triage, review or build Run that files a Task would hide its own Task.
- **Put the text about a split in `design.md`.** Rejected because the text holds the real orka command, which only the prompt builder knows, and a prompt override would lose it.

## Consequences

If GitHub opens the issue but the sub-issue call fails, the command exits with an error that names the new Task. orka does not close the issue. A person can link it by hand.

The parent issue keeps its `orka:in progress` label, and nobody closes it when its children are done. This is the same as a parent that a person makes. A Markdown parent file keeps its state in the same way.

GitHub allows 100 sub-issues for each parent.
