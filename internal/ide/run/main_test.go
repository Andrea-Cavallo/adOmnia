package run

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/idetest"
)

// The test binary doubles as a fake `docker` CLI: copied (or hard-linked) as docker[.exe] into a PATH
// directory, it records every call and answers like the real CLI, so the make/docker/compose runners are
// tested on any machine without Docker installed.
const (
	fakeDockerEnv       = "ADOMNIA_FAKE_DOCKER"
	fakeDockerLogEnv    = "ADOMNIA_FAKE_DOCKER_LOG"
	fakeDockerDaemonEnv = "ADOMNIA_FAKE_DOCKER_DAEMON"
	fakeDockerBuildEnv  = "ADOMNIA_FAKE_DOCKER_BUILD_EXIT"
	fakeDockerPSEnv     = "ADOMNIA_FAKE_DOCKER_PS"
)

func TestMain(m *testing.M) {
	if os.Getenv(fakeDockerEnv) == "1" {
		os.Exit(runFakeDocker(os.Args[1:]))
	}
	idetest.Main(m)
}

func runFakeDocker(args []string) int {
	if path := os.Getenv(fakeDockerLogEnv); path != "" {
		if file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600); err == nil {
			_, _ = fmt.Fprintln(file, strings.Join(args, " "))
			_ = file.Close()
		}
	}
	if len(args) == 0 {
		return 0
	}
	switch args[0] {
	case "version":
		if os.Getenv(fakeDockerDaemonEnv) == "down" {
			fmt.Println("Cannot connect to the Docker daemon")
			return 1
		}
		fmt.Println("27.1.0")
	case "build":
		fmt.Println("BUILD ok")
		code, _ := strconv.Atoi(os.Getenv(fakeDockerBuildEnv))
		return code
	case "run":
		fmt.Println("RUN container")
	case "compose":
		return fakeCompose(args[1:])
	}
	return 0
}

func fakeCompose(args []string) int {
	for _, argument := range args {
		switch argument {
		case "ps":
			fmt.Println(os.Getenv(fakeDockerPSEnv))
			return 0
		case "up":
			// Stays attached like the real `compose up` until it is stopped.
			time.Sleep(time.Minute)
			return 0
		}
	}
	return 0
}

// installFakeDocker puts the fake docker first in PATH and returns the file recording its calls.
func installFakeDocker(t *testing.T) (binary, calls string) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	name := "docker"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	binary = filepath.Join(dir, name)
	if err := os.Link(self, binary); err != nil {
		copyFile(t, self, binary)
	}
	calls = filepath.Join(dir, "calls.log")
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv(fakeDockerEnv, "1")
	t.Setenv(fakeDockerLogEnv, calls)
	return binary, calls
}

func copyFile(t *testing.T, source, destination string) {
	t.Helper()
	in, err := os.Open(source)
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	out, err := os.OpenFile(destination, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o755)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(out, in); err != nil {
		t.Fatal(err)
	}
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}
}

// fakeDockerCalls returns the recorded calls, one per line.
func fakeDockerCalls(t *testing.T, calls string) []string {
	t.Helper()
	data, err := os.ReadFile(calls)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return slices.DeleteFunc(strings.Split(strings.TrimSpace(string(data)), "\n"), func(line string) bool { return line == "" })
}

// waitForCall waits until a recorded call starts with prefix.
func waitForCall(t *testing.T, calls, prefix string) string {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		for _, line := range fakeDockerCalls(t, calls) {
			if strings.HasPrefix(line, prefix) {
				return line
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("no docker call starting with %q in %v", prefix, fakeDockerCalls(t, calls))
	return ""
}
