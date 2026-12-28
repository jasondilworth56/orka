# The TUI uses Bubble Tea

The orka screen uses Bubble Tea, with Bubbles, Lip Gloss and Huh from the same group of libraries. Bubble Tea turns each input into a message, and the loop's Events (ADR 0005) become messages in the same way. It is the most used Go TUI framework, with the most ready parts.

## Considered Options

- **tview.** Rejected because custom drawing is harder, and updates from other goroutines are easy to get wrong.
- **gocui.** Rejected because it has few ready parts and little recent activity.
