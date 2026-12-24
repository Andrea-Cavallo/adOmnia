package dap

import (
	"path/filepath"
	"testing"
)

func TestAdapterEndpointCleanupLifecycle(t *testing.T) {
	t.Run("start failure", func(t *testing.T) {
		manager := NewDebugManager()
		cleanups := 0
		spec := AdapterSpec{
			AdapterID: "fake", Executable: filepath.Join(t.TempDir(), "missing"), Address: "private-endpoint",
			Launch:  func(string) (string, map[string]any) { return "launch", nil },
			Cleanup: func() { cleanups++ },
		}
		if _, err := manager.Start(Launch{Spec: spec}); err == nil {
			t.Fatal("expected the missing adapter to fail")
		}
		if cleanups != 1 {
			t.Fatalf("cleanup calls = %d, want 1", cleanups)
		}
	})

	t.Run("terminate is idempotent", func(t *testing.T) {
		manager := NewDebugManager()
		cleanups := 0
		session := &debugger{
			exited: make(chan struct{}),
			info:   DebugSessionInfo{ID: "debug-cleanup", SessionID: "project"},
			spec:   AdapterSpec{Cleanup: func() { cleanups++ }},
		}
		manager.sessions[session.info.ID] = session
		manager.terminate(session, "")
		manager.terminate(session, "")
		if cleanups != 1 {
			t.Fatalf("cleanup calls = %d, want exactly 1", cleanups)
		}
	})
}
