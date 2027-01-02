package process

import (
	"context"
	"errors"
	"runtime"
	"strings"
	"testing"
	"time"
)

func shellQuery(t *testing.T, timeout time.Duration) Query {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the commands are shell scripts")
	}
	return Query{Binary: "/bin/sh", Directory: t.TempDir(), Environment: []string{"WHO=query"}, Timeout: timeout}
}

func TestQueryReturnsBothOutputsOrTheErrorOfTheTool(t *testing.T) {
	query := shellQuery(t, 10*time.Second)
	stdout, stderr, err := query.Run(t.Context(), "-c", `echo "$WHO"; echo note >&2`)
	if err != nil || stdout != "query\n" || stderr != "note\n" {
		t.Errorf("run = %q, %q, %v", stdout, stderr, err)
	}
	if _, _, err := query.Run(t.Context(), "-c", `printf '\033[31merror\033[0m: no such crate\n' >&2; exit 101`); err == nil || err.Error() != "error: no such crate" {
		t.Errorf("failure = %v", err)
	}
	if _, _, err := query.Run(t.Context(), "-c", "exit 3"); err == nil || !strings.Contains(err.Error(), "exit status 3") {
		t.Errorf("silent failure = %v", err)
	}
}

func TestQueryStopsTheWholeTree(t *testing.T) {
	started := time.Now()
	_, _, err := shellQuery(t, 200*time.Millisecond).Run(t.Context(), "-c", "sleep 30 & wait")
	if !errors.Is(err, context.DeadlineExceeded) || time.Since(started) > 10*time.Second {
		t.Errorf("timeout = %v after %s", err, time.Since(started))
	}
}
