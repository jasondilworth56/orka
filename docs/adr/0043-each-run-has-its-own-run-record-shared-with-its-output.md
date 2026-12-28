# Each Run has its own Run Record, shared with its output

GitHub and OneDev cannot write a comment only if nobody changed it since it was read. So two writers on one shared record can erase each other's work. Each Run therefore has its own Run Record, as its own comment. The loop makes the comment when it starts the Run. After that, the Run's own commands, `orka report` and the Question commands, write it. The loop writes it again only to stop the Run. The Run's output, such as a design or review findings, goes in the same comment, with the data hidden under it.

The one clash left is a Run that reports while the loop stops it. Later, the owner of a Run can go in the Run's own comment (ADR 0006).

## Considered Options

- **One Run Record for each Task, read again before each write.** Rejected because a clash stays possible on every write.
- **Add entries, never edit.** Rejected because each Task would get many comments, and a summary that someone edits would bring the clash back.

## Consequences

A Task gets one comment for each Run, about 9 to 15 for a typical Task. Each new comment notifies people who watch the issue. In a Markdown Source, each Run has its own file in `.tasks/.runs/<task-id>/`.
