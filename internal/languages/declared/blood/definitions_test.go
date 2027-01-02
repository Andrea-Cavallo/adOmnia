package blood

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/language"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/lsp"
)

// TestMain doubles as the fake `blood --json show <symbol>` of the definition tests: the source
// lookup runs the binary it is given with exactly those arguments, and the test binary answers
// them itself before the testing flags are parsed, so no Blood toolchain is needed and the tests
// run the same on Windows, Linux and macOS. Both the environment marker and the arguments must
// match: the marker alone never reroutes a normal test run, and the arguments alone never turn an
// accidental invocation into a silent helper (a child without the marker fails loudly instead).
func TestMain(m *testing.M) {
	if os.Getenv(bloodHelperEnv) == "1" && len(os.Args) > 3 && os.Args[1] == "--json" && os.Args[2] == "show" {
		if os.Args[3] == "--callers" {
			os.Exit(fakeBloodCallers(os.Args[1:]))
		}
		os.Exit(fakeBloodShow(os.Args[3]))
	}
	os.Exit(m.Run())
}

// bloodHelperEnv marks the child processes that must answer as `blood --json show`. The tests set
// it with t.Setenv and the child inherits it.
const bloodHelperEnv = "ADOMNIA_BLOOD_SHOW_HELPER"

// fakeBloodShow is what `blood --json show` prints for the symbols of the tests, keyed by name.
func fakeBloodShow(symbol string) int {
	switch symbol {
	case "std.Json":
		fmt.Println(`{"ok":true,"text":"namespace std\n\npub struct Json {\n    value: str\n}"}`)
		return 0
	case "std.Eq":
		fmt.Println(`{"ok":true,"text":"namespace std\n\npub trait Eq {\n    fn eq(self, other: Self) -> bool\n}"}`)
		return 0
	case "std.Gone":
		// A missing symbol exits with an error and still prints its JSON.
		fmt.Println(`{"ok":false,"error":"not_found"}`)
		return 1
	case "std.Broken":
		fmt.Println(`{"ok":false,"error":"internal_error"}`)
		return 1
	case "std.Garbage":
		fmt.Println(`not json at all`)
		return 0
	default:
		fmt.Println(`{"ok":false,"error":"not_found"}`)
		return 1
	}
}

// testBinary is the test executable itself as an absolute path: the helper children run it as the
// fake blood toolchain. os.Executable, not os.Args[0], so the path is absolute on every platform.
func testBinary(t *testing.T) string {
	t.Helper()
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return binary
}

// newTestBloodDefinitions returns definitions rooted in a temp folder that run the test binary
// itself as the blood toolchain. The helper marker is set here so every lookup child inherits it.
func newTestBloodDefinitions(t *testing.T) *bloodDefinitions {
	t.Helper()
	t.Setenv(bloodHelperEnv, "1")
	return &bloodDefinitions{binary: testBinary(t), folder: t.TempDir(), known: map[string]string{}}
}

func TestBloodDefinitionFindsTheStdSource(t *testing.T) {
	d := newTestBloodDefinitions(t)
	text := "let x = std.Json.parse(s)\n"
	got := d.find(t.Context(), text, lsp.Position{Line: 0, Character: 12})
	if len(got) != 1 {
		t.Fatalf("locations = %+v", got)
	}
	file := filepath.Join(d.folder, "std.Json.blood")
	if got[0].URI != lsp.FileURI(file) {
		t.Errorf("uri = %q, want %q", got[0].URI, lsp.FileURI(file))
	}
	// "pub struct Json {" puts the name at line 2, columns 11-15 of the written source.
	wantRange := lsp.Range{Start: lsp.Position{Line: 2, Character: 11}, End: lsp.Position{Line: 2, Character: 15}}
	if got[0].Range != wantRange {
		t.Errorf("range = %+v, want %+v", got[0].Range, wantRange)
	}
	// The lookup prepared the empty package `blood show` needs and cached the written source.
	for _, name := range []string{"package.blood", "src/main.blood", "std.Json.blood"} {
		if _, err := os.Stat(filepath.Join(d.folder, filepath.FromSlash(name))); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	if d.known["std.Json"] != file {
		t.Errorf("known = %+v", d.known)
	}
	// A second lookup answers from the cache, without running the toolchain again.
	again := d.find(t.Context(), text, lsp.Position{Line: 0, Character: 12})
	if len(again) != 1 || again[0] != got[0] {
		t.Errorf("cached lookup = %+v", again)
	}
}

// A capitalized name is a prelude type: the toolchain is asked for std.<Name>.
func TestBloodDefinitionPreludeType(t *testing.T) {
	d := newTestBloodDefinitions(t)
	got := d.find(t.Context(), "fn f(x: Eq) -> bool\n", lsp.Position{Line: 0, Character: 8})
	if len(got) != 1 {
		t.Fatalf("locations = %+v", got)
	}
	file := filepath.Join(d.folder, "std.Eq.blood")
	if got[0].URI != lsp.FileURI(file) {
		t.Errorf("uri = %q, want %q", got[0].URI, lsp.FileURI(file))
	}
	// "pub trait Eq {" puts the name at line 2, columns 10-12.
	wantRange := lsp.Range{Start: lsp.Position{Line: 2, Character: 10}, End: lsp.Position{Line: 2, Character: 12}}
	if got[0].Range != wantRange {
		t.Errorf("range = %+v, want %+v", got[0].Range, wantRange)
	}
}

func TestBloodDefinitionMisses(t *testing.T) {
	d := newTestBloodDefinitions(t)
	// A lowercase name outside the std roots has no candidate at all.
	if got := d.find(t.Context(), "json.parse(s)\n", lsp.Position{Line: 0, Character: 2}); got != nil {
		t.Errorf("lowercase symbol = %+v", got)
	}
	// A std symbol the toolchain does not know is answered once and remembered as empty.
	if got := d.find(t.Context(), "std.Gone\n", lsp.Position{Line: 0, Character: 5}); got != nil {
		t.Errorf("unknown std symbol = %+v", got)
	}
	if known, ok := d.known["std.Gone"]; !ok || known != "" {
		t.Errorf("known = %+v, want a cached empty answer", d.known)
	}
	if got := d.find(t.Context(), "std.Gone\n", lsp.Position{Line: 0, Character: 5}); got != nil {
		t.Errorf("cached unknown symbol = %+v", got)
	}
	// A position past the end of the document has no symbol.
	if got := d.find(t.Context(), "namespace x\n", lsp.Position{Line: 4, Character: 0}); got != nil {
		t.Errorf("past-the-end position = %+v", got)
	}
}

// @derive is part of the language, not of the server: the definition is the reference paragraph.
func TestBloodDefinitionDeriveAttribute(t *testing.T) {
	guide := fakeBloodToolchain(t, map[string]string{"references/language.md": "Traits\n\n`@derive(Eq)` derivable.\n"})
	d := newTestBloodDefinitions(t)
	got := d.find(t.Context(), "@derive(Eq)\n", lsp.Position{Line: 0, Character: 3})
	if len(got) != 1 {
		t.Fatalf("locations = %+v", got)
	}
	if want := lsp.FileURI(filepath.Join(guide, "references", "language.md")); got[0].URI != want {
		t.Errorf("uri = %q, want %q", got[0].URI, want)
	}
}

func TestBloodSourceFailures(t *testing.T) {
	t.Run("garbage output is not cached", func(t *testing.T) {
		d := newTestBloodDefinitions(t)
		if got := d.source(t.Context(), "std.Garbage"); got != "" {
			t.Fatalf("source = %q", got)
		}
		if _, ok := d.known["std.Garbage"]; ok {
			t.Error("a failed lookup must be asked again")
		}
	})
	t.Run("toolchain error is not cached", func(t *testing.T) {
		d := newTestBloodDefinitions(t)
		if got := d.source(t.Context(), "std.Broken"); got != "" {
			t.Fatalf("source = %q", got)
		}
		if _, ok := d.known["std.Broken"]; ok {
			t.Error("an internal error must be asked again")
		}
	})
	t.Run("unknown symbol is cached as empty", func(t *testing.T) {
		d := newTestBloodDefinitions(t)
		if got := d.source(t.Context(), "std.Gone"); got != "" {
			t.Fatalf("source = %q", got)
		}
		if known, ok := d.known["std.Gone"]; !ok || known != "" {
			t.Errorf("known = %+v", d.known)
		}
	})
	t.Run("unwritable source file", func(t *testing.T) {
		d := newTestBloodDefinitions(t)
		// A directory where the source file should go makes the write fail.
		if err := os.Mkdir(filepath.Join(d.folder, "std.Json.blood"), 0o755); err != nil {
			t.Fatal(err)
		}
		if got := d.source(t.Context(), "std.Json"); got != "" {
			t.Fatalf("source = %q", got)
		}
		if _, ok := d.known["std.Json"]; ok {
			t.Error("a failed write must be asked again")
		}
	})
	t.Run("unpreparable folder", func(t *testing.T) {
		blocker := filepath.Join(t.TempDir(), "blocker")
		if err := os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		d := &bloodDefinitions{binary: testBinary(t), folder: filepath.Join(blocker, "sub"), known: map[string]string{}}
		if got := d.source(t.Context(), "std.Json"); got != "" {
			t.Fatalf("source = %q", got)
		}
	})
	t.Run("unwritable manifest", func(t *testing.T) {
		d := newTestBloodDefinitions(t)
		if err := os.Mkdir(filepath.Join(d.folder, "package.blood"), 0o755); err != nil {
			t.Fatal(err)
		}
		if got := d.source(t.Context(), "std.Json"); got != "" {
			t.Fatalf("source = %q", got)
		}
	})
}

func TestBloodDeclarationRange(t *testing.T) {
	root := t.TempDir()
	writeProjectFile(t, root, "sample.blood", "namespace shop\n\npub struct Cart {\n    items: u32\n}\n")
	// "pub struct Cart {" puts the name at line 2, columns 11-15.
	want := lsp.Range{Start: lsp.Position{Line: 2, Character: 11}, End: lsp.Position{Line: 2, Character: 15}}
	if got := bloodDeclarationRange(filepath.Join(root, "sample.blood")); got != want {
		t.Errorf("range = %+v, want %+v", got, want)
	}
	// No declaration: the empty range opens the first line.
	writeProjectFile(t, root, "empty.blood", "namespace shop\n")
	if got := bloodDeclarationRange(filepath.Join(root, "empty.blood")); got != (lsp.Range{}) {
		t.Errorf("range = %+v, want empty", got)
	}
	// An unreadable file behaves the same.
	if got := bloodDeclarationRange(filepath.Join(root, "missing.blood")); got != (lsp.Range{}) {
		t.Errorf("range = %+v, want empty", got)
	}
}

func TestBloodDeriveReference(t *testing.T) {
	t.Run("points at the derive paragraph", func(t *testing.T) {
		guide := fakeBloodToolchain(t, map[string]string{
			"references/language.md": "Traits\n\n`@derive(Eq, Show)` lists what derives.\n",
		})
		got := bloodDeriveReference(t.TempDir())
		if len(got) != 1 {
			t.Fatalf("locations = %+v", got)
		}
		file := filepath.Join(guide, "references", "language.md")
		if got[0].URI != lsp.FileURI(file) {
			t.Errorf("uri = %q, want %q", got[0].URI, lsp.FileURI(file))
		}
		// The range covers the "@derive" word of the marker line.
		want := lsp.Range{Start: lsp.Position{Line: 2, Character: 1}, End: lsp.Position{Line: 2, Character: 8}}
		if got[0].Range != want {
			t.Errorf("range = %+v, want %+v", got[0].Range, want)
		}
	})
	t.Run("no reference without the marker", func(t *testing.T) {
		fakeBloodToolchain(t, map[string]string{"references/language.md": "Traits\n\nNothing here.\n"})
		if got := bloodDeriveReference(t.TempDir()); got != nil {
			t.Errorf("locations = %+v", got)
		}
	})
	t.Run("no reference when the file is missing", func(t *testing.T) {
		fakeBloodToolchain(t, map[string]string{"SKILL.md": "guide\n"})
		if got := bloodDeriveReference(t.TempDir()); got != nil {
			t.Errorf("locations = %+v", got)
		}
	})
	t.Run("no reference without a toolchain", func(t *testing.T) {
		requireNoBloodToolchain(t)
		if got := bloodDeriveReference(t.TempDir()); got != nil {
			t.Errorf("locations = %+v", got)
		}
	})
}

func TestNewBloodDefinitionsFolder(t *testing.T) {
	d := newBloodDefinitions("blood", "")
	// The same base newBloodDefinitions computes, so the assertion holds on every machine.
	base, err := os.UserCacheDir()
	if err != nil {
		base = os.TempDir()
	}
	if d.binary != "blood" || d.folder != filepath.Join(base, "adomnia", "virtual", "blood") || d.known == nil {
		t.Errorf("definitions = %+v", d)
	}
	// Without a cache directory the temp folder is used. Emptying the variables of both
	// platforms keeps the test hermetic on Windows and on Linux.
	t.Setenv("LocalAppData", "")
	t.Setenv("XDG_CACHE_HOME", "")
	t.Setenv("HOME", "")
	if d := newBloodDefinitions("blood", ""); d.folder != filepath.Join(os.TempDir(), "adomnia", "virtual", "blood") {
		t.Errorf("folder = %q", d.folder)
	}
}

// The Blood adapter hands the std definition fallback to the language server spec.
func TestBloodAdapterWiresTheDefinitionFallback(t *testing.T) {
	fakeBloodToolchain(t, nil)
	root := t.TempDir()
	for name, spec := range map[string]func() (lsp.ServerSpec, error){
		"project": func() (lsp.ServerSpec, error) { return New().(language.ServerProvider).ServerSpec(root, t.TempDir()) },
		"unit": func() (lsp.ServerSpec, error) {
			return New().(language.UnitServers).UnitServerSpec(root, root, t.TempDir())
		},
	} {
		got, err := spec()
		if err != nil {
			t.Fatal(err)
		}
		if got.DefinitionFallback == nil {
			t.Fatalf("%s: the Blood adapter must wire the std definition fallback", name)
		}
		// A position without a symbol answers nothing and starts no process.
		if locations := got.DefinitionFallback(t.Context(), "namespace x\n", lsp.Position{Line: 3, Character: 0}); locations != nil {
			t.Errorf("%s: fallback = %+v", name, locations)
		}
	}
}
