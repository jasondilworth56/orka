// Package prompt builds the prompt that an agent gets for one Run.
package prompt

import "slices"

// Kinds are the Step Kinds that have a default prompt in this orka.
var Kinds = []string{"triage", "design", "build", "review", "docs", "pull-request", "merge", "unblock", "rebase"}

// Triage is the Step Kind of the Step that each new Task starts with, if the project has one.
const Triage = "triage"

// Design is the Step Kind of the Step that writes a design for a Task, and that can split a Task that is too large.
const Design = "design"

// Rebase is the Step Kind of the Step that resolves a conflict between a Task Branch and the Base Branch.
const Rebase = "rebase"

// PullRequest is the Step Kind of the Step that opens the pull request of a Task.
const PullRequest = "pull-request"

// Unblock is the Step Kind of the Step that orka starts when a "back to" rule reaches its maximum.
const Unblock = "unblock"

// IsKind reports whether kind is a Step Kind that orka knows.
func IsKind(kind string) bool {
	return slices.Contains(Kinds, kind)
}
