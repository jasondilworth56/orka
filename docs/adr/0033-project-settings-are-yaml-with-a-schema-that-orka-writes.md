# Project Settings are YAML, with a schema that orka writes

The Project Settings file is YAML. orka writes a JSON Schema for each project into the orka Folder, as `.orka/schema.json`. orka does not change `.gitignore`. Each person chooses whether git ignores the schema. The settings file points at the schema in its first line, so an editor such as Zed gives autocomplete, errors and hover help while a person types. The schema holds the fixed lists from orka, such as Step Kinds and Harnesses. It also holds the lists from this project and this machine, such as the Worker names, the Step names and the models in the model cache. orka writes the schema again when it starts, and later when it sees the settings change. orka's start-up check catches every error that the schema cannot, such as a Step that needs itself.

## Considered Options

- **CUE.** Rejected for now. Its types are stronger, but its language server gives no autocomplete in Zed yet.
- **Nickel, with orka in Rust.** Rejected. Its Zed extension is old and may not start its language server, and orka is in Go (ADR 0032).
- **TypeScript.** Rejected, because orka is not a JavaScript project.

## Consequences

The schema is only as fresh as the last time orka wrote it. orka will later watch the orka Folder and reload the settings while it runs.
