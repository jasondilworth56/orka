package main

import (
	"runtime/debug"
)

// buildVersion returns the module version that the Go tool recorded, such as v0.1.0 for go install @v0.1.0.
// A build from a checkout records a pseudo-version, such as v0.0.0-20270102105323-d436f6ecb8c6, or "(devel)" outside git.
func buildVersion() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "(unknown)"
	}
	return info.Main.Version
}
