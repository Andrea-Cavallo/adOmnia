package lint

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func script(t *testing.T, body string) Command {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake command is a shell script")
	}
	path := write(t, t.TempDir(), "tool", "#!/bin/sh\n"+body+"\n")
	if err := os.Chmod(path, 0o700); err != nil {
		t.Fatal(err)
	}
	return Command{Executable: path, Directory: t.TempDir(), Timeout: 20 * time.Second}
}

func TestCommandReturnsTheOutputOfAFailedRunToo(t *testing.T) {
	output, err := script(t, "echo found; echo why >&2; exit 1").Run(t.Context())
	if err != nil || string(output.Stdout) != "found\n" || string(output.Stderr) != "why\n" || output.ExitCode != 1 {
		t.Fatalf("output = %+v, %v", output, err)
	}
}

func TestCommandSaysWhenItCannotAnswer(t *testing.T) {
	slow := script(t, "sleep 30")
	slow.Timeout = 50 * time.Millisecond
	if _, err := slow.Run(t.Context()); err == nil || !strings.Contains(err.Error(), "did not finish") {
		t.Errorf("timeout = %v", err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	started := time.Now()
	if _, err := script(t, "sleep 30 & wait").Run(ctx); !errors.Is(err, context.DeadlineExceeded) || time.Since(started) > 10*time.Second {
		t.Errorf("cancel = %v after %s", err, time.Since(started))
	}
	if _, err := (Command{Executable: filepath.Join(t.TempDir(), "none"), Timeout: time.Second}).Run(t.Context()); err == nil {
		t.Error("a missing command gave no error")
	}
	loud := script(t, "echo 123456789")
	loud.outputLimit = 4
	if _, err := loud.Run(t.Context()); err == nil || !strings.Contains(err.Error(), "too much output") {
		t.Errorf("loud = %v", err)
	}
}
