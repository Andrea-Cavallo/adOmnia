package docker

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// The tests never talk to a real Docker daemon. TestMain copies the test binary
// into a temporary directory as `docker` (`docker.exe` on Windows) and puts that
// directory first on PATH. When the copy is started by the code under test it
// runs fakeDockerMain instead of the tests, so procutil/exec see a real process
// with a real exit code on every platform, with no shell script involved.

const (
	// fakeDockerLogEnv names a file that receives one line per invocation (the args).
	fakeDockerLogEnv = "FAKE_DOCKER_LOG"
	// fakeDockerFailEnv makes every invocation whose command line contains it exit 1.
	fakeDockerFailEnv = "FAKE_DOCKER_FAIL_ON"
	// fakeDockerFailOutputEnv is printed before a failing exit.
	fakeDockerFailOutputEnv = "FAKE_DOCKER_FAIL_OUTPUT"
	// fakeDockerPsEnv / fakeDockerLsEnv are the stdout of `docker ps` / `docker compose ls`.
	fakeDockerPsEnv = "FAKE_DOCKER_PS"
	fakeDockerLsEnv = "FAKE_DOCKER_LS"
)

func TestMain(m *testing.M) {
	// Exact match: the test binary itself is named docker.test(.exe).
	if base := strings.ToLower(filepath.Base(os.Args[0])); base == "docker" || base == "docker.exe" {
		os.Exit(fakeDockerMain(os.Args[1:]))
	}
	dir, err := os.MkdirTemp("", "fake-docker-")
	if err != nil {
		fmt.Fprintln(os.Stderr, "fake docker dir:", err)
		os.Exit(1)
	}
	name := "docker"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if err := copyExecutable(os.Args[0], filepath.Join(dir, name)); err != nil {
		fmt.Fprintln(os.Stderr, "fake docker copy:", err)
		os.Exit(1)
	}
	if err := os.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH")); err != nil {
		fmt.Fprintln(os.Stderr, "fake docker PATH:", err)
		os.Exit(1)
	}
	code := m.Run()
	_ = os.RemoveAll(dir) // best effort: temp dir cleanup
	os.Exit(code)
}

func copyExecutable(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }() // read-only handle
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

func fakeDockerMain(args []string) int {
	line := strings.Join(args, " ")
	if logPath := os.Getenv(fakeDockerLogEnv); logPath != "" {
		if f, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644); err == nil {
			_, _ = fmt.Fprintln(f, line)
			_ = f.Close()
		}
	}
	if fail := os.Getenv(fakeDockerFailEnv); fail != "" && strings.Contains(line, fail) {
		fmt.Print(os.Getenv(fakeDockerFailOutputEnv))
		return 1
	}
	switch {
	case len(args) > 0 && args[0] == "ps":
		fmt.Print(os.Getenv(fakeDockerPsEnv))
	case strings.HasPrefix(line, "compose ls"):
		fmt.Print(os.Getenv(fakeDockerLsEnv))
	case len(args) > 0 && args[0] == "exec":
		fmt.Printf("ran %s in %s", args[len(args)-1], args[1])
	default:
		fmt.Print("ok: " + line)
	}
	return 0
}

// useFakeDocker isolates HOME and the invocation log for one test and returns
// a function that reads the recorded docker command lines.
func useFakeDocker(t *testing.T) (home string, calls func() []string) {
	t.Helper()
	home = t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	logPath := filepath.Join(t.TempDir(), "docker.log")
	t.Setenv(fakeDockerLogEnv, logPath)
	t.Setenv(fakeDockerFailEnv, "")
	t.Setenv(fakeDockerFailOutputEnv, "")
	t.Setenv(fakeDockerPsEnv, "")
	t.Setenv(fakeDockerLsEnv, "")
	return home, func() []string {
		data, err := os.ReadFile(logPath)
		if err != nil {
			return nil
		}
		return strings.Split(strings.TrimSpace(string(data)), "\n")
	}
}
