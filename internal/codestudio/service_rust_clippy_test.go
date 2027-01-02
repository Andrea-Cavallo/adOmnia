package codestudio

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/languages/rust"
)

// fakeCargoFix answers `cargo metadata`, then suggests a change of src/lib.rs in the package of each folder.
const fakeCargoFix = `#!/bin/sh
if [ "$1" = metadata ]; then
  printf '{"workspace_root":"%s","packages":[{"id":"x","name":"x","manifest_path":"%s/Cargo.toml"}]}' "$PWD" "$PWD"
  exit
fi
printf 'changed' > Cargo.lock
cat <<'END'
{"reason":"compiler-message","package_id":"x","target":{"kind":["lib"],"name":"x"},"message":{"level":"warning","message":"m","children":[{"level":"help","spans":[{"file_name":"src/lib.rs","byte_start":0,"byte_end":8,"line_start":1,"line_end":1,"column_start":1,"column_end":9,"suggested_replacement":"fixed","suggestion_applicability":"MachineApplicable","expansion":null,"text":[{"text":"original"}]}]}]}}
{"reason":"compiler-artifact","package_id":"x","target":{"kind":["lib"],"name":"x"},"filenames":[]}
{"reason":"build-finished","success":true}
END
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
	writeFixtureFile(t, root, "old/Cargo.toml", manifest)
	writeFixtureFile(t, root, "old/src/lib.rs", "another")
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
	if len(preview.Notes) != 1 || !strings.HasPrefix(preview.Notes[0], "old: No fixes for old/src/lib.rs") {
		t.Fatalf("notes = %q", preview.Notes)
	}
	assertFile(t, filepath.Join(root, "app", "src", "lib.rs"), "original")
	if _, err := service.ApplyLanguageLintFix(id, rust.ID, preview.ID, true); err != nil {
		t.Fatal(err)
	}
	assertFile(t, filepath.Join(root, "app", "src", "lib.rs"), "fixed")
	assertFile(t, filepath.Join(root, "old", "src", "lib.rs"), "another")
}
