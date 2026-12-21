package adomniacli

import (
	"bufio"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/eclipsepde"
)

type covCLIConsoleServer struct {
	listener net.Listener
	mu       sync.Mutex
	commands []string
	addr     string
}

func covCLIStartConsole(t *testing.T, respond func(connection int, command string) (string, bool)) (*covCLIConsoleServer, func()) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	server := &covCLIConsoleServer{listener: listener, addr: listener.Addr().String()}
	var connections atomic.Int32
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			index := int(connections.Add(1))
			go func(conn net.Conn) {
				defer conn.Close()
				_, _ = conn.Write([]byte("Eclipse Console\r\nosgi> \r\n"))
				reader := bufio.NewReader(conn)
				for {
					line, err := reader.ReadString('\n')
					if err != nil {
						return
					}
					command := strings.TrimSpace(line)
					server.mu.Lock()
					server.commands = append(server.commands, command)
					server.mu.Unlock()
					output, closeNow := respond(index, command)
					if closeNow {
						return
					}
					_, _ = conn.Write([]byte(command + "\r\n" + output + "\r\nosgi> "))
				}
			}(conn)
		}
	}()
	cleanup := func() { _ = listener.Close() }
	return server, cleanup
}

func (server *covCLIConsoleServer) port(t *testing.T) int {
	t.Helper()
	_, portText, err := net.SplitHostPort(server.addr)
	if err != nil {
		t.Fatal(err)
	}
	port := 0
	_, _ = fmt.Sscanf(portText, "%d", &port)
	return port
}

func covCLIConsoleStates() string {
	return "Framework is launched.\n\nid\tState       Bundle\n0\tACTIVE      org.eclipse.osgi_3.9.1\n1\tACTIVE      com.acme.core_1.0.0\n2\tINSTALLED   com.acme.ui_1.0.0\n"
}

func TestCovCLIRuntimeCaptureSnapshot(t *testing.T) {
	root := mcpOsgiWorkspace(t)
	server, cleanup := covCLIStartConsole(t, func(_ int, command string) (string, bool) {
		switch command {
		case "ss":
			return covCLIConsoleStates(), false
		case "startlevel":
			return "FrameworkStartLevel: 6\n", false
		case "services":
			return "{com.acme.core.api.Service}={service.id=42, service.bundleid=1}\n", false
		case "diag 2":
			return "Missing Constraint: Import-Package: com.acme.missing; version=\"1.0.0\"\n", false
		default:
			return "", false
		}
	})
	defer cleanup()

	runtime := &osgiRuntimeProcess{
		root: root, address: server.addr, port: server.port(t),
		startedAt: time.Now().Add(-time.Second), log: newTailBuffer(mcpRuntimeLogLimit), activeAt: map[int]int64{},
	}
	s := &mcpServer{workspace: root}
	snapshot, err := s.captureRuntime(runtime)
	if err != nil {
		t.Fatal(err)
	}
	if !snapshot.Settled || snapshot.StartupMs < 0 || snapshot.FrameworkStartLevel != 6 {
		t.Fatalf("snapshot = %+v", snapshot)
	}
	if len(snapshot.Bundles) != 3 || len(snapshot.Services) != 1 {
		t.Fatalf("bundles=%d services=%d", len(snapshot.Bundles), len(snapshot.Services))
	}
	if lines := snapshot.Diagnoses[2]; len(lines) == 0 || !strings.Contains(lines[0], "Missing Constraint") {
		t.Fatalf("diagnoses = %+v", snapshot.Diagnoses)
	}
	if active := snapshot.Bundles[1]; active.State != "ACTIVE" || active.ActiveAtMs < 0 {
		t.Fatalf("active bundle = %+v", active)
	}
	if report, _, _ := s.osgiReport(root); report.Runtime == nil {
		t.Fatal("runtime snapshot was not correlated into the explorer report")
	}

	// connectConsole reuses the already connected console.
	console, err := s.connectConsole(runtime)
	if err != nil || console == nil {
		t.Fatalf("connectConsole reuse = %v, %v", console, err)
	}
	if again, err := s.connectConsole(runtime); err != nil || again != console {
		t.Fatalf("second connectConsole = %v, %v", again, err)
	}
	runtime.closeConsole()

	// ask without a console returns an error.
	runtime.console = nil
	if _, err := runtime.ask("ss"); err == nil {
		t.Fatal("ask without console must fail")
	}

	// osgiRuntimeSnapshot returns the captured snapshot as JSON.
	s.runtimes = map[string]*osgiRuntimeProcess{root: runtime}
	text, err := s.osgiRuntimeSnapshot(mcpWorkspaceArgs{Workspace: root})
	if err != nil || !strings.Contains(text, "startLevel") && !strings.Contains(text, "frameworkStartLevel") {
		t.Fatalf("snapshot JSON = %s %v", text, err)
	}
	_ = s.osgiRuntimeStop

	// captureRuntime surfaces workspace errors.
	bad := &osgiRuntimeProcess{root: filepath.Join(t.TempDir(), "missing"), address: server.addr, log: newTailBuffer(8), activeAt: map[int]int64{}}
	if _, err := s.captureRuntime(bad); err == nil {
		t.Fatal("captureRuntime on a missing workspace must fail")
	}
}

func TestCovCLIRuntimeAskReconnectsAfterBrokenConsole(t *testing.T) {
	var connections atomic.Int32
	server, cleanup := covCLIStartConsole(t, func(connection int, command string) (string, bool) {
		connections.Store(int32(connection))
		if connection == 1 {
			return "", true
		}
		return "recovered output", false
	})
	defer cleanup()
	runtime := &osgiRuntimeProcess{address: server.addr, log: newTailBuffer(1024), activeAt: map[int]int64{}}
	s := &mcpServer{}
	if _, err := s.connectConsole(runtime); err != nil {
		t.Fatal(err)
	}
	output, err := runtime.ask("ss")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output, "recovered output") {
		t.Fatalf("output after reconnect = %q", output)
	}
	if connections.Load() < 2 {
		t.Fatalf("console did not reconnect: %d connections", connections.Load())
	}
	// A second command uses the reconnected console without dialing again.
	before := connections.Load()
	if _, err := runtime.ask("ss"); err != nil {
		t.Fatal(err)
	}
	if connections.Load() != before {
		t.Fatal("a working console must not be redialed")
	}
	runtime.closeConsole()
	runtime.closeConsole()
}

func covCLIFakeJDK(t *testing.T) string {
	t.Helper()
	home := filepath.Join(t.TempDir(), "jdk-21")
	if err := os.MkdirAll(filepath.Join(home, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "bin", "java.exe"), []byte("not a real executable"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "bin", "java"), []byte("not a real executable"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "release"), []byte("JAVA_VERSION=\"21.0.1\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return home
}

func TestCovCLIRuntimeJDKAndLaunchFailure(t *testing.T) {
	root := mcpOsgiWorkspace(t)
	home := covCLIFakeJDK(t)
	settingsDir := filepath.Join(root, ".adomnia")
	if err := os.MkdirAll(settingsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(settingsDir, "java.local.json"), []byte(`{"javaHome":`+fmt.Sprintf("%q", home)+`}`), 0o644); err != nil {
		t.Fatal(err)
	}
	jdk, err := mcpRuntimeJDK(root)
	if err != nil {
		t.Fatal(err)
	}
	if !jdk.Available || jdk.Major != 21 || jdk.Source != "project" {
		t.Fatalf("project JDK = %+v", jdk)
	}
	if major := mcpProjectJVMMajor(root); major != 21 {
		t.Fatalf("mcpProjectJVMMajor = %d", major)
	}
	if major := mcpProjectJVMMajor(t.TempDir()); major != 0 {
		t.Fatalf("mcpProjectJVMMajor without settings = %d", major)
	}

	// Invalid project settings fall back to discovery (or a clear error).
	other := t.TempDir()
	if err := os.MkdirAll(filepath.Join(other, ".adomnia"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(other, ".adomnia", "java.local.json"), []byte(`{"javaHome":"/does/not/exist"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if major := mcpProjectJVMMajor(other); major != 0 {
		t.Fatalf("invalid project JDK major = %d", major)
	}
	if fallback, err := mcpRuntimeJDK(other); err != nil {
		if !strings.Contains(err.Error(), "no JDK found") {
			t.Fatalf("unexpected JDK fallback error: %v", err)
		}
	} else if !fallback.Available || fallback.Binary == "" {
		t.Fatalf("fallback JDK = %+v", fallback)
	}

	// Starting a runtime with an existing broken entry stops it and then fails cleanly on launch.
	s := osgiMCPServer(t, root, true)
	s.runtimes = map[string]*osgiRuntimeProcess{
		root: {root: filepath.Join(t.TempDir(), "gone"), address: "127.0.0.1:1", log: newTailBuffer(64), activeAt: map[int]int64{}},
	}
	if _, err := s.osgiRuntimeStart(mcpWorkspaceArgs{Workspace: root}); err == nil {
		t.Fatal("launch with a non-executable JVM must fail")
	}
	if s.runtimeLocked(root) != nil {
		t.Fatal("failed launch left a runtime registered")
	}

	// Stopping a running entry reports stopped=true and clears it.
	s.runtimes = map[string]*osgiRuntimeProcess{
		root: {root: root, address: "127.0.0.1:1", log: newTailBuffer(64), activeAt: map[int]int64{}},
	}
	text, err := s.osgiRuntimeStop(mcpWorkspaceArgs{Workspace: root})
	if err != nil || (!strings.Contains(text, `"stopped": true`) && !strings.Contains(text, `"stopped":true`)) {
		t.Fatalf("stop running = %s %v", text, err)
	}
	if s.runtimeLocked(root) != nil {
		t.Fatal("stop left the runtime registered")
	}
}

func TestCovCLIRuntimeWithFakeConsoleForStartSnapshot(t *testing.T) {
	root := mcpOsgiWorkspace(t)
	server, cleanup := covCLIStartConsole(t, func(_ int, command string) (string, bool) {
		switch command {
		case "ss":
			return covCLIConsoleStates(), false
		case "startlevel":
			return "FrameworkStartLevel: 6\n", false
		default:
			return "", false
		}
	})
	defer cleanup()
	runtime := &osgiRuntimeProcess{
		root: root, address: server.addr, port: server.port(t), startedAt: time.Now(), log: newTailBuffer(128), activeAt: map[int]int64{},
	}
	s := osgiMCPServer(t, root, true)
	s.runtimes = map[string]*osgiRuntimeProcess{root: runtime}
	// osgiRuntimeStart reuses a running runtime when capture succeeds.
	text, err := s.osgiRuntimeStart(mcpWorkspaceArgs{Workspace: root})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, "frameworkStartLevel") && !strings.Contains(text, "startLevel") {
		t.Fatalf("start with existing runtime = %s", text)
	}
	// Snapshot and status both see it as running.
	status, err := s.osgiRuntimeStatus(mcpWorkspaceArgs{})
	if err != nil || !strings.Contains(status, `"running": true`) && !strings.Contains(status, `"running":true`) {
		t.Fatalf("status = %s %v", status, err)
	}
	if _, err := s.osgiRuntimeSnapshot(mcpWorkspaceArgs{}); err != nil {
		t.Fatal(err)
	}
	s.stopAllRuntimes()
	if s.runtimeLocked(root) != nil {
		t.Fatal("stopAllRuntimes left a runtime")
	}
	// clearRuntimeOverlay on an unknown root is a no-op.
	s.clearRuntimeOverlay(filepath.Join(t.TempDir(), "unknown"))
	_ = eclipsepde.RuntimeSnapshot{}
}
