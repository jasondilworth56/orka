# The Source adapter stores data, and orka owns the format

A Source adapter does not understand Runs. It reads and writes Run Records, and orka decides what a Run Record holds. Each adapter only knows where to put a Run Record, such as a comment on an issue, or a section in a file next to a Markdown Tasks file. This keeps each adapter small, and makes Runs look the same in every Source. ADR 0043 says that each Run has its own Run Record.

## Considered Options

- **The adapter understands Runs.** Rejected for now. Each adapter would have more to build, and no planned Source has real Run records. A Gaffer adapter might want them later, and that would change every adapter.

## Consequences

The jobs of a Source adapter are: list Tasks, create a Task, set a Task State, add a comment, and read and write Run Records. Claiming a Run comes later.
