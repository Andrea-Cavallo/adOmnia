package cargo

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/securityintel"
)

func cargoCovWrite(t *testing.T, root, name, content string) string {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestCargoEcosystemAndDiscoverEdgesCov(t *testing.T) {
	adapter := New()
	if adapter.Ecosystem() != securityintel.EcosystemCargo {
		t.Fatalf("ecosystem = %q", adapter.Ecosystem())
	}
	// Missing root yields no targets and no error (walk errors are skipped).
	if targets, err := adapter.Discover(context.Background(), filepath.Join(t.TempDir(), "missing")); err != nil || len(targets) != 0 {
		t.Fatalf("missing root = %v err=%v", targets, err)
	}
	// Empty directory finds no targets.
	if targets, err := adapter.Discover(context.Background(), t.TempDir()); err != nil || len(targets) != 0 {
		t.Fatalf("empty discover = %v err=%v", targets, err)
	}
	// Workspace root is a target; skipped directories and manifest-only folders are not.
	root := t.TempDir()
	cargoCovWrite(t, root, "Cargo.toml", "[workspace]\nmembers = [\"crates/*\"]\n")
	cargoCovWrite(t, root, "Cargo.lock", "version = 3\n")
	cargoCovWrite(t, root, "crates/a/Cargo.toml", "[package]\nname = \"a\"\n")
	cargoCovWrite(t, root, "crates/a-extra/Cargo.toml", "[package]\nname = \"a\"\n")
	cargoCovWrite(t, root, "target/Cargo.toml", "[package]\nname = \"ghost\"\n")
	cargoCovWrite(t, root, "target/Cargo.lock", "version = 3\n")
	cargoCovWrite(t, root, "node_modules/x/Cargo.toml", "[package]\nname = \"nm\"\n")
	cargoCovWrite(t, root, "node_modules/x/Cargo.lock", "version = 3\n")
	cargoCovWrite(t, root, "sub/Cargo.toml", "[package]\nname = \"sub\"\n")
	cargoCovWrite(t, root, "sub/Cargo.lock", "version = 3\n")
	targets, err := adapter.Discover(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	if len(targets) != 2 || targets[0].Root != root || targets[1].Name != "sub" {
		t.Fatalf("targets = %+v", targets)
	}
}

func TestCargoResolveEdgesAndLimitCov(t *testing.T) {
	root := t.TempDir()
	manifest := cargoCovWrite(t, root, "Cargo.toml", `[package]
name = "app"

[dependencies]
serde = "1"
`)
	target := securityintel.Target{Ecosystem: securityintel.EcosystemCargo, Root: root, Manifest: manifest}
	// Missing lock file.
	if _, err := New().Resolve(context.Background(), target, securityintel.DefaultResolveOptions()); err == nil {
		t.Fatal("missing Cargo.lock must fail")
	}
	cargoCovWrite(t, root, "Cargo.lock", `version = 3

[[package]]
name = "z"
version = "1.0.0"
source = "registry+https://github.com/rust-lang/crates.io-index"

[[package]]
name = "a"
version = "2.0.0"
source = "registry+https://github.com/rust-lang/crates.io-index"

[[package]]
name = "gitdep"
version = "0.1.0"
source = "git+https://example.test/repo"

[[package]]
name = "serde"
version = "1.0.219"
source = "registry+https://github.com/rust-lang/crates.io-index"
`)
	resolution, err := New().Resolve(context.Background(), target, securityintel.DefaultResolveOptions())
	if err != nil {
		t.Fatal(err)
	}
	if len(resolution.Components) != 3 {
		t.Fatalf("components = %+v", resolution.Components)
	}
	// Sorted by name, git source skipped.
	if resolution.Components[0].Name != "a" || resolution.Components[1].Name != "serde" || resolution.Components[2].Name != "z" {
		t.Fatalf("order = %+v", resolution.Components)
	}
	// MaxComponents stops once reached.
	options := securityintel.DefaultResolveOptions()
	options.MaxComponents = 1
	limited, err := New().Resolve(context.Background(), target, options)
	if err != nil || len(limited.Components) != 1 {
		t.Fatalf("limited = %+v err=%v", limited, err)
	}
	// Missing Cargo.toml in packageName returns "".
	if got := packageName(filepath.Join(root, "missing.toml")); got != "" {
		t.Fatalf("packageName missing = %q", got)
	}
}

func TestCargoWorkspaceDependenciesCov(t *testing.T) {
	root := t.TempDir()
	// Virtual workspace with glob members, explicit member, and workspace dependencies.
	cargoCovWrite(t, root, "Cargo.toml", `[workspace]
members = ["crates/*", "tools/explicit"]

[workspace.dependencies]
tokio = "1"
`)
	manifest := filepath.Join(root, "Cargo.toml")
	cargoCovWrite(t, root, "crates/one/Cargo.toml", "[package]\nname = \"one\"\n[dependencies]\nserde = \"1\"\n[dev-dependencies]\nproptest = \"1\"\n[build-dependencies]\ncc = \"1\"\n")
	cargoCovWrite(t, root, "tools/explicit/Cargo.toml", "[package]\nname = \"explicit\"\n[dependencies]\nclap = \"4\"\n")
	direct := directDependencies(manifest)
	for _, want := range []string{"serde", "proptest", "cc", "clap", "tokio"} {
		if !direct[want] {
			t.Errorf("direct dependency %q missing: %v", want, direct)
		}
	}
	// Missing manifest returns empty map.
	if direct := directDependencies(filepath.Join(root, "missing.toml")); len(direct) != 0 {
		t.Fatalf("missing manifest direct = %v", direct)
	}
	// Non-workspace package manifest only reads its own dependencies.
	pkg := filepath.Join(t.TempDir(), "Cargo.toml")
	if err := os.WriteFile(pkg, []byte("[package]\nname=\"x\"\n[dependencies]\nfoo=\"1\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if direct := directDependencies(pkg); !direct["foo"] || len(direct) != 1 {
		t.Fatalf("package direct = %v", direct)
	}
}

func TestCargoWorkspaceMemberManifestsCov(t *testing.T) {
	root := t.TempDir()
	if got := workspaceMemberManifests(root, "crates/app"); len(got) != 1 || got[0] != filepath.Join(root, "crates", "app", "Cargo.toml") {
		t.Fatalf("plain member = %v", got)
	}
	if got := workspaceMemberManifests(root, "["); len(got) != 0 {
		t.Fatalf("invalid glob = %v", got)
	}
	// Many matches are capped at maxWorkspaceMembers.
	for i := range maxWorkspaceMembers + 5 {
		dir := filepath.Join(root, "m", strings.Repeat("x", 1)+string(rune('a'+i%26))+strings.Repeat("z", i))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	got := workspaceMemberManifests(root, "m/*")
	if len(got) != maxWorkspaceMembers {
		t.Fatalf("capped members = %d, want %d", len(got), maxWorkspaceMembers)
	}
}
