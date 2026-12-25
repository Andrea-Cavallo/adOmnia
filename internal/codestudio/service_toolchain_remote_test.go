package codestudio

import (
	"os/exec"
	"path/filepath"
	"testing"
)

// RestoreToolBinaries and EnsureToolchain are what a Remote SSH helper calls on the server: saved tool paths are
// applied as they are, and a saved Go that is gone is reported, never replaced by the Go on PATH.
func TestRemoteToolRestoreNeverFallsBackToPath(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go not on PATH: the fallback it must not take cannot be shown")
	}
	root := t.TempDir()
	writeFixtureFile(t, root, "go.mod", "module example.com/remote\n\ngo 1.22\n")
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	session, err := service.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}
	id := string(session.ID)
	if service.RestoreToolBinaries("missing", "", "", "") == nil || service.EnsureToolchain("missing") == nil {
		t.Fatal("unknown session accepted")
	}

	if err := service.EnsureToolchain(id); err != nil {
		t.Fatal(err)
	}
	if _, detected := service.toolchain.LastDetected(session.ID); detected {
		t.Fatal("Go detected in an untrusted project")
	}

	gone := filepath.Join(t.TempDir(), "go")
	if err := service.RestoreToolBinaries(id, gone, "/srv/tools/gopls", "/srv/tools/dlv"); err != nil {
		t.Fatal(err)
	}
	if got := service.toolchain.Configuration(session.ID).GoBinary; got != gone {
		t.Fatalf("Go binary = %q, want the saved path %q", got, gone)
	}
	service.goplsMu.Lock()
	gopls, dlv := service.goplsBinaries[session.ID], service.delveBinaries[session.ID]
	service.goplsMu.Unlock()
	if gopls != "/srv/tools/gopls" || dlv != "/srv/tools/dlv" {
		t.Fatalf("tool paths = %q, %q", gopls, dlv)
	}
	if _, err := service.SetToolAuthorization(id, true); err != nil {
		t.Fatal(err)
	}
	_ = service.EnsureToolchain(id) // reports the missing Go; the check is that nothing replaced it
	if info, detected := service.toolchain.LastDetected(session.ID); detected {
		t.Fatalf("a saved Go that is gone fell back to %q", info.GoBinary)
	}

	if err := service.RestoreToolBinaries(id, "", "", ""); err != nil {
		t.Fatal(err)
	}
	if err := service.EnsureToolchain(id); err != nil {
		t.Fatal(err)
	}
	if _, detected := service.toolchain.LastDetected(session.ID); !detected {
		t.Fatal("automatic search did not find the Go on PATH")
	}
	if err := service.EnsureToolchain(id); err != nil { // already detected: no second search
		t.Fatal(err)
	}
}
