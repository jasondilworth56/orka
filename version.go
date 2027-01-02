package main

import (
	"runtime/debug"
)

// buildVersion returns the module version that the Go tool recorded, such as v0.1.0 for go install @v0.1.0.
// A build from a checkout records "(devel)".
func buildVersion() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "(unknown)"
	}
	return info.Main.Version
}
