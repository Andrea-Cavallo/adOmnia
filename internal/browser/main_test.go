package browser

import (
	"fmt"
	"net"
	"os"
	"strings"
	"testing"
	"time"
)

// fakeBrowserEnv makes the test binary behave as a Chromium browser: it serves the
// fake CDP endpoint on the --remote-debugging-port it is launched with, so the
// launch/connect/stop paths run for real without any browser installed.
const fakeBrowserEnv = "ADOMNIA_FAKE_BROWSER"

func TestMain(m *testing.M) {
	if os.Getenv(fakeBrowserEnv) == "1" {
		os.Exit(runFakeBrowser(os.Args[1:]))
	}
	os.Exit(m.Run())
}

func runFakeBrowser(args []string) int {
	port := ""
	for _, arg := range args {
		if value, ok := strings.CutPrefix(arg, "--remote-debugging-port="); ok {
			port = value
		}
	}
	if port == "" {
		fmt.Fprintln(os.Stderr, "fake browser: no --remote-debugging-port")
		return 2
	}
	ln, err := net.Listen("tcp", "127.0.0.1:"+port)
	if err != nil {
		fmt.Fprintln(os.Stderr, "fake browser:", err)
		return 1
	}
	newFakeCDP().serve(ln)
	time.Sleep(2 * time.Minute) // killed by StopBrowser long before this
	return 0
}

// withoutBrowser makes findBrowserExecutable come back empty on every OS.
func withoutBrowser(t *testing.T) {
	t.Helper()
	empty := t.TempDir()
	t.Setenv("LOCALAPPDATA", empty)
	t.Setenv("ProgramFiles", empty)
	t.Setenv("ProgramFiles(x86)", empty)
}
