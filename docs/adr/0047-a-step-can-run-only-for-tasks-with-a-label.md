# A Step can run only for Tasks with a label

A Step can name one Task Label in the settings, with `only_with_label: orka:triage`. orka starts the Step only for a Task that has the label. For any other Task, orka skips the Step. It writes a Run Record with the Run State Done and the Outcome `skipped`, and the Steps that need the Step start as usual.

A GitHub Source gives each Task the labels of its issue. A Markdown Source gives each Task the `labels:` list in its front matter. orka compares labels in any letter case, as GitHub does.

orka reads the labels only when the Step would start. The Run Record of a skipped Step fixes the decision. If a person adds the label later, the Step does not run. A "back to" rule makes a new time through the Steps, so orka reads the labels again for each Step that it sends the Task back to.

Only orka writes the Outcome `skipped`. The settings check refuses a Step that lists it, and `orka report` refuses it because no Step lists it. A skipped Run always lets the Steps that need its Step start.

The settings check refuses a label that orka cannot read: an empty label, a label with a space at the start or end, a label longer than 50 characters, and a label with a control character. It also refuses the labels that the GitHub Source writes itself, and a label on a rebase or an unblock Step, because a conflict or a maximum starts those Steps and not the flow.

## Considered Options

- **A skipped Step that is Done with no Run Record.** Rejected. The Run Record is what tells the next pass that the Step is settled, and what a later Run reads as an earlier Run. With no record, a label that a person adds later would start the Step after the Steps that need it. The cost of the record is one more comment on the issue for each skipped Step.
- **A list of labels, or a rule such as "has" and "has not".** Rejected for now. One label does what the first need asks. A list or a rule can come when a real need shows.
- **Read the label again at each pass.** Rejected. A Step could then start in the middle of a flow, after its later Steps ran.

## Consequences

Anyone who can label an issue can make a Step skip. On GitHub, that includes a person with only the triage role, who cannot write code. Put a label condition only on a Step that is safe to leave out, such as triage. Do not put one on a review.

An old settings file has no `only_with_label`, so each Step runs as before.

A later ADR can share the label reader with the choice of Worker from a HITL or AFK label.
