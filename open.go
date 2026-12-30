package main

import (
	"fmt"
	"os/exec"
	"runtime"
	"strings"
)

// openAddress gives an address to the system opener, which starts a browser or an editor.
// The address is one argument and no shell reads it. The opener's output is kept, so it does not write over the board.
func openAddress(address string) error {
	var opener string
	switch runtime.GOOS {
	case "darwin":
		opener = "open"
	case "linux":
		opener = "xdg-open"
	default:
		return fmt.Errorf("orka cannot open addresses on %s", runtime.GOOS)
	}
	output, err := exec.Command(opener, address).CombinedOutput() //nolint:gosec // The opener is one of two fixed names, and the board checks the address first.
	if err != nil {
		if detail := strings.TrimSpace(string(output)); detail != "" {
			return fmt.Errorf("%s: %w: %s", opener, err, detail)
		}
		return fmt.Errorf("%s: %w", opener, err)
	}
	return nil
}
