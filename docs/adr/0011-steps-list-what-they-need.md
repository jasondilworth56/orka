# Steps list what they need, like GitHub Actions jobs

In the project settings, each Step lists the Steps that it needs. A Step starts when all the Steps that it needs are Done. Branches and joins come from this with no extra words. A loop uses a second idea: an outcome of a Run can send the Task back to an earlier Step.

## Considered Options

- **Each Step lists what comes next for each outcome**, like a flowchart. Rejected because a join needs an extra "waits for all of" idea.
- **The settings are a small program** that returns the Steps to start. Rejected because a list is easier to read, and a program can make a flow that never ends.
