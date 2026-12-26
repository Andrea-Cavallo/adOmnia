package rust

import (
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/dap"
)

// TestCodeLLDBSpecUsesStdioWithoutTCPListener proves the Rust debug adapter no longer
// opens an unauthenticated loopback TCP port (F-0c9c36d148): CodeLLDB speaks DAP over
// stdio when no --port is passed, so no other local user can attach to the session.
func TestCodeLLDBSpecUsesStdioWithoutTCPListener(t *testing.T) {
	spec, err := codeLLDBSpec("codelldb", dap.LaunchRequest{WorkingDirectory: "proj"})
	if err != nil {
		t.Fatal(err)
	}
	if spec.Transport != dap.Stdio {
		t.Fatalf("transport = %q, want stdio (no TCP endpoint)", spec.Transport)
	}
	if spec.Address != "" {
		t.Fatalf("no TCP address may be published, got %q", spec.Address)
	}
	for _, argument := range spec.Arguments {
		if argument == "--port" {
			t.Fatalf("CodeLLDB must not be started with --port: %v", spec.Arguments)
		}
	}
	if spec.Executable != "codelldb" || spec.PanicFunction != "rust_panic" {
		t.Fatalf("spec = %+v", spec)
	}
}
