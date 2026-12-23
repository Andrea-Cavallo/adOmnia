package helperbin

import (
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/remotessh/client"
)

// TestEmbeddedHelpersVerify proves a release executable carries both helpers and that they match
// the embedded manifest. It runs for real only after `wails3 task remote-ssh:build` copied the
// binaries into helpers/; on a fresh clone it skips (placeholder only).
func TestEmbeddedHelpersVerify(t *testing.T) {
	if !Embedded() {
		t.Skip("no embedded helpers: run `wails3 task remote-ssh:build` first")
	}
	for _, arch := range []string{"amd64", "arm64"} {
		bundle, err := (Source{}).For(arch)
		if err != nil {
			t.Fatalf("linux/%s: %v", arch, err)
		}
		if bundle.Version == "" || bundle.Path != "" {
			t.Fatalf("linux/%s: unexpected bundle %+v", arch, bundle)
		}
		data, err := bundle.ReadFile()
		if err != nil {
			t.Fatalf("linux/%s read: %v", arch, err)
		}
		if sum := client.DigestBytes(data); sum != bundle.SHA256 || int64(len(data)) != bundle.Size {
			t.Fatalf("linux/%s: embedded bytes do not match the manifest", arch)
		}
		t.Logf("linux/%s: %d bytes, sha256 %s…, version %s", arch, len(data), bundle.SHA256[:12], bundle.Version)
	}
}

// TestSourceFallsBackToDisk proves a placeholder-only build keeps the dev flow: disk helpers.
func TestSourceFallsBackToDisk(t *testing.T) {
	if Embedded() {
		t.Skip("embedded helpers present: fallback not exercised")
	}
	dir := t.TempDir()
	if err := client.WriteManifest(dir, "test"); err == nil {
		t.Fatal("WriteManifest succeeded without binaries")
	}
	// A disk source with no manifest returns the same "not bundled" error the embedded source
	// would: the fallback chain stays honest instead of panicking.
	if _, err := (Source{Fallback: client.Helpers{Dir: dir}}).For("amd64"); err == nil {
		t.Fatal("expected the not-bundled error")
	}
}
