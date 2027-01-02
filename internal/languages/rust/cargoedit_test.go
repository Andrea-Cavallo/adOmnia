package rust

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/lsp"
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
    Updating local v0.1.0 (file:///work/a (copy) b/local#9fc566e5) -> #1e45f881
    Updating foobar v1.0.0 (registry ` + "`corp`" + `) -> v1.1.0 (available: v2.0.0)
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
		{Crate: "local", From: "0.1.0", To: "#1e45f881", Action: LockUpdate},
		{Crate: "foobar", From: "1.0.0", To: "1.1.0", Action: LockUpdate},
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

// metadataOutput is a reduced real output of `cargo metadata --no-deps` (cargo 1.97.0).
const metadataOutput = `{"packages":[{"name":"app","manifest_path":"/work/app/Cargo.toml","dependencies":[
{"name":"lib","source":null,"req":"*","kind":null,"rename":null,"optional":false,"target":null,"path":"/work/lib"},
{"name":"serde","source":"registry+https://x","req":"^1","kind":null,"rename":"ren","optional":true,"target":null},
{"name":"insta","source":"registry+https://x","req":">=1, <2","kind":"dev","rename":null,"optional":false,"target":null},
{"name":"cc","source":"git+https://example.com/cc","req":"*","kind":"build","rename":null,"optional":false,"target":null},
{"name":"libc","source":"registry+https://x","req":"^0.2","kind":null,"rename":null,"optional":false,"target":"cfg(unix)"}]}]}`

func TestParsePackages(t *testing.T) {
	got, err := parsePackages(metadataOutput)
	want := []PackageDependency{
		{Crate: "lib", Source: "path", Kind: DependencyNormal},
		{Crate: "ren", Version: "1", Kind: DependencyNormal, Optional: true},
		{Crate: "insta", Version: ">=1, <2", Kind: DependencyDev},
		{Crate: "cc", Source: "git", Kind: DependencyBuild},
	}
	if err != nil || len(got) != 1 || got[0].Name != "app" || got[0].Root != filepath.FromSlash("/work/app") || !slices.Equal(got[0].Dependencies, want) {
		t.Errorf("packages = %+v, %v", got, err)
	}
	for _, output := range []string{"", "{}", "warning"} {
		if got, err := parsePackages(output); err == nil {
			t.Errorf("%q = %+v, want an error", output, got)
		}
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
	project.Workspace = writeFile(t, root, "Cargo.toml", "[workspace]\nmembers = [\"crates/app\"]\n")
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
	if strings.Contains(plan.Note, project.Workspace) {
		t.Errorf("add says that it edits the root manifest: %q", plan.Note)
	}
	removal, err := project.RemovePlan(DependencyChange{Package: "app", Crate: "log"})
	if err != nil || !strings.Contains(removal.Note, project.Workspace) || !strings.Contains(removal.Note, "[workspace.dependencies]") {
		t.Errorf("removal = %q, %v", removal.Note, err)
	}
	if update, err := project.UpdatePlan(nil); err != nil || !strings.Contains(update.Note, filepath.Dir(project.Workspace)) {
		t.Errorf("update = %q, %v", update.Note, err)
	}
	if _, err := project.RemovePlan(DependencyChange{Package: "other", Crate: "log"}); err == nil || !strings.Contains(err.Error(), "other") {
		t.Errorf("another package = %v", err)
	}
}

func TestConfirmationSaysWhichFilesStayAsCargoLeavesThem(t *testing.T) {
	project := fakeCargoProject(t)
	change := DependencyChange{Package: "app", Crate: "log"}
	const left = "outside the opened folder"
	if plan, err := project.AddPlan(change); err != nil || strings.Contains(plan.Note, left) {
		t.Errorf("workspace in the folder = %q, %v", plan.Note, err)
	}
	project.boundary = project.Root // only the member is open
	for name, planOf := range map[string]func(DependencyChange) (lsp.InstallPlan, error){"add": project.AddPlan, "remove": project.RemovePlan} {
		if plan, err := planOf(change); err != nil || !strings.Contains(plan.Note, left) || !strings.Contains(plan.Note, filepath.Dir(project.Workspace)) || strings.Contains(plan.Note, "the files go back") {
			t.Errorf("%s = %q, %v", name, plan.Note, err)
		}
	}
}

func TestWorkspaceRootFollowsTheManifests(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "Cargo.toml", "[workspace]\nmembers = [\"app\"]\nexclude = [\"tools\"]\nbroken = [\n")
	writeFile(t, root, "nested/Cargo.toml", "[workspace]\n")
	for unit, want := range map[string]string{".": ".", "app": ".", "tools/gen": "tools/gen", "toolset": ".", "nested/one": "nested"} {
		if got := WorkspaceRoot(root, filepath.Join(root, unit)); got != filepath.Join(root, want) {
			t.Errorf("%s = %q, want %s", unit, got, want)
		}
	}
	if got := WorkspaceRoot(filepath.Join(root, "app"), filepath.Join(root, "app")); got != filepath.Join(root, "app") {
		t.Errorf("above the opened folder = %q", got)
	}
	// A whole drive can be the opened folder: its parent is itself.
	drive := filepath.VolumeName(root) + string(filepath.Separator)
	found := make(chan string, 1)
	alone := filepath.Join(drive, "adomnia-no-such-folder", "crate")
	go func() { found <- WorkspaceRoot(drive, alone) }()
	select {
	case got := <-found:
		if got != alone {
			t.Errorf("in a drive = %q", got)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the search does not stop at the root of the drive")
	}
}

func TestManifestGuardKeepsACopyOfWhatItReplaces(t *testing.T) {
	project := fakeCargoProject(t)
	manifest, lock := filepath.Join(project.Root, "Cargo.toml"), lockfileOf(project.Workspace)
	before := readText(t, manifest)
	guard, err := project.GuardManifests()
	if err != nil {
		t.Fatal(err)
	}
	kept := map[string]string{}
	keep := func(path string, current []byte) error { kept[path] = string(current); return nil }
	if restored, err := guard.Restore(keep); err != nil || len(restored)+len(kept) != 0 {
		t.Fatalf("nothing changed = %q, %v", restored, err)
	}
	writeFile(t, filepath.Dir(manifest), "Cargo.toml", "after")
	writeFile(t, filepath.Dir(lock), "Cargo.lock", "new")
	refuse := func(string, []byte) error { return errors.New("no room") }
	if restored, err := guard.Restore(refuse); err == nil || len(restored) != 0 || !strings.Contains(err.Error(), manifest) || readText(t, manifest) != "after" || !hasFile(lock) {
		t.Fatalf("without a copy = %q, %v", restored, err)
	}
	if restored, err := guard.Restore(keep); err != nil || !slices.Equal(restored, []string{manifest, lock}) {
		t.Fatalf("restored = %q, %v", restored, err)
	}
	if readText(t, manifest) != before || hasFile(lock) || kept[manifest] != "after" || kept[lock] != "new" {
		t.Errorf("manifest = %q, kept = %q", readText(t, manifest), kept)
	}
}

func readText(t *testing.T, path string) string {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}
