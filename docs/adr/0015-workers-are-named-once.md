# Workers are named once, and Steps refer to them

The settings have one section of named Workers. Each agent Worker names its Harness and whether a person joins. Each Step refers to one Worker by name. A change to a Harness detail is then made in one place. The typed check must refuse a Step that names a Worker that does not exist.

## Considered Options

- **The Worker on each Step.** Rejected because the same details would repeat.
- **Named Workers that a Step can change.** Rejected because the final details of a Step would then be in two places.
