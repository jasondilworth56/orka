package tui

// KeyHelp is a line of the help view, with its fields open to the tests of package tui_test.
type KeyHelp struct {
	Keys  []string
	Label string
	Does  string
}

// BoardKeys gives the lines of the help view.
func BoardKeys() []KeyHelp {
	lines := make([]KeyHelp, 0, len(boardKeys))
	for _, entry := range boardKeys {
		lines = append(lines, KeyHelp{Keys: entry.keys, Label: entry.label, Does: entry.does})
	}
	return lines
}
