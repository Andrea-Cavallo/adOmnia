package rust

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestAddDependencyArguments(t *testing.T) {
	for name, test := range map[string]struct {
		change DependencyChange
		want   string
	}{
		"latest":       {DependencyChange{Package: "app", Crate: "serde"}, "add --package app serde"},
		"everything":   {DependencyChange{Package: "app", Crate: "serde", Version: "1.0", Features: []string{"derive", "rc"}, Kind: DependencyBuild, Optional: true}, "add --package app --build --optional --features derive,rc serde@1.0"},
		"dev":          {DependencyChange{Package: "app", Crate: "insta", Kind: DependencyDev}, "add --package app --dev insta"},
		"normal":       {DependencyChange{Package: "app", Crate: "log", Kind: DependencyNormal, Version: "*"}, "add --package app log@*"},
		"range":        {DependencyChange{Package: "app", Crate: "log", Version: ">=0.4,<0.5"}, "add --package app log@>=0.4,<0.5"},
		"build suffix": {DependencyChange{Package: "app", Crate: "serde_yaml", Version: "=0.9.34+deprecated"}, "add --package app serde_yaml@=0.9.34+deprecated"},
	} {
		if got, err := AddDependencyArguments(test.change); err != nil || strings.Join(got, " ") != test.want {
			t.Errorf("%s = %q, %v, want %q", name, got, err, test.want)
		}
	}
	spaced, err := AddDependencyArguments(DependencyChange{Package: "app", Crate: "log", Version: " >=0.4, <0.5 "})
	if err != nil || spaced[len(spaced)-1] != "log@>=0.4, <0.5" {
		t.Errorf("a requirement with a space = %q, %v, want one argument", spaced, err)
	}
}

func TestDependencyArgumentsRejectUnsafeValues(t *testing.T) {
	valid := DependencyChange{Package: "app", Crate: "serde"}
	with := func(edit func(*DependencyChange)) DependencyChange { change := valid; edit(&change); return change }
	for _, value := range []string{"", " ", "--config", "-p", "a b", "x;y", "a\nb", "a@1", "../a", "$(id)"} {
		if got, err := AddDependencyArguments(with(func(c *DependencyChange) { c.Crate = value })); err == nil {
			t.Errorf("add crate %q = %q", value, got)
		}
		if got, err := RemoveDependencyArguments(with(func(c *DependencyChange) { c.Crate = value })); err == nil {
			t.Errorf("remove crate %q = %q", value, got)
		}
		if got, err := AddDependencyArguments(with(func(c *DependencyChange) { c.Package = value })); err == nil {
			t.Errorf("package %q = %q", value, got)
		}
		if got, err := AddDependencyArguments(with(func(c *DependencyChange) { c.Features = []string{"ok", value} })); err == nil {
			t.Errorf("feature %q = %q", value, got)
		}
		if got, err := UpdateArguments([]string{value}, true); err == nil && value != "a@1" {
			t.Errorf("update %q = %q", value, got)
		}
	}
	for _, version := range []string{"latest", "--config", "1 --git", "1;2", "1.2.3.4", "1,", ">", "1\n2", "1 2"} {
		if got, err := AddDependencyArguments(with(func(c *DependencyChange) { c.Version = version })); err == nil {
			t.Errorf("version %q = %q", version, got)
		}
	}
	if _, err := AddDependencyArguments(with(func(c *DependencyChange) { c.Kind = "--git" })); err == nil {
		t.Error("an unknown kind was accepted")
	}
	if _, err := AddDependencyArguments(with(func(c *DependencyChange) { c.Kind, c.Optional = DependencyDev, true })); err == nil || !strings.Contains(err.Error(), "optional") {
		t.Errorf("optional dev = %v", err)
	}
}

func TestRemoveAndUpdateArguments(t *testing.T) {
	got, err := RemoveDependencyArguments(DependencyChange{Package: "app", Crate: "insta", Kind: DependencyDev})
	if err != nil || strings.Join(got, " ") != "remove --package app --dev insta" {
		t.Errorf("remove = %q, %v", got, err)
	}
	if got, err = UpdateArguments(nil, true); err != nil || strings.Join(got, " ") != "update --dry-run" {
		t.Errorf("update preview = %q, %v", got, err)
	}
	if got, err = UpdateArguments([]string{"syn@1.0.109", "itoa"}, false); err != nil || strings.Join(got, " ") != "update syn@1.0.109 itoa" {
		t.Errorf("update = %q, %v", got, err)
	}
}

// updatePreviewOutput is the real stderr of `cargo update --dry-run` (cargo 1.97.0).
const updatePreviewOutput = `    Updating git repository ` + "`https://github.com/acme/gitdep`" + `
    Updating crates.io index
     Locking 4 packages to latest compatible versions
    Removing cfg-if v1.0.5
    Updating gitdep v0.1.0 (https://github.com/acme/gitdep#9fc566e5) -> #4e45f881
    Updating hashbrown v0.14.5 -> v0.17.2
 Downgrading itoa v1.0.19 -> v1.0.2 (available: v1.0.19)
      Adding syn v3.0.15
    Removing wasi v0.11.1+wasi-snapshot-preview1
   Unchanged rand v0.8.8 (available: v0.10.5)
note: pass ` + "`--verbose`" + ` to see 1 unchanged dependencies behind latest
warning: not updating lockfile due to dry run
`

func TestParseUpdatePreview(t *testing.T) {
	want := []LockChange{
		{Crate: "cfg-if", From: "1.0.5", Action: LockRemove},
		{Crate: "gitdep", From: "0.1.0", To: "#4e45f881", Action: LockUpdate},
		{Crate: "hashbrown", From: "0.14.5", To: "0.17.2", Action: LockUpdate},
		{Crate: "itoa", From: "1.0.19", To: "1.0.2", Action: LockDowngrade},
		{Crate: "syn", To: "3.0.15", Action: LockAdd},
		{Crate: "wasi", From: "0.11.1+wasi-snapshot-preview1", Action: LockRemove},
	}
	colored := strings.ReplaceAll(updatePreviewOutput, "    Updating hashbrown", "\x1b[1m\x1b[92m    Updating\x1b[0m hashbrown")
	for name, output := range map[string]string{"unix": updatePreviewOutput, "windows": strings.ReplaceAll(updatePreviewOutput, "\n", "\r\n"), "colors": colored} {
		if got, err := ParseUpdatePreview(output); err != nil || !slices.Equal(got, want) {
			t.Errorf("%s = %+v, %v", name, got, err)
		}
	}
	upToDate := "    Updating crates.io index\n     Locking 0 packages to latest compatible versions\nwarning: not updating lockfile due to dry run\n"
	if got, err := ParseUpdatePreview(upToDate); err != nil || got == nil || len(got) != 0 {
		t.Errorf("up to date = %#v, %v", got, err)
	}
}

func TestParseUpdatePreviewRejectsUnexpectedOutput(t *testing.T) {
	const end = "warning: not updating lockfile due to dry run\n"
	for name, output := range map[string]string{
		"empty":           "",
		"no dry run note": "    Updating crates.io index\n     Locking 0 packages to latest compatible versions\n",
		"new status":      "   Replacing itoa v1.0.1 with v1.0.2\n" + end,
		"odd change":      "    Updating itoa from 1.0.1 to 1.0.2\n" + end,
		"missing changes": "     Locking 2 packages to latest compatible versions\n" + end,
	} {
		if got, err := ParseUpdatePreview(output); err == nil {
			t.Errorf("%s = %+v, want an error", name, got)
		}
	}
}

func TestPackageDependencies(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "Cargo.toml", `[package]
name = "app"
[workspace.dependencies]
unused = "9"
[dependencies]
serde = { version = "1", features = ["derive"], optional = true }
log.workspace = true
[dependencies.shared]
path = "../shared"
[dev-dependencies]
insta = "1.40"
[build-dependencies]
cc = { git = "https://example.com/cc" }
`)
	name, got, err := PackageDependencies(root)
	want := []PackageDependency{
		{Crate: "log", Source: "workspace", Kind: DependencyNormal},
		{Crate: "serde", Version: "1", Kind: DependencyNormal, Optional: true},
		{Crate: "shared", Source: "path", Kind: DependencyNormal},
		{Crate: "insta", Version: "1.40", Kind: DependencyDev},
		{Crate: "cc", Source: "git", Kind: DependencyBuild},
	}
	if err != nil || name != "app" || !slices.Equal(got, want) {
		t.Errorf("dependencies = %q %+v, %v", name, got, err)
	}
	if _, _, err := PackageDependencies(filepath.Join(root, "missing")); err == nil {
		t.Error("an unreadable manifest gave an empty list")
	}
}

// fakeCargoProject is a crate whose cargo is never started.
func fakeCargoProject(t *testing.T) CargoProject {
	t.Helper()
	root := t.TempDir()
	cargo := writeFile(t, t.TempDir(), "cargo", "")
	if err := SetProjectToolchain(root, "", cargo); err != nil {
		t.Fatal(err)
	}
	writeFile(t, root, "crates/app/Cargo.toml", "[package]\nname = \"app\"\nversion = \"0.1.0\"\n")
	writeFile(t, root, "rust-toolchain.toml", "[toolchain]\nchannel = \"1.85.0\"\n")
	project, err := NewCargoProject(root, filepath.Join(root, "crates", "app"), []string{"A=b"})
	if err != nil {
		t.Fatal(err)
	}
	if project.cargo != cargo {
		t.Fatalf("cargo = %q, want the one chosen for the project", project.cargo)
	}
	return project
}

func TestCargoPlansRunInTheMemberWithTheProjectToolchain(t *testing.T) {
	project := fakeCargoProject(t)
	if !slices.Equal(project.Environment, []string{"A=b", "RUSTUP_TOOLCHAIN=1.85.0", "RUSTUP_AUTO_INSTALL=0"}) {
		t.Errorf("environment = %q", project.Environment)
	}
	plan, err := project.AddPlan(DependencyChange{Package: "app", Crate: "log", Version: ">=0.4, <0.5"})
	if err != nil {
		t.Fatal(err)
	}
	if plan.Directory != project.Root || plan.Executable != project.cargo || plan.Timeout <= 0 || plan.Command != `cargo add --package app "log@>=0.4, <0.5"` {
		t.Errorf("plan = %+v", plan)
	}
	if !strings.Contains(plan.Note, "network") || !strings.Contains(plan.Note, filepath.Join(project.Root, "Cargo.toml")) {
		t.Errorf("note = %q", plan.Note)
	}
	if _, err := project.RemovePlan(DependencyChange{Package: "other", Crate: "log"}); err == nil || !strings.Contains(err.Error(), "other") {
		t.Errorf("another package = %v", err)
	}
}

func TestManifestGuardRestoresOnlyWhatChanged(t *testing.T) {
	root := t.TempDir()
	workspace := writeFile(t, root, "Cargo.toml", "[workspace]\n")
	member := writeFile(t, root, "app/Cargo.toml", "before")
	guard, err := guardManifests(workspace, filepath.Join(root, "app"))
	if err != nil {
		t.Fatal(err)
	}
	if restored, err := guard.Restore(); err != nil || len(restored) != 0 {
		t.Fatalf("nothing changed = %q, %v", restored, err)
	}
	writeFile(t, root, "app/Cargo.toml", "after")
	if restored, err := guard.Restore(); err != nil || !slices.Equal(restored, []string{member}) {
		t.Fatalf("restored = %q, %v", restored, err)
	}
	if got, _ := os.ReadFile(member); string(got) != "before" {
		t.Errorf("manifest = %q", got)
	}
}
