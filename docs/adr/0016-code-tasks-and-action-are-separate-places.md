# Code, Tasks and action are separate places

Where the code lives, where the Tasks live and where the work happens are three separate concerns. OneDev tried to be all three, with its repos, its issues and its AI users, and that did not work well. orka keeps them apart: the Source holds the Tasks, and Workers do the work. A Source adapter has no knowledge of where the code is, and a Worker adapter has no knowledge of where the Tasks are.

## Consequences

OneDev AI users are likely to stop being Workers. OneDev can still be a Source.
