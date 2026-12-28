# The loop checks the Source at a fixed interval

Each pass of the loop starts after a fixed interval. orka has a default, and the Project Settings can change it. This works the same for every Source, and needs no address that the internet can reach.

## Considered Options

- **A fixed interval plus a local nudge** from `orka report`. Deferred until a long interval is a problem.
- **Webhooks from the Source.** Deferred. A laptop has no address that the internet can reach, and a Markdown Source cannot push.

## Consequences

A change waits up to one interval before orka sees it, and each pass makes calls to the Source when nothing changed. A design based on events can come later.
