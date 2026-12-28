# Questions are asked in the Worker's own place, and recorded by orka

A Worker asks a person a Question where it works now, such as a `pi-ask` card in a Rex tab or a comment on a OneDev issue. Before it asks, the agent records the Question and its options in the Run Record with a typed command, which sets the Run to Waiting. After the person answers, the agent records the answer with a typed command, which sets the Run to Running again. orka then knows each Question and each answer, and what each Run waits for. If the Worker's place is lost, such as a closed Rex tab, orka can start a new session for the same Run and ask the Question again.

## Considered Options

- **Only mark the Run as Waiting.** Rejected because orka would not know the Question, and a closed tab would lose it.
- **Questions through orka.** Rejected because orka would need its own question screen, which repeats `pi-ask`. Many Questions from many Runs at once would also crowd one screen.
- **Questions as comments in the Source.** Rejected because people would answer in a web page, and a Markdown Source has no comments.

## Consequences

People answer in a different place for each kind of Worker. Every agent must know both commands, through a skill or a prompt.
