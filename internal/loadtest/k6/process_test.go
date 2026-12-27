package k6

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

const (
	helperProcessEnv = "ADOMNIA_K6_TEST_HELPER"
	helperModeEnv    = "ADOMNIA_K6_TEST_MODE"
)

func TestMain(m *testing.M) {
	if os.Getenv(helperProcessEnv) == "1" {
		os.Exit(runHelperProcess(os.Args[1:]))
	}
	os.Exit(m.Run())
}

func runHelperProcess(args []string) int {
	if len(args) == 0 {
		return 2
	}
	switch args[0] {
	case "version":
		return runHelperVersion()
	case "run":
		return runHelperRun(args[1:])
	default:
		return 2
	}
}

func runHelperVersion() int {
	switch os.Getenv(helperModeEnv) {
	case "version-error":
		fmt.Fprintln(os.Stderr, "helper version failure")
		return 1
	case "not-k6":
		fmt.Fprintln(os.Stdout, "another program")
		return 0
	case "version-flood":
		fmt.Fprintln(os.Stdout, "k6 v1.2.3")
		fmt.Fprint(os.Stdout, strings.Repeat("x", 64*1024))
		return 0
	case "version-wait":
		time.Sleep(time.Minute)
		return 0
	default:
		fmt.Fprintln(os.Stdout, "k6 v1.2.3")
		return 0
	}
}

func TestDiscoverReadsConfiguredBinaryVersion(t *testing.T) {
	t.Setenv(helperProcessEnv, "1")
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	info := Discover(t.Context(), executable)
	if !info.Found || info.Path != executable || info.Version != "v1.2.3" || info.Error != "" {
		t.Fatalf("Discover() = %+v, want found k6 v1.2.3 at %q", info, executable)
	}
}

func TestDiscoverDiscoversBinaryOnPath(t *testing.T) {
	t.Setenv(helperProcessEnv, "1")
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	directory := t.TempDir()
	name := "k6"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	binary := filepath.Join(directory, name)
	if err := os.Link(executable, binary); err != nil {
		copyHelperBinary(t, executable, binary)
	}
	t.Setenv("PATH", directory+string(os.PathListSeparator)+os.Getenv("PATH"))

	info := Discover(t.Context(), "")
	if !info.Found || info.Version != "v1.2.3" || info.Path == "" {
		t.Fatalf("Discover(PATH) = %+v, want discovered helper", info)
	}
}

func copyHelperBinary(t *testing.T, source, destination string) {
	t.Helper()
	input, err := os.Open(source)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = input.Close() }() // read-only helper binary
	output, err := os.OpenFile(destination, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o700)
	if err != nil {
		t.Fatal(err)
	}
	_, copyErr := io.Copy(output, input)
	closeErr := output.Close()
	if copyErr != nil || closeErr != nil {
		t.Fatalf("copy helper binary: %v, %v", copyErr, closeErr)
	}
}

func TestDiscoverRejectsInvalidVersionPrograms(t *testing.T) {
	for _, test := range []struct {
		mode string
		want string
	}{
		{mode: "version-error", want: "version check failed"},
		{mode: "not-k6", want: "does not look like k6"},
		{mode: "version-flood", want: "exceeded 64 KiB"},
	} {
		t.Run(test.mode, func(t *testing.T) {
			t.Setenv(helperProcessEnv, "1")
			t.Setenv(helperModeEnv, test.mode)
			executable, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			info := Discover(t.Context(), executable)
			if info.Found || !strings.Contains(info.Error, test.want) {
				t.Fatalf("Discover() = %+v, want error containing %q", info, test.want)
			}
		})
	}
}

func TestDiscoverHonorsContextCancellation(t *testing.T) {
	t.Setenv(helperProcessEnv, "1")
	t.Setenv(helperModeEnv, "version-wait")
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	started := time.Now()
	info := Discover(ctx, executable)
	if info.Found || !strings.Contains(info.Error, context.DeadlineExceeded.Error()) {
		t.Fatalf("Discover() = %+v, want context deadline", info)
	}
	if elapsed := time.Since(started); elapsed > 5*time.Second {
		t.Fatalf("cancelled discovery took %s", elapsed)
	}
}

func TestDiscoverValidatesContextBeforePath(t *testing.T) {
	info := Discover(nil, filepath.Join(t.TempDir(), "missing")) //nolint:staticcheck // the nil context is the case under test
	if info.Found || !strings.Contains(info.Error, "needs a context") {
		t.Fatalf("Discover(nil) = %+v, want context error", info)
	}
}
