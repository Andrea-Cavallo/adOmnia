package adomniacli

import (
	"fmt"
	"os"
	"runtime"
	"testing"
)

// TestMain keeps the tests off a running adOmnia app on this machine: without it stress_run would
// follow its default and start the tests' load runs in the developer's Performance Lab. The user
// configuration folder moves too, because appCall finds the app through a file in it.
func TestMain(m *testing.M) {
	os.Exit(runIsolated(m))
}

func runIsolated(m *testing.M) int {
	folder, err := os.MkdirTemp("", "adomnia-cli-test-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer func() { _ = os.RemoveAll(folder) }() // best effort: a temporary folder
	names := []string{"APPDATA", "XDG_CONFIG_HOME"}
	if runtime.GOOS == "darwin" {
		names = []string{"HOME"}
	}
	for _, name := range names {
		if err := os.Setenv(name, folder); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
	}
	appOpen = func() bool { return false }
	return m.Run()
}
