package secrets

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

const secretsHelperEnv = "ADOMNIA_SECRETS_TEST_HELPER"

// TestSecretsHelperProcess is re-executed as a child process by the exec tests.
// The env var selects the behaviour, so no real external tool is needed and the
// tests run the same on Windows and Linux.
func TestSecretsHelperProcess(t *testing.T) {
	mode := os.Getenv(secretsHelperEnv)
	if mode == "" {
		return
	}
	switch mode {
	case "echo":
		fmt.Fprintln(os.Stdout, "stdout-line")
		fmt.Fprintln(os.Stderr, "stderr-line")
	case "fail":
		fmt.Fprintln(os.Stderr, "failed badly")
		os.Exit(3)
	case "env":
		fmt.Fprint(os.Stdout, os.Getenv("ADOMNIA_SECRETS_TEST_VALUE"))
	case "flood":
		_, _ = os.Stdout.Write(bytes.Repeat([]byte("y"), maxToolOutputBytes+100))
	case "stdin":
		line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
		fmt.Fprintf(os.Stdout, "got:%s", strings.TrimSpace(line))
	case "wait":
		for {
			time.Sleep(time.Second)
		}
	}
	os.Exit(0)
}

func helperExecutable(t *testing.T) string {
	t.Helper()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return executable
}

func helperArgs() []string {
	return []string{"-test.run=^TestSecretsHelperProcess$"}
}

func TestLimitedBufferCapsAtOneMiB(t *testing.T) {
	var full limitedBuffer
	payload := bytes.Repeat([]byte("y"), maxToolOutputBytes+100)
	n, err := full.Write(payload)
	if err != nil || n != len(payload) {
		t.Fatalf("Write = %d, %v, want the full length reported", n, err)
	}
	if len(full.Bytes()) != maxToolOutputBytes {
		t.Fatalf("buffer holds %d bytes, want the %d cap", len(full.Bytes()), maxToolOutputBytes)
	}
	n, err = full.Write([]byte("more"))
	if err != nil || n != 4 {
		t.Errorf("Write past the cap = %d, %v, want 4, nil (output dropped, writer not blocked)", n, err)
	}
	if len(full.Bytes()) != maxToolOutputBytes {
		t.Errorf("buffer grew past the cap: %d", len(full.Bytes()))
	}

	var small limitedBuffer
	if _, err := small.Write([]byte("abc")); err != nil {
		t.Fatal(err)
	}
	if string(small.Bytes()) != "abc" {
		t.Errorf("small write = %q", small.Bytes())
	}
}

func TestSystemRunCapturesStdoutStderrAndEnv(t *testing.T) {
	executable := helperExecutable(t)
	ctx := context.Background()

	stdout, stderr, err := systemRun(ctx, executable, helperArgs(), []string{secretsHelperEnv + "=echo"})
	if err != nil {
		t.Fatalf("systemRun: %v", err)
	}
	if string(stdout) != "stdout-line\n" || string(stderr) != "stderr-line\n" {
		t.Errorf("stdout = %q, stderr = %q", stdout, stderr)
	}

	stdout, _, err = systemRun(ctx, executable, helperArgs(), []string{secretsHelperEnv + "=env", "ADOMNIA_SECRETS_TEST_VALUE=hello-env"})
	if err != nil || string(stdout) != "hello-env" {
		t.Errorf("env run = %q, %v, want the extra env var visible in the child", stdout, err)
	}
}

// exec.Cmd copies through io.Copy, which prefers ReadFrom over Write: the cap must hold there too.
func TestSystemRunCapsTheOutputOfTheTool(t *testing.T) {
	stdout, _, err := systemRun(context.Background(), helperExecutable(t), helperArgs(), []string{secretsHelperEnv + "=flood"})
	if err != nil {
		t.Fatalf("systemRun: %v", err)
	}
	if len(stdout) != maxToolOutputBytes {
		t.Errorf("kept %d bytes, want the %d cap", len(stdout), maxToolOutputBytes)
	}
}

func TestSystemRunReportsFailures(t *testing.T) {
	executable := helperExecutable(t)
	ctx := context.Background()

	_, stderr, err := systemRun(ctx, executable, helperArgs(), []string{secretsHelperEnv + "=fail"})
	if err == nil {
		t.Fatal("a child exiting 3 must report an error")
	}
	if string(stderr) != "failed badly\n" {
		t.Errorf("stderr = %q", stderr)
	}

	if _, _, err := systemRun(ctx, filepath.Join(t.TempDir(), "no-such-binary"), nil, nil); err == nil {
		t.Error("a missing binary must report an error")
	}
}

func TestSystemSpawnReadWriteClose(t *testing.T) {
	t.Setenv(secretsHelperEnv, "stdin")
	process, err := systemSpawn(context.Background(), helperExecutable(t), helperArgs())
	if err != nil {
		t.Fatalf("systemSpawn: %v", err)
	}
	if _, err := process.Write([]byte("hello\n")); err != nil {
		t.Fatalf("Write: %v", err)
	}
	out, err := io.ReadAll(process)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if string(out) != "got:hello" {
		t.Errorf("read = %q, want %q", out, "got:hello")
	}
	if err := process.Close(); err != nil {
		t.Errorf("Close: %v", err)
	}
	if err := process.Close(); err != nil {
		t.Errorf("second Close must be a no-op: %v", err)
	}
}

// TestSystemSpawnCloseKillsAStubbornChild verifies the 2 second grace period in
// spawnedProcess.Close: a child that ignores the stdin close is killed, so a
// broken tool cannot leak a process. There is deliberately no upper bound on
// the elapsed time (a loaded machine must not fail the test); a generous
// timeout only guards against a Close that never returns at all.
func TestSystemSpawnCloseKillsAStubbornChild(t *testing.T) {
	t.Setenv(secretsHelperEnv, "wait")
	process, err := systemSpawn(context.Background(), helperExecutable(t), helperArgs())
	if err != nil {
		t.Fatalf("systemSpawn: %v", err)
	}
	start := time.Now()
	done := make(chan error, 1)
	go func() { done <- process.Close() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Close: %v", err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("Close did not return within 30s: the stubborn child was not killed")
	}
	// Safe lower bound on any machine: the grace timer never fires early, and
	// the child only exits through the kill after it.
	if elapsed := time.Since(start); elapsed < 2*time.Second {
		t.Errorf("Close returned after %v, before the 2s grace period elapsed", elapsed)
	}
}

func TestSystemSpawnRejectsBadPathAndCancelledContext(t *testing.T) {
	ctx := context.Background()
	if process, err := systemSpawn(ctx, filepath.Join(t.TempDir(), "no-such-binary"), nil); err == nil || process != nil {
		t.Errorf("missing binary = %v, %v, want nil process and an error", process, err)
	}

	t.Setenv(secretsHelperEnv, "echo")
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if process, err := systemSpawn(cancelled, helperExecutable(t), helperArgs()); !errors.Is(err, context.Canceled) || process != nil {
		t.Errorf("cancelled context = %v, %v, want nil process and context.Canceled", process, err)
	}
}

func TestSystemLookPathFindsToolOnPath(t *testing.T) {
	dir := t.TempDir()
	name := "adomnia-secrets-test-tool"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	want := filepath.Join(dir, name)
	if err := os.WriteFile(want, []byte("binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)

	got, err := systemLookPath(name)
	if err != nil {
		t.Fatalf("systemLookPath: %v", err)
	}
	if runtime.GOOS == "windows" {
		if !strings.EqualFold(got, want) {
			t.Errorf("got %q, want %q", got, want)
		}
	} else if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestSystemLookPathFallsBackToInstallFolders(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("install-folder candidates only exist on Windows")
	}
	base := t.TempDir()
	t.Setenv("ProgramFiles", base)
	t.Setenv("ProgramFiles(x86)", t.TempDir())
	t.Setenv("LOCALAPPDATA", t.TempDir())
	t.Setenv("PATH", t.TempDir())

	name := "adomnia-secrets-test-tool"
	candidate := filepath.Join(base, "Microsoft", "WinGet", "Links", name+".exe")
	if err := os.MkdirAll(filepath.Dir(candidate), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(candidate, []byte("binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	got, err := systemLookPath(name)
	if err != nil || got != candidate {
		t.Errorf("got %q, %v, want the WinGet Links candidate %q", got, err, candidate)
	}

	dirName := "adomnia-secrets-test-tooldir"
	dirCandidate := filepath.Join(base, "Microsoft", "WinGet", "Links", dirName+".exe")
	if err := os.MkdirAll(dirCandidate, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := systemLookPath(dirName); err == nil {
		t.Error("a directory must not be returned as a tool")
	}
}

func TestSystemLookPathReportsMissingTool(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	if runtime.GOOS == "windows" {
		t.Setenv("ProgramFiles", t.TempDir())
		t.Setenv("ProgramFiles(x86)", t.TempDir())
		t.Setenv("LOCALAPPDATA", t.TempDir())
	}
	if _, err := systemLookPath("adomnia-secrets-definitely-missing"); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Errorf("err = %v, want a not found error", err)
	}
}

func TestToolMessageCleansToolErrors(t *testing.T) {
	for _, tc := range []struct {
		name   string
		stderr []byte
		err    error
		want   string
	}{
		{"no output uses the error", nil, errors.New("exit status 1"), "exit status 1"},
		{"nothing at all", nil, nil, ""},
		{"error prefix is stripped", []byte("  [ERROR] boom  "), nil, "boom"},
		{"mid text error marker", []byte("warn [ERROR] actual problem"), nil, "actual problem"},
		{"whitespace collapses", []byte("line1\nline2\t line3"), nil, "line1 line2 line3"},
		{"long output truncates", []byte(strings.Repeat("a", 400)), nil, strings.Repeat("a", 300) + "…"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := toolMessage(tc.stderr, tc.err); got != tc.want {
				t.Errorf("toolMessage = %q, want %q", got, tc.want)
			}
		})
	}
}
