package blood

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/lsp"
)

// canon resolves the symlinks of a path, so path comparisons hold on macOS, where the temp folder
// lives under /var but EvalSymlinks — which bloodGuideDirectory applies to the binary — resolves
// it to /private/var.
func canon(t *testing.T, path string) string {
	t.Helper()
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatal(err)
	}
	return resolved
}

// fakeBloodToolchain puts a fake blood binary on PATH whose install tree holds the guide folder,
// and returns that folder. The fake bin folder is the only PATH entry, so LookPath finds the fake
// first and RefreshPath never runs: the real toolchain of the machine stays out of these tests.
// The root is canonicalized up front so the returned guide is the same path bloodGuideDirectory
// resolves to.
func fakeBloodToolchain(t *testing.T, skillFiles map[string]string) string {
	t.Helper()
	root := canon(t, t.TempDir())
	binary := filepath.Join(root, "bin", "blood")
	if runtime.GOOS == "windows" {
		binary += ".exe"
		// A fixed PATHEXT keeps the fake discoverable whatever the machine's settings are.
		t.Setenv("PATHEXT", ".COM;.EXE;.BAT;.CMD")
	}
	if err := os.MkdirAll(filepath.Dir(binary), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(binary, []byte("fake blood\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", filepath.Dir(binary))
	guide := filepath.Join(root, "share", "blood", "skill")
	if skillFiles != nil {
		writeProjectFile(t, guide, "SKILL.md", "# Blood\n")
	}
	for name, content := range skillFiles {
		writeProjectFile(t, guide, name, content)
	}
	return guide
}

// hideBlood empties the places a blood toolchain could be discovered from: an empty PATH plus, on
// Windows, a PATHEXT without executable extensions so the registry folders RefreshPath re-adds
// cannot supply one either; on Unix HOME and BLOOD_HOME point at empty folders, out of the user
// folders RefreshPath knows. It cannot mask a blood installed in a system folder RefreshPath
// always adds (/usr/local/bin, /opt/homebrew/bin): requireNoBloodToolchain guards that case.
func hideBlood(t *testing.T) {
	t.Helper()
	t.Setenv("PATH", t.TempDir())
	t.Setenv("PATHEXT", ".zzz")
	t.Setenv("HOME", t.TempDir())
	t.Setenv("BLOOD_HOME", t.TempDir())
}

// requireNoBloodToolchain hides the toolchain and verifies the hiding worked. On a machine where a
// real blood still answers from a system folder, the toolchain-absent assertions cannot be
// isolated from the real toolchain, so they skip with the reason instead of depending on the
// machine.
func requireNoBloodToolchain(t *testing.T) {
	t.Helper()
	hideBlood(t)
	if dir := bloodGuideDirectory(); dir != "" {
		t.Skipf("a real Blood toolchain is still discoverable at %s despite the isolated PATH; the toolchain-absent assertions cannot run hermetically on this machine", dir)
	}
}

func TestBloodGuideDirectoryOfTheToolchain(t *testing.T) {
	// Both sides are canonical paths: fakeBloodToolchain resolves its root, bloodGuideDirectory
	// resolves the binary.
	guide := fakeBloodToolchain(t, map[string]string{"std.sig": "sig\n"})
	if got := bloodGuideDirectory(); got != guide {
		t.Fatalf("bloodGuideDirectory = %q, want %q", got, guide)
	}
}

// The official installer for Linux and macOS: blood is a link, and the guide is in share/skill next to it. See
// publish in tools/install/install.sh.
func TestBloodGuideDirectoryOfTheOfficialInstall(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the Windows installer uses share\\blood\\skill")
	}
	hideBlood(t)
	home := canon(t, t.TempDir())
	for _, version := range []string{"0.0.24", "0.0.25"} {
		folder := filepath.Join(home, ".blood", "toolchains", "v"+version)
		writeProjectFile(t, folder, "blood", "")
		if err := os.Chmod(filepath.Join(folder, "blood"), 0o755); err != nil {
			t.Fatal(err)
		}
		writeProjectFile(t, folder, "share/skill/std.sig", "fn std.in_"+strings.ReplaceAll(version, ".", "_")+"()\n")
		writeProjectFile(t, folder, "share/skill/.version", version+"\n")
		writeProjectFile(t, folder, "share/skill/references/language.md", "\n`@derive(Eq)`\n")
	}
	link(t, filepath.Join("toolchains", "v0.0.25"), filepath.Join(home, ".blood", "default"))
	link(t, filepath.Join("..", "default", "blood"), filepath.Join(home, ".blood", "bin", "blood"))
	t.Setenv("HOME", home)
	t.Setenv("PATH", filepath.Join(home, ".blood", "bin"))
	toolchain := func(version string) string {
		return filepath.Join(home, ".blood", "toolchains", "v"+version, "share", "skill")
	}
	if got := bloodGuideDirectory(); got != toolchain("0.0.25") {
		t.Errorf("guide = %q", got)
	}
	// A project that chooses a version gets the guide of that version, when it is installed.
	for pin, version := range map[string]string{"0.0.24": "0.0.24", "0.0.25": "0.0.25", "0.0.1": "0.0.25"} {
		root := t.TempDir()
		writeProjectFile(t, root, "package.blood", "Package {\n    name: \"app\"\n    toolchain: \""+pin+"\"\n}\n")
		if got := guideForProject(root); got != toolchain(version) {
			t.Errorf("pin %s: guide = %q", pin, got)
		}
		if items := newIndex(root).namesFor(t.Context(), filepath.Join(root, "main.blood"), nil); len(items) != 1 || items[0].path != filepath.Join(toolchain(version), "std.sig") {
			t.Errorf("pin %s: files = %+v", pin, items)
		}
		if items := Packages(root); len(items) != 1 || items[0].Directory != toolchain(version) || items[0].Version != version {
			t.Errorf("pin %s: libraries = %+v", pin, items)
		}
		found := newBloodDefinitions("blood", root).find(t.Context(), "@derive(Eq)\n", lsp.Position{Character: 3})
		if len(found) != 1 || found[0].URI != lsp.FileURI(filepath.Join(toolchain(version), "references", "language.md")) {
			t.Errorf("pin %s: derive = %+v", pin, found)
		}
	}
}

// A package in /usr/bin has /usr/share/skill next to it, which can belong to anything.
func TestGuideIsRecognisedByItsFiles(t *testing.T) {
	for _, file := range []string{"std.sig", "SKILL.md"} {
		folder := t.TempDir()
		writeProjectFile(t, folder, "share/skill/readme.txt", "another program\n")
		if got := guideIn(folder); got != "" {
			t.Errorf("an unrelated folder is a guide: %q", got)
		}
		writeProjectFile(t, folder, "share/blood/skill/"+file, "")
		if got := guideIn(folder); got != filepath.Join(folder, "share", "blood", "skill") {
			t.Errorf("%s: guide = %q", file, got)
		}
	}
}

func TestBloodGuideDirectoryWithoutTheSkillFolder(t *testing.T) {
	fakeBloodToolchain(t, nil) // the binary is on PATH, but the install tree has no guide folder
	if got := bloodGuideDirectory(); got != "" {
		t.Fatalf("bloodGuideDirectory = %q, want empty", got)
	}
}

func TestBloodGuideDirectoryWithoutBlood(t *testing.T) {
	requireNoBloodToolchain(t)
	if got := bloodGuideDirectory(); got != "" {
		t.Fatalf("bloodGuideDirectory = %q, want empty", got)
	}
}

func TestBloodPackageCacheDefault(t *testing.T) {
	t.Setenv("BLOOD_PKG_CACHE", "")
	want := filepath.Join(os.Getenv("LOCALAPPDATA"), "blood", "cache", "v1", "pkgs")
	if runtime.GOOS != "windows" {
		home, _ := os.UserHomeDir() // the same lookup bloodPackageCache does
		want = filepath.Join(home, ".cache", "blood", "v1", "pkgs")
	}
	if got := bloodPackageCache(); got != want {
		t.Errorf("bloodPackageCache = %q, want %q", got, want)
	}
}

// A lock entry without a name is not a package: it is skipped, and the others still parse.
func TestBloodPackagesSkipsLockEntriesWithoutAName(t *testing.T) {
	root, cache := t.TempDir(), t.TempDir()
	t.Setenv("BLOOD_PKG_CACHE", cache)
	requireNoBloodToolchain(t) // no toolchain: no std package is appended
	hash := strings.Repeat("ab", 32)
	if err := os.Mkdir(filepath.Join(cache, hash), 0o755); err != nil {
		t.Fatal(err)
	}
	writeProjectFile(t, root, "package.blood", "Package {\n    deps: [\n        Dep { name: \"mcp\", source: .Blood }\n    ]\n}\n")
	writeProjectFile(t, root, "package.lock", "Lock {\n  deps: [\n"+
		"    LockedDep {\n      name: \"mcp\"\n      version: \"0.1.0\"\n      hash: \"blake3:"+hash+"\"\n    }\n"+
		"    LockedDep {\n      version: \"9.9.9\"\n      hash: \"blake3:"+strings.Repeat("cd", 32)+"\"\n    }\n"+
		"  ]\n}\n")
	got := Packages(root)
	if len(got) != 1 || got[0].Name != "mcp" || !got[0].Direct || got[0].Version != "0.1.0" ||
		got[0].Directory != filepath.Join(cache, hash) {
		t.Fatalf("packages = %+v", got)
	}
}

// The std of the installed toolchain is listed with the version of its guide folder.
func TestBloodPackagesListsTheToolchainStd(t *testing.T) {
	root := t.TempDir()
	t.Setenv("BLOOD_PKG_CACHE", t.TempDir())
	guide := fakeBloodToolchain(t, map[string]string{".version": "1.2.3\n", "std.sig": "sig\n"})
	writeProjectFile(t, root, "package.blood", "Package {\n    name: \"demo\"\n}\n")
	got := Packages(root)
	if len(got) != 1 {
		t.Fatalf("packages = %+v", got)
	}
	std := got[0]
	if std.Name != "std" || std.Version != "1.2.3" || !std.Toolchain || std.Directory != guide {
		t.Errorf("std = %+v", std)
	}
}
