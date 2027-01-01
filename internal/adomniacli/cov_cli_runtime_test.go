package adomniacli

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCovCLIRuntimeAskReturnsErrorWhenRedialFails(t *testing.T) {
	console, cleanup := covCLIStartConsole(t, func(_ int, _ string) (string, bool) {
		return "", true
	})
	defer cleanup()
	runtime := &osgiRuntimeProcess{address: console.addr, log: newTailBuffer(128), activeAt: map[int]int64{}}
	server := &mcpServer{}
	if _, err := server.connectConsole(runtime); err != nil {
		t.Fatal(err)
	}
	cleanup()
	if _, err := runtime.ask("ss"); err == nil {
		t.Fatal("a broken console with no listener must return an error")
	}
	runtime.mu.Lock()
	connected := runtime.console != nil
	runtime.mu.Unlock()
	if connected {
		t.Fatal("failed redial left a console registered")
	}
	runtime.closeConsole()
}

func TestCovCLIRuntimeSnapshotPropagatesConsoleFailure(t *testing.T) {
	root := mcpOsgiWorkspace(t)
	console, cleanup := covCLIStartConsole(t, func(_ int, _ string) (string, bool) {
		return "", true
	})
	defer cleanup()
	runtime := &osgiRuntimeProcess{
		root: root, address: console.addr, port: console.port(t), startedAt: time.Now(),
		log: newTailBuffer(128), activeAt: map[int]int64{},
	}
	server := osgiMCPServer(t, root, false)
	server.runtimes = map[string]*osgiRuntimeProcess{root: runtime}
	if _, err := server.osgiRuntimeSnapshot(mcpWorkspaceArgs{Workspace: root}); err == nil {
		t.Fatal("snapshot must propagate a console command failure")
	}
	runtime.closeConsole()
}

func TestCovCLIRuntimeCaptureRecordsOptionalCommandFailures(t *testing.T) {
	root := mcpOsgiWorkspace(t)
	console, cleanup := covCLIStartConsole(t, func(_ int, command string) (string, bool) {
		switch command {
		case "ss":
			return covCLIConsoleStates(), false
		case "sl", "services", "diag 2":
			return "", true
		default:
			return "", false
		}
	})
	defer cleanup()
	runtime := &osgiRuntimeProcess{
		root: root, address: console.addr, port: console.port(t), startedAt: time.Now().Add(-time.Second),
		log: newTailBuffer(128), activeAt: map[int]int64{},
	}
	server := &mcpServer{workspace: root}
	snapshot, err := server.captureRuntime(runtime)
	if err != nil {
		t.Fatal(err)
	}
	runtime.closeConsole()
	if !snapshot.Settled {
		t.Fatal("bundle states did not settle")
	}
	problems := strings.Join(snapshot.Problems, "\n")
	for _, want := range []string{"startlevel:", "services:", "diag 2:"} {
		if !strings.Contains(problems, want) {
			t.Errorf("problems = %q, want it to contain %q", problems, want)
		}
	}
}

func TestCovCLIRuntimeStartRejectsMissingWorkspace(t *testing.T) {
	root := mcpOsgiWorkspace(t)
	server := osgiMCPServer(t, root, true)
	missing := filepath.Join(root, "missing")
	if _, err := server.osgiRuntimeStart(mcpWorkspaceArgs{Workspace: missing}); err == nil || !strings.Contains(err.Error(), "is not a folder") {
		t.Fatalf("missing workspace error = %v", err)
	}
}
