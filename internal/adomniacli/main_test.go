package adomniacli

import (
	"os"
	"testing"
)

// TestMain keeps the tests off a running adOmnia app on this machine: without it stress_run would
// follow its default and start the tests' load runs in the developer's Performance Lab.
func TestMain(m *testing.M) {
	appOpen = func() bool { return false }
	os.Exit(m.Run())
}
