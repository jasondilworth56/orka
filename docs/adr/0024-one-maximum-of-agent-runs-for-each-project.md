# One maximum of agent Runs for each project

With branches, a few Ready Tasks can mean many agents at once, with many Rex tabs, rate limits and a large bill. So each project has one maximum number of agent Runs at the same time, with a default in orka. Human Runs do not count, because a waiting person costs nothing.

## Considered Options

- **A maximum for each Worker.** Deferred. It fits rate limits better, but it adds a setting to every Worker.
- **A maximum in the User Settings, across all projects.** Deferred. It fits shared accounts better, but copies of orka would have to share a count.

Either option can come later.
