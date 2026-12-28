# A loop at its maximum waits for an unblock Run

When a "back to" rule reaches its maximum, orka starts no new Run of the loop. The Task stays In Progress and waits for a Run of the unblock Step Kind. The Project Settings name the Worker for it, so it can be a person or an agent that has the job of clearing the block. The unblock Run ends with one of these Outcomes: allow more rounds, Not Done, or change the Task and go on. An agent that cannot clear the block can ask a person a Question.

## Considered Options

- **The Task becomes Not Done.** Rejected because a Task that was nearly done would be lost from the board.
- **Each rule says what happens.** Rejected because it adds a setting to every rule that loops.
