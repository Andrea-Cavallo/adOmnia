package pi

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/milk"
	"github.com/Andrea-Cavallo/adOmnia/internal/netpolicy"
)

func writeFile(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("// pi"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestAgentVerifiesThePiVersion(t *testing.T) {
	bin := t.TempDir()
	pi := installFake(t, bin, "pi")
	t.Setenv("PATH", bin)
	t.Setenv(envFake, "tool")
	agent := Agent(t.TempDir())
	if agent.Name != "Pi" || agent.Resolve == nil {
		t.Fatalf("agent: %+v", agent)
	}

	t.Setenv(envFakeVersion, "v1.4.2")
	launch, err := agent.Resolve(milk.Settings{BinaryPath: pi, Env: map[string]string{"MIMO_API_KEY": "k"}}, "")
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if launch.Version != "v1.4.2" || len(launch.Args) != 2 || launch.Args[0] != "--pi-acp-bridge" {
		t.Fatalf("launch: %+v", launch)
	}
	var command []string
	if err := json.Unmarshal([]byte(launch.Args[1]), &command); err != nil || len(command) != 1 || command[0] != pi {
		t.Fatalf("bridge command %q: %v", launch.Args[1], err)
	}
	if !slices.Contains(launch.Env, "XIAOMI_API_KEY=k") {
		t.Fatal("the MiMo key alias must reach Pi")
	}

	for version, want := range map[string]string{"1.3.9": "1.4.0 or later", "garbage": "cannot verify", "0.9": "1.4.0 or later"} {
		t.Setenv(envFakeVersion, version)
		if _, err := agent.Resolve(milk.Settings{BinaryPath: pi}, ""); err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("version %q: want %q, got %v", version, want, err)
		}
	}
	t.Setenv(envFakeFail, "1")
	if _, err := agent.Resolve(milk.Settings{BinaryPath: pi}, ""); err == nil {
		t.Fatal("a failing probe must be reported")
	}
	if _, err := agent.Resolve(milk.Settings{BinaryPath: filepath.Join(bin, "missing")}, ""); err == nil {
		t.Fatal("a missing binary must be reported")
	}
}

func TestResolveCommand(t *testing.T) {
	bin := t.TempDir()
	node := installFake(t, bin, "node")
	t.Setenv("PATH", bin)

	script := filepath.Join(t.TempDir(), "cli.mjs")
	writeFile(t, script)
	if got, err := ResolveCommand(script, ""); err != nil || !slices.Equal(got, []string{node, script}) {
		t.Fatalf("custom script: %q %v", got, err)
	}

	directory := t.TempDir()
	bundle := filepath.Join(directory, "pi-runtime", "node_modules", "@earendil-works", "pi-coding-agent", "dist", "bundle", "cli.js")
	writeFile(t, bundle)
	if got, err := ResolveCommand("", directory); err != nil || !slices.Equal(got, []string{node, bundle}) {
		t.Fatalf("managed bundle: %q %v", got, err)
	}

	pi := installFake(t, bin, "pi")
	if got, err := ResolveCommand("", t.TempDir()); err != nil || !slices.Equal(got, []string{pi}) {
		t.Fatalf("pi on PATH: %q %v", got, err)
	}

	if _, err := ResolveCommand(t.TempDir(), ""); !errors.Is(err, milk.ErrNotInstalled) {
		t.Fatalf("a directory is not Pi: %v", err)
	}

	t.Setenv("PATH", t.TempDir())
	if _, err := ResolveCommand(script, ""); err == nil || !strings.Contains(err.Error(), "Node.js") {
		t.Fatalf("a script without node: %v", err)
	}
	if _, err := ResolveCommand("", t.TempDir()); !errors.Is(err, milk.ErrNotInstalled) {
		t.Fatalf("nothing installed: %v", err)
	}
}

func TestResolveCommandFollowsNpmShims(t *testing.T) {
	bin := t.TempDir()
	node := installFake(t, bin, "node")
	t.Setenv("PATH", bin)

	shims := t.TempDir()
	shim := filepath.Join(shims, "pi.cmd")
	writeFile(t, shim)
	legacy := filepath.Join(shims, "node_modules", "@mariozechner", "pi-coding-agent", "dist", "cli.js")
	writeFile(t, legacy)
	bare := filepath.Join(t.TempDir(), "pi.cmd")
	writeFile(t, bare)

	got, err := ResolveCommand(shim, "")
	if runtime.GOOS == "windows" {
		if err != nil || !slices.Equal(got, []string{node, legacy}) {
			t.Fatalf("shim: %q %v", got, err)
		}
		if _, err := ResolveCommand(bare, ""); !errors.Is(err, milk.ErrNotInstalled) {
			t.Fatalf("a shim without its package: %v", err)
		}
		return
	}
	// Elsewhere a .cmd file is just an executable path.
	if err != nil || !slices.Equal(got, []string{shim}) {
		t.Fatalf("shim: %q %v", got, err)
	}
}

func TestInstall(t *testing.T) {
	netpolicy.Configure(t.TempDir())
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	t.Setenv(envFake, "tool")
	directory := t.TempDir()
	ctx := context.Background()

	if _, err := Install(ctx, directory); err == nil || !strings.Contains(err.Error(), "install Node.js") {
		t.Fatalf("without npm: %v", err)
	}
	installFake(t, bin, "npm")
	if _, err := Install(ctx, directory); err == nil {
		t.Fatal("without node: expected an error")
	}
	installFake(t, bin, "node")
	if _, err := Install(ctx, directory); err == nil || !strings.Contains(err.Error(), "npm-cli.js") {
		t.Fatalf("without npm-cli.js: %v", err)
	}
	writeFile(t, filepath.Join(bin, "node_modules", "npm", "bin", "npm-cli.js"))
	path, err := Install(ctx, directory)
	if err != nil || !strings.HasPrefix(path, filepath.Join(directory, "pi-runtime")) || !strings.HasSuffix(path, "cli.js") {
		t.Fatalf("install: %q %v", path, err)
	}
	t.Setenv(envFakeFail, "1")
	if _, err := Install(ctx, directory); err == nil || !strings.Contains(err.Error(), "403 Forbidden") {
		t.Fatalf("a failing npm: %v", err)
	}

	if _, err := netpolicy.Save(netpolicy.Settings{Offline: true}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { netpolicy.Configure(t.TempDir()) })
	if _, err := Install(ctx, directory); !errors.Is(err, netpolicy.ErrOffline) {
		t.Fatalf("offline: %v", err)
	}
}

func TestRunBridge(t *testing.T) {
	if err := RunBridge("not json", strings.NewReader(""), io.Discard); err == nil {
		t.Fatal("expected an invalid command error")
	}
	if err := RunBridge("[]", strings.NewReader(""), io.Discard); err == nil {
		t.Fatal("expected an empty command error")
	}

	input, feed := io.Pipe()
	answers, output := io.Pipe()
	done := make(chan error, 1)
	go func() { done <- RunBridge(`["pi"]`, input, output) }()

	if _, err := feed.Write([]byte(`{"jsonrpc":"2.0","id":"1","method":"initialize","params":{}}` + "\n")); err != nil {
		t.Fatal(err)
	}
	line, err := bufio.NewReader(answers).ReadString('\n')
	if err != nil || !strings.Contains(line, "Pi (adOmnia RPC bridge)") {
		t.Fatalf("initialize answer %q: %v", line, err)
	}
	if err := feed.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("RunBridge: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("RunBridge did not stop at end of input")
	}
}
