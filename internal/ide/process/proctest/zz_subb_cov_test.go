package proctest

import (
	"os"
	"strings"
	"testing"
)

func TestSubbAliveExistsShellEcho(t *testing.T) {
	if !Alive(os.Getpid()) {
		t.Fatal("current test process must be alive")
	}
	if Alive(999999999) {
		t.Fatal("huge pid must not be alive")
	}
	if Exists("Z:\\definitely-missing-binary-sub-999.exe") {
		t.Fatal("missing executable must not exist")
	}
	echo := ShellEcho("MARKER")
	if !strings.Contains(echo, "MARKER") || !strings.HasPrefix(echo, "echo ") {
		t.Fatalf("ShellEcho = %q", echo)
	}
}
