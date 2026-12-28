# State Mapping lives in the adapter, unless the Source's states are custom

Some Sources have fixed states, such as GitHub issues, a Markdown file and Gaffer. Their adapter maps those states to Task States in code, and the settings say nothing about states. Other Sources have custom states, such as OneDev, where each server defines its own. For those, the project settings give the State Mapping.

## Considered Options

- **Always in the settings.** Rejected because every GitHub project would repeat the same lines, and a person could get them wrong.
- **Always in the adapter, with fixed state names on the server.** Rejected because orka would have to change the states of a server that it might not own.

## Consequences

The settings for a custom-state Source must be checked against that Source. Typed settings help here: a wrong or missing state shows as an error before the loop starts.
