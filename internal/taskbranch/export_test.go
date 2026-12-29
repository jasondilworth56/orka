package taskbranch

import (
	"testing"
	"time"
)

// SetPushLimit shortens the time limit of Push for one test.
func SetPushLimit(t *testing.T, limit time.Duration) {
	t.Helper()
	before := pushLimit
	pushLimit = limit
	t.Cleanup(func() { pushLimit = before })
}
