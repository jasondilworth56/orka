# orka: rules for agents

orka reads Tasks from a Source and gives each Step of each Task to a Worker. The design is done. Build what the ADRs say.

## Before you change anything

1. Read `CONTEXT.md`. Use its words in code, comments, tests and commits. If a thing has no name there, propose a name before you use it.
2. Read the ADRs in `docs/adr/` for the part that you change. If your change goes against an ADR, stop and ask.
3. To add an ADR, list `docs/adr/` and take the next free number.

## Rules

Jason's global rules apply. On his machines they are in `~/.claude/CLAUDE.md`. These rules matter most in this repo:

- Write prose in Simplified Technical English, with British spelling.
- Give variables descriptive names. `varnamelen` checks this.
- Name each test as a sentence that says the expected outcome. Test one behaviour in each test.
- Prefer integration tests through real seams to mocks of orka's own code.
- Ask before you add a dependency. Use the standard library first.
- Write a comment only when the code cannot show the reason.
- Write commit messages in the conventional style, `type(scope): subject`, with no `Co-Authored-By` lines.

## Commands

| Command | What it does |
|---|---|
| `make lint` | Checks `gofmt`, runs `go vet` and runs `golangci-lint`. |
| `make vuln` | Runs `govulncheck`. |
| `make test` | Runs `go test ./...`. |
| `make build` | Runs `go build ./...`. |
| `make check` | Runs all of the above. |

Run `make check` before every push. CI runs the same steps.
