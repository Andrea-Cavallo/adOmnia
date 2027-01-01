package codestudio

import (
	"bufio"
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/eclipsepde"
)

// jcovConsoleServer is a multi-connection fake Equinox console. A command mapped to
// jcovConsoleClose closes the connection; a command mapped to jcovConsoleCloseOnce closes
// it the first time and replies normally afterwards.
const (
	jcovConsoleClose     = "\x00close"
	jcovConsoleCloseOnce = "\x00close-once"
)

type jcovConsoleServer struct {
	listener net.Listener
	script   map[string]string
	mu       sync.Mutex
	closed   map[string]bool
}

func newJcovConsoleServer(t *testing.T, script map[string]string) *jcovConsoleServer {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	server := &jcovConsoleServer{listener: listener, script: script, closed: map[string]bool{}}
	t.Cleanup(func() { _ = listener.Close() })
	go server.serve()
	return server
}

func (s *jcovConsoleServer) serve() {
	for {
		conn, err := s.listener.Accept()
		if err != nil {
			return
		}
		go s.handle(conn)
	}
}

func (s *jcovConsoleServer) handle(conn net.Conn) {
	defer func() { _ = conn.Close() }()
	_, _ = conn.Write([]byte("Eclipse Console\r\nosgi> \r\n"))
	reader := bufio.NewReader(conn)
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			return
		}
		command := strings.TrimSpace(line)
		s.mu.Lock()
		reply := s.script[command]
		if reply == jcovConsoleCloseOnce {
			if !s.closed[command] {
				s.closed[command] = true
				s.mu.Unlock()
				return
			}
			reply = s.script[command+"#ok"]
		}
		s.mu.Unlock()
		if reply == jcovConsoleClose {
			return
		}
		if reply == "" {
			reply = "no such command"
		}
		_, _ = conn.Write([]byte(command + "\r\n" + reply + "\r\nosgi> "))
	}
}

func jcovUseConsoleServer(t *testing.T, server *jcovConsoleServer) {
	t.Helper()
	previous := osgiConsoleDial
	osgiConsoleDial = func(ctx context.Context, _ string) (*eclipsepde.Console, error) {
		return eclipsepde.DialConsole(ctx, server.listener.Addr().String())
	}
	t.Cleanup(func() { osgiConsoleDial = previous })
}

func jcovRuntimeProject(t *testing.T) (*Service, Session, string) {
	t.Helper()
	root := t.TempDir()
	jcovWriteBundle(t, root, "com.acme.app")
	if err := os.MkdirAll(filepath.Join(root, "com.acme.app", "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	jdk := jcovJDKWithGoProgram(t, "1.8.0_999", jcovFakeVineflowerJava)
	session, err := service.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.SetToolAuthorization(string(session.ID), true); err != nil {
		t.Fatal(err)
	}
	if err := service.SetJavaJDK(string(session.ID), jdk); err != nil {
		t.Fatal(err)
	}
	if _, err := service.SetJavaOsgiTarget(string(session.ID), jcovOsgiTarget(t, true)); err != nil {
		t.Fatal(err)
	}
	return service, session, root
}

func TestJavaOsgiRuntimeStartCaptureReuseAndStop(t *testing.T) {
	// Validation paths.
	plain := NewService(&memoryStore{}, nil)
	t.Cleanup(plain.Shutdown)
	if _, err := plain.StartJavaOsgiRuntime("missing"); err == nil {
		t.Fatal("missing session must fail")
	}
	untrustedRoot := t.TempDir()
	jcovWriteBundle(t, untrustedRoot, "app")
	untrusted, err := plain.OpenProject(untrustedRoot)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := plain.StartJavaOsgiRuntime(string(untrusted.ID)); err == nil || !strings.Contains(err.Error(), "authorize") {
		t.Fatalf("untrusted start = %v", err)
	}

	service, session, root := jcovRuntimeProject(t)
	id := string(session.ID)

	// Drop only the target settings to check the PrepareRuntime error path (the JDK choice stays).
	if err := os.Remove(filepath.Join(root, filepath.FromSlash(eclipsepde.TargetSettingsFile))); err != nil {
		t.Fatal(err)
	}
	if _, err := service.StartJavaOsgiRuntime(id); err == nil || !strings.Contains(err.Error(), "target platform") {
		t.Fatalf("start without target = %v", err)
	}
	if _, err := service.SetJavaOsgiTarget(id, jcovOsgiTarget(t, true)); err != nil {
		t.Fatal(err)
	}

	// Full success with a fake console and a fake sleeping JVM.
	server := newJcovConsoleServer(t, map[string]string{
		"ss":       "0\tACTIVE\torg.eclipse.osgi_3.9.1\n1\tACTIVE\tcom.acme.app_1.0.0",
		"sl":       "StartLevel: 4",
		"services": "{com.acme.Service}={service.id=10, service.bundleid=1}",
	})
	jcovUseConsoleServer(t, server)
	t.Setenv("JCOV_FAKE_JAVA_MODE", "sleep")

	snapshot, err := service.StartJavaOsgiRuntime(id)
	if err != nil {
		t.Fatal(err)
	}
	if !snapshot.Settled || len(snapshot.Bundles) != 2 || snapshot.FrameworkStartLevel != 4 {
		t.Fatalf("snapshot = %+v", snapshot)
	}
	if snapshot.Port <= 0 || snapshot.Address == "" {
		t.Fatalf("address = %q, port = %d", snapshot.Address, snapshot.Port)
	}

	// A second start reuses the running runtime.
	reused, err := service.StartJavaOsgiRuntime(id)
	if err != nil || reused.Port != snapshot.Port {
		t.Fatalf("reused snapshot = %+v, %v", reused, err)
	}
	again, err := service.JavaOsgiRuntimeSnapshot(id)
	if err != nil || again.Port != snapshot.Port {
		t.Fatalf("snapshot = %+v, %v", again, err)
	}

	// Stop is idempotent and clears the explorer overlay.
	if err := service.StopJavaOsgiRuntime(id); err != nil {
		t.Fatal(err)
	}
	if err := service.StopJavaOsgiRuntime(id); err != nil {
		t.Fatal(err)
	}
}

func TestJavaOsgiRuntimeSnapshotAndOverlayEdgeCases(t *testing.T) {
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	root := t.TempDir()
	jcovWriteBundle(t, root, "com.acme.app")
	session, err := service.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}
	id := string(session.ID)

	if _, err := service.JavaOsgiRuntimeSnapshot("missing"); err == nil {
		t.Fatal("missing session snapshot must fail")
	}
	if err := service.StopJavaOsgiRuntime("missing"); err == nil {
		t.Fatal("missing session stop must fail")
	}
	// A non-runtime value in the map is reported as unavailable.
	osgiRuntimes.Store(session.ID, "not-a-runtime")
	t.Cleanup(func() { osgiRuntimes.Delete(session.ID) })
	if _, err := service.JavaOsgiRuntimeSnapshot(id); err == nil || !strings.Contains(err.Error(), "not available") {
		t.Fatalf("invalid runtime = %v", err)
	}
	if err := service.StopJavaOsgiRuntime(id); err != nil {
		t.Fatal(err)
	}

	// Overlay cleanup: no cache and invalid cache are no-ops.
	service.clearJavaOsgiRuntimeOverlay(session.ID)
	osgiExplorers.Store(session.ID, "not-a-report")
	t.Cleanup(func() { osgiExplorers.Delete(session.ID) })
	service.clearJavaOsgiRuntimeOverlay(session.ID)

	report := &eclipsepde.ExplorerReport{
		Summary:            eclipsepde.ExplorerSummary{Active: 2, Services: 3, RuntimeIssues: 1},
		Runtime:            &eclipsepde.RuntimeSnapshot{Port: 5005},
		RuntimeDiagnostics: []eclipsepde.Diagnostic{{Severity: "error"}},
		Bundles:            []eclipsepde.BundleRow{{SymbolicName: "a", RuntimeState: "ACTIVE", ActiveAtMs: 12}},
	}
	osgiExplorers.Store(session.ID, report)
	service.clearJavaOsgiRuntimeOverlay(session.ID)
	if report.Bundles[0].RuntimeState != "ACTIVE" {
		t.Fatal("a report other calls may be reading must not change in place")
	}
	cleared, _ := osgiExplorers.Load(session.ID)
	report = cleared.(*eclipsepde.ExplorerReport)
	if report.Runtime != nil || report.RuntimeDiagnostics != nil || report.Summary.Active != 0 || report.Summary.Services != 0 || report.Summary.RuntimeIssues != 0 {
		t.Fatalf("report after clear = %+v", report)
	}
	if report.Bundles[0].RuntimeState != "" || report.Bundles[0].ActiveAtMs != 0 {
		t.Fatalf("bundle after clear = %+v", report.Bundles[0])
	}
}

func TestJavaOsgiRuntimeAskReconnectAndProblems(t *testing.T) {
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)

	// ask without a connected console.
	runtime := &osgiRuntime{address: "127.0.0.1:1", activeAt: map[int]int64{}}
	if _, err := runtime.ask("ss"); err == nil || !strings.Contains(err.Error(), "not connected") {
		t.Fatalf("ask without console = %v", err)
	}

	// ask reconnects once after a dropped connection.
	server := newJcovConsoleServer(t, map[string]string{
		"ss":      jcovConsoleCloseOnce,
		"ss#ok":   "ok after reconnect",
		"bad":     jcovConsoleClose,
		"ss#ok-2": "unused",
	})
	jcovUseConsoleServer(t, server)
	console, err := osgiConsoleDial(context.Background(), runtime.address)
	if err != nil {
		t.Fatal(err)
	}
	runtime.console = console
	if output, err := runtime.ask("ss"); err != nil || output != "ok after reconnect" {
		t.Fatalf("reconnected ask = %q, %v", output, err)
	}
	// A command that always drops the connection returns the error from both attempts.
	if _, err := runtime.ask("bad"); err == nil {
		t.Fatal("ask must fail when both attempts drop the connection")
	}
	runtime.closeConsole()
	runtime.closeConsole() // idempotent on a nil console

	// Reconnect failure returns the original command error.
	server2 := newJcovConsoleServer(t, map[string]string{"ss": jcovConsoleCloseOnce, "ss#ok": "never"})
	previous := osgiConsoleDial
	dialCalls := 0
	osgiConsoleDial = func(ctx context.Context, address string) (*eclipsepde.Console, error) {
		dialCalls++
		if dialCalls == 1 {
			return eclipsepde.DialConsole(ctx, server2.listener.Addr().String())
		}
		return nil, errors.New("dial refused")
	}
	t.Cleanup(func() { osgiConsoleDial = previous })
	runtime2 := &osgiRuntime{address: "127.0.0.1:1", activeAt: map[int]int64{}}
	console2, err := osgiConsoleDial(context.Background(), runtime2.address)
	if err != nil {
		t.Fatal(err)
	}
	runtime2.console = console2
	if _, err := runtime2.ask("ss"); err == nil {
		t.Fatal("ask must fail when the reconnect is refused")
	}
	runtime2.closeConsole()

	// Capture: startlevel, services and diag errors are appended to Problems, not fatal.
	root := t.TempDir()
	jcovWriteBundle(t, root, "com.acme.broken")
	service2 := NewService(&memoryStore{}, nil)
	t.Cleanup(service2.Shutdown)
	session, err := service2.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service2.SetToolAuthorization(string(session.ID), true); err != nil {
		t.Fatal(err)
	}
	server3 := newJcovConsoleServer(t, map[string]string{
		"ss":       "0\tINSTALLED\tcom.acme.broken_1.0.0",
		"sl":       jcovConsoleClose,
		"services": jcovConsoleClose,
		"diag 0":   jcovConsoleClose,
	})
	jcovUseConsoleServer(t, server3)
	rt := &osgiRuntime{sessionID: session.ID, address: server3.listener.Addr().String(), startedAt: time.Now(), activeAt: map[int]int64{}}
	snapshot, err := service2.captureJavaOsgiRuntime(session, rt)
	if err != nil {
		t.Fatal(err)
	}
	rt.closeConsole()
	joined := strings.Join(snapshot.Problems, " | ")
	if !strings.Contains(joined, "startlevel:") || !strings.Contains(joined, "services:") || !strings.Contains(joined, "diag 0:") {
		t.Fatalf("problems = %v", snapshot.Problems)
	}

	// connectRuntimeConsole returns an existing console without dialing.
	existing := &osgiRuntime{console: &eclipsepde.Console{}}
	if c, err := service.connectRuntimeConsole(existing); err != nil || c == nil {
		t.Fatalf("existing console = %v, %v", c, err)
	}
}
