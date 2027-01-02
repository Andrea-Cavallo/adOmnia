package codestudio

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/languages/rust"
)

// fakeCargoFix answers `cargo metadata`, then fixes src/lib.rs of the copy.
const fakeCargoFix = `#!/bin/sh
previous=
for argument in "$@"; do [ "$previous" = --manifest-path ] && directory=$(dirname "$argument"); previous=$argument; done
case "$1 $2" in
  metadata*) printf '{"workspace_root":"%s","packages":[]}' "$directory" ;;
  "clippy --fix") printf 'fixed' > "$directory/src/lib.rs"; printf 'changed' > "$directory/Cargo.lock" ;;
esac
`

func TestClippyFixIsPreviewedThenApplied(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake cargo is a shell script")
	}
	tools, root := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(tools, "cargo"), []byte(fakeCargoFix), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", tools+string(os.PathListSeparator)+os.Getenv("PATH"))
	const manifest = "[package]\nname = \"app\"\n"
	writeFixtureFile(t, root, "app/Cargo.toml", manifest)
	writeFixtureFile(t, root, "app/Cargo.lock", "locked")
	writeFixtureFile(t, root, "app/src/lib.rs", "original")
	service, id := openTrustedFolder(t, root)

	if err := service.RememberBuffer(id, "app/Cargo.toml", manifest+"edition = \"2021\"\n", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := service.PreviewLanguageLintFix(t.Context(), id, rust.ID); err == nil || !strings.Contains(err.Error(), "save app/Cargo.toml first") {
		t.Fatalf("unsaved manifest = %v", err)
	}
	if err := service.RememberBuffer(id, "app/Cargo.toml", manifest, ""); err != nil {
		t.Fatal(err)
	}

	preview, err := service.PreviewLanguageLintFix(t.Context(), id, rust.ID)
	if err != nil || len(preview.Change.Files) != 1 || preview.Change.Files[0].RelativePath != "app/src/lib.rs" {
		t.Fatalf("preview = %+v, %v", preview, err)
	}
	assertFile(t, filepath.Join(root, "app", "src", "lib.rs"), "original")
	if _, err := service.ApplyLanguageLintFix(id, rust.ID, preview.ID, true); err != nil {
		t.Fatal(err)
	}
	assertFile(t, filepath.Join(root, "app", "src", "lib.rs"), "fixed")
	assertFile(t, filepath.Join(root, "app", "Cargo.lock"), "locked")
}
