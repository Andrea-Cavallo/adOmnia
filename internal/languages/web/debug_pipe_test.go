package web

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/dap"
)

// TestDebugAdapterUsesUserOwnedPipeInsteadOfTCP proves the JavaScript debug adapter no
// longer listens on an unauthenticated loopback TCP port (F-bf08f5b2c1): js-debug receives
// a pipe/socket path, the manager dials it through the spec's own Dial function, and child
// sessions redial the same user-owned endpoint.
func TestDebugAdapterUsesUserOwnedPipeInsteadOfTCP(t *testing.T) {
	root, node, adapter := debugFixture(t)
	spec, err := ScriptLanguage().(dap.DebugAdapterProvider).DebugAdapter(dap.LaunchRequest{
		Root: root, WorkingDirectory: root,
		LanguageOptions: []byte(`{"kind":"script","program":"src/app.js","node":` + quoteJSON(t, node) + `,"adapter":` + quoteJSON(t, adapter) + `}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if spec.Dial == nil {
		t.Fatal("the adapter must be reached through its own dial function, not a loopback TCP address")
	}
	if len(spec.Arguments) != 2 || spec.Arguments[0] != adapter || spec.Arguments[1] != spec.Address {
		t.Fatalf("js-debug must receive the pipe path as its only endpoint argument: %v", spec.Arguments)
	}
	if _, _, err := net.SplitHostPort(spec.Address); err == nil {
		t.Fatalf("no host:port TCP endpoint may be published: %q", spec.Address)
	}

	// The dial function must reach a server listening on the endpoint: child sessions
	// redial it, so it has to work more than once.
	listener, err := listenOnAdapterEndpoint(spec.Address)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			_ = conn.Close()
		}
	}()
	for attempt := 0; attempt < 2; attempt++ {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		conn, err := spec.Dial(ctx)
		cancel()
		if err != nil {
			t.Fatalf("dialing the adapter endpoint (attempt %d): %v", attempt, err)
		}
		_ = conn.Close()
	}

	child, err := spec.ChildSession("launch", map[string]any{"type": "pwa-node"})
	if err != nil {
		t.Fatal(err)
	}
	if child.Dial == nil || child.Address != spec.Address {
		t.Fatalf("the child session must redial the same user-owned endpoint: %+v", child)
	}
	if spec.Cleanup != nil {
		spec.Cleanup()
		if _, err := os.Stat(filepath.Dir(spec.Address)); !os.IsNotExist(err) {
			t.Fatalf("session cleanup left the private endpoint directory behind: %v", err)
		}
	}
}
