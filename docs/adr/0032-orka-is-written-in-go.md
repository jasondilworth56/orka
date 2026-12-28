# orka is written in Go

orka is written in Go. Its work is mostly many things at once: the loop, the Runs, the TUI and timers. Goroutines and channels make that simple. Go also builds fast into one file, and Gaffer is in Go.

## Considered Options

- **Rust**, which many of Jason's other projects use. Rejected for orka, because async Rust adds rules and friction for work that mostly waits on other programs.
- **TypeScript.** Rejected without discussion: orka is not a JavaScript project.
