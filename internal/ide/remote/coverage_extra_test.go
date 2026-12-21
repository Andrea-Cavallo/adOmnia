package remote

import (
	"bufio"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestCovRemoteDiscoverAndOutputParsing(t *testing.T) {
	// A canceled context keeps external tool probes fast and empty.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if distros := WSLDistributions(ctx); len(distros) != 0 {
		t.Fatalf("canceled WSL probe = %v", distros)
	}
	if containers := Containers(ctx); len(containers) != 0 {
		t.Fatalf("canceled docker probe = %v", containers)
	}
	_ = Discover(ctx)

	// DecodeWSLOutput edge cases.
	if got := DecodeWSLOutput(nil); got != "" {
		t.Fatalf("empty = %q", got)
	}
	if got := DecodeWSLOutput([]byte("abc")); got != "abc" {
		t.Fatalf("odd length = %q", got)
	}
	if got := DecodeWSLOutput([]byte("Ubuntu\n")); got != "Ubuntu\n" {
		t.Fatalf("utf8 = %q", got)
	}
	bom := []byte{0xff, 0xfe, 'A', 0, 'B', 0}
	if got := DecodeWSLOutput(bom); got != "\ufeffAB" {
		t.Fatalf("bom = %q", got)
	}

	// SSHHosts reads ~/.ssh/config from the user's home.
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)
	if got := SSHHosts(); len(got) != 0 {
		t.Fatalf("SSHHosts without config = %v", got)
	}
	if err := os.MkdirAll(filepath.Join(home, ".ssh"), 0o755); err != nil {
		t.Fatal(err)
	}
	config := "Host gpu-box build\n  HostName example.com\nHost *.example.com\nHost gpu-box\n"
	if err := os.WriteFile(filepath.Join(home, ".ssh", "config"), []byte(config), 0o644); err != nil {
		t.Fatal(err)
	}
	hosts := SSHHosts()
	if len(hosts) != 2 || hosts[0] != "gpu-box" || hosts[1] != "build" {
		t.Fatalf("SSHHosts = %v", hosts)
	}
	// Commented hosts stop the rest of the line.
	hosts = ParseSSHConfigHosts(bufio.NewScanner(strings.NewReader("Host good # ignored other\n")))
	if len(hosts) != 1 || hosts[0] != "good" {
		t.Fatalf("comment parse = %v", hosts)
	}
}

func TestCovRemoteDevContainerAndInspect(t *testing.T) {
	// ParseDevContainerResult.
	valid := `some noise
{"outcome":"error","description":"first failed"}
{"outcome":"success","containerId":"abc123","remoteUser":"vscode","remoteWorkspaceFolder":"/workspaces/app","description":"ok"}
`
	target, err := ParseDevContainerResult(valid)
	if err != nil || target.Kind != KindContainer || target.Name != "abc123" || target.User != "vscode" || target.Directory != "/workspaces/app" {
		t.Fatalf("parsed = %+v %v", target, err)
	}
	if _, err := ParseDevContainerResult(`{"outcome":"error","description":"boom"}`); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("error outcome = %v", err)
	}
	if _, err := ParseDevContainerResult("no json here"); err == nil {
		t.Fatal("missing result must fail")
	}
	if _, err := ParseDevContainerResult(`{"outcome":"success","containerId":"abc","remoteWorkspaceFolder":"relative/path"}`); err == nil {
		t.Fatal("relative workspace folder must fail validation")
	}

	// DevContainerCLI resolution with a controlled PATH.
	if runtime.GOOS == "windows" {
		t.Setenv("PATHEXT", ".COM;.EXE;.BAT;.CMD")
	}
	empty := t.TempDir()
	t.Setenv("PATH", empty)
	if _, _, err := DevContainerCLI(); err == nil || !strings.Contains(err.Error(), "install the Dev Container CLI") {
		t.Fatalf("missing CLI = %v", err)
	}
	dir := t.TempDir()
	scriptName := "devcontainer"
	if runtime.GOOS == "windows" {
		scriptName = "devcontainer.cmd"
	}
	cliPath := filepath.Join(dir, scriptName)
	if err := os.WriteFile(cliPath, []byte("@echo off\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	if runtime.GOOS == "windows" {
		if _, _, err := DevContainerCLI(); err == nil || !strings.Contains(err.Error(), "cannot resolve") {
			t.Fatalf("missing node modules = %v", err)
		}
		scriptDir := filepath.Join(dir, "node_modules", "@devcontainers", "cli", "dist", "spec-node")
		if err := os.MkdirAll(scriptDir, 0o755); err != nil {
			t.Fatal(err)
		}
		scriptPath := filepath.Join(scriptDir, "devContainersSpecCLI.js")
		if err := os.WriteFile(scriptPath, []byte("// js"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "node.exe"), []byte("node"), 0o755); err != nil {
			t.Fatal(err)
		}
		executable, args, err := DevContainerCLI()
		if err != nil || !strings.HasSuffix(strings.ToLower(executable), "node.exe") || len(args) != 1 || args[0] != scriptPath {
			t.Fatalf("resolved CLI = %q %v %v", executable, args, err)
		}
		// A plain executable is returned directly without needing Node.
		exeDir := t.TempDir()
		exePath := filepath.Join(exeDir, "devcontainer.exe")
		if err := os.WriteFile(exePath, []byte("exe"), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", exeDir)
		executable, args, err = DevContainerCLI()
		if err != nil || executable != exePath || len(args) != 0 {
			t.Fatalf("plain CLI = %q %v %v", executable, args, err)
		}
	} else {
		executable, args, err := DevContainerCLI()
		if err != nil || executable != cliPath || len(args) != 0 {
			t.Fatalf("posix CLI = %q %v %v", executable, args, err)
		}
	}

	// InspectContainer validation and missing docker.
	if _, err := InspectContainer(context.Background(), "-bad", "/workspace"); err == nil || !strings.Contains(err.Error(), "invalid container name") {
		t.Fatalf("invalid container name = %v", err)
	}
	t.Setenv("PATH", t.TempDir())
	if runtime.GOOS == "windows" {
		t.Setenv("PATHEXT", ".COM;.EXE;.BAT;.CMD")
	}
	if _, err := InspectContainer(context.Background(), "web", "/workspace"); err == nil {
		t.Fatal("missing docker must fail")
	}
	// containerMapping invalid JSON.
	if _, err := containerMapping([]byte("not json"), "/workspace"); err == nil {
		t.Fatal("invalid container JSON must fail")
	}
	// mountSource variants.
	for input, want := range map[string]string{
		`/host_mnt/c/Users/me`:         "c:/Users/me",
		`/run/desktop/mnt/host/d/Work`: "d:/Work",
		`/mnt/c/Projects/App/`:         "c:/Projects/App",
		`C:\Users\Me`:                  "c:/Users/Me",
		``:                             ".",
	} {
		if got := mountSource(input); got != want {
			t.Errorf("mountSource(%q) = %q, want %q", input, got, want)
		}
	}
}
