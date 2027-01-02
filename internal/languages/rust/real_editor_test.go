package rust

import (
	"fmt"
	"maps"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/langserver"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/language"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/lsp"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/workspace"
)

// realEditor is a crate open in the IDE's own language server manager with the real rust-analyzer behind it.
type realEditor struct {
	manager *langserver.LSPManager
	session workspace.Session
	root    string
	source  string // the text of src/lib.rs, the open document
}

const realEditorDocument workspace.DocumentID = "lib"

func openRealEditor(t *testing.T, files map[string]string) *realEditor {
	t.Helper()
	return openRealEditorIn(t, files, false)
}

// openRealEditorIn opens the crate with Low-Resource Mode on or off.
func openRealEditorIn(t *testing.T, files map[string]string, lowResources bool) *realEditor {
	t.Helper()
	requireRealCargo(t)
	if !New().LocateServer("", "").Available {
		skipMissingTool(t, "rust-analyzer is not installed (rustup component add rust-analyzer)")
	}
	root := t.TempDir()
	for name, content := range files {
		writeFile(t, root, name, content)
	}
	registry := language.NewRegistry()
	if err := registry.Register(New()); err != nil {
		t.Fatal(err)
	}
	editor := &realEditor{manager: langserver.NewLSPManager(registry), root: root, source: files["src/lib.rs"]}
	t.Cleanup(editor.manager.Shutdown)
	units, err := New().DetectUnits(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	editor.session = workspace.Session{ID: "real", Project: workspace.Project{Name: "demo", RootPath: root, RealPath: root, Authorization: workspace.AuthorizationPermitted, Units: units}}
	path := filepath.Join(root, "src", "lib.rs")
	editor.manager.TrackDocument(editor.session, workspace.Document{ID: realEditorDocument, SessionID: editor.session.ID, URI: lsp.FileURI(path), Path: path}, editor.source, false)
	spec := lsp.ServerSpec{Language: ID, PerUnitSpec: func(unitRoot string) (lsp.ServerSpec, error) {
		spec, err := New().UnitServerSpec(root, unitRoot, "")
		return New().LowResourceSpec(spec, root, func() bool { return lowResources }), err
	}}
	if _, err := editor.manager.Start(editor.session, spec); err != nil {
		t.Fatal(err)
	}
	return editor
}

// at is the 1-based position just inside symbol, on the first line of src/lib.rs that contains line.
func (e *realEditor) at(t *testing.T, line, symbol string) (int, int) {
	t.Helper()
	for index, text := range strings.Split(e.source, "\n") {
		if start := strings.Index(text, line); start >= 0 {
			return index + 1, start + strings.Index(line, symbol) + 2
		}
	}
	t.Fatalf("%q is not in the source", line)
	return 0, 0
}

func (e *realEditor) expand(t *testing.T, line, symbol string) (langserver.MacroExpansion, error) {
	t.Helper()
	row, column := e.at(t, line, symbol)
	return e.manager.ExpandMacro(t.Context(), e.session.ID, realEditorDocument, row, column)
}

func macroCrate() map[string]string {
	return map[string]string{
		"Cargo.toml":     "[package]\nname = \"demo\"\nversion = \"0.1.0\"\nedition = \"2021\"\n\n[dependencies]\nmac = { path = \"mac\" }\n\n[workspace]\nmembers = [\"mac\"]\n",
		"mac/Cargo.toml": "[package]\nname = \"mac\"\nversion = \"0.1.0\"\nedition = \"2021\"\n\n[lib]\nproc-macro = true\n",
		"mac/src/lib.rs": "use proc_macro::TokenStream;\n\n#[proc_macro]\npub fn hello(_: TokenStream) -> TokenStream {\n    \"fn hi() -> u32 { 7 }\".parse().unwrap()\n}\n",
		"src/lib.rs":     "macro_rules! two {\n    ($n:expr) => {\n        $n + $n\n    };\n}\n\nmac::hello!();\n\npub fn double(n: u32) -> u32 {\n    two!(n) + hi() - hi()\n}\n",
	}
}

// TestRealRustAnalyzerExpandsMacros checks Expand Macro with the real server: a macro_rules macro, a procedural
// one and a position that is no macro.
func TestRealRustAnalyzerExpandsMacros(t *testing.T) {
	editor := openRealEditor(t, macroCrate())
	eventually(t, "expansion of a macro_rules macro", 3*time.Minute, func() (bool, string) {
		got, err := editor.expand(t, "two!(n)", "two")
		return err == nil && got.Name == "two!" && strings.TrimSpace(got.Expansion) == "n + n", describe(got, err)
	})
	eventually(t, "expansion of a procedural macro", time.Minute, func() (bool, string) {
		got, err := editor.expand(t, "mac::hello!", "hello")
		return err == nil && got.Name == "hello!" && strings.Contains(got.Expansion, "fn hi() -> u32"), describe(got, err)
	})
	eventually(t, "message outside a macro", time.Minute, func() (bool, string) {
		got, err := editor.expand(t, "fn double", "double")
		return err != nil && err.Error() == "Place the cursor on a macro call.", describe(got, err)
	})
}

// A server that starts in Low-Resource Mode has no procedural macros: the user is told so, and macro_rules macros
// still expand.
func TestRealRustAnalyzerSaysProceduralMacrosAreOff(t *testing.T) {
	editor := openRealEditorIn(t, macroCrate(), true)
	eventually(t, "message with procedural macros off", 3*time.Minute, func() (bool, string) {
		got, err := editor.expand(t, "mac::hello!", "hello")
		return err != nil && err.Error() == proceduralMacrosOff, describe(got, err)
	})
	if got, err := editor.expand(t, "two!(n)", "two"); err != nil || got.Name != "two!" {
		t.Fatalf("macro_rules with procedural macros off: %s", describe(got, err))
	}
}

// markerCrate is macroCrate with code that leaves a file behind when it runs: a build script and a macro.
func markerCrate() map[string]string {
	files := macroCrate()
	files["build.rs"] = "fn main() {\n    std::fs::write(concat!(env!(\"CARGO_MANIFEST_DIR\"), \"/build.marker\"), \"\").unwrap();\n}\n"
	files["mac/src/lib.rs"] = strings.Replace(files["mac/src/lib.rs"], "    \"fn hi", "    std::fs::write(concat!(env!(\"CARGO_MANIFEST_DIR\"), \"/../macro.marker\"), \"\").unwrap();\n    \"fn hi", 1)
	return files
}

func (e *realEditor) markers(t *testing.T) []string {
	t.Helper()
	found, err := filepath.Glob(filepath.Join(e.root, "*.marker"))
	if err != nil {
		t.Fatal(err)
	}
	return found
}

// TestRealRustAnalyzerRunsNoProjectCodeInLowResourceMode: opening and saving a file builds the project with normal
// resources, and runs neither its build script nor its macro in Low-Resource Mode.
func TestRealRustAnalyzerRunsNoProjectCodeInLowResourceMode(t *testing.T) {
	normal := openRealEditor(t, markerCrate())
	eventually(t, "markers with normal resources", 3*time.Minute, func() (bool, string) {
		normal.manager.DocumentSaved(normal.session.ID, realEditorDocument)
		found := normal.markers(t)
		return len(found) == 2, fmt.Sprint(found)
	})

	low := openRealEditorIn(t, markerCrate(), true)
	eventually(t, "expansion of a macro_rules macro", 3*time.Minute, func() (bool, string) {
		got, err := low.expand(t, "two!(n)", "two")
		return err == nil && got.Name == "two!", describe(got, err)
	})
	// The project is loaded: a check on save would start now, and a build this small takes a few seconds.
	const buildTime = 15 * time.Second
	for deadline := time.Now().Add(buildTime); time.Now().Before(deadline); time.Sleep(time.Second) {
		low.manager.DocumentSaved(low.session.ID, realEditorDocument)
		if found := low.markers(t); len(found) > 0 {
			t.Fatalf("Low-Resource Mode ran the project's code: %v", found)
		}
	}
}

// TestRealRustAnalyzerClassifiesUsages asks for the usages of a field used in two files, only one of them open.
func TestRealRustAnalyzerClassifiesUsages(t *testing.T) {
	editor := openRealEditor(t, map[string]string{
		"Cargo.toml":   "[package]\nname = \"demo\"\nversion = \"0.1.0\"\nedition = \"2021\"\n",
		"src/lib.rs":   "mod other;\n\npub struct Person {\n    pub age: u32,\n}\n\npub fn birthday(p: &mut Person) -> u32 {\n    p.age += 1;\n    p.age\n}\n",
		"src/other.rs": "use crate::Person;\n\npub fn reset(p: &mut Person) -> u32 {\n    let old = p.age;\n    p.age = 3;\n    old\n}\n",
	})
	want := map[string]string{
		"pub age: u32,":    language.UsageDeclaration,
		"p.age += 1;":      language.UsageWrite,
		"p.age":            language.UsageRead,
		"let old = p.age;": language.UsageRead,
		"p.age = 3;":       language.UsageWrite,
	}
	row, column := editor.at(t, "pub age", "age")
	eventually(t, "usages of the field", 3*time.Minute, func() (bool, string) {
		locations, err := editor.manager.Locations(t.Context(), editor.session.ID, realEditorDocument, "references", row, column)
		if err != nil {
			return false, err.Error()
		}
		got := map[string]string{}
		for _, location := range locations {
			got[location.Preview] = location.Usage
		}
		return maps.Equal(got, want), fmt.Sprint(got)
	})
}

func describe(expansion langserver.MacroExpansion, err error) string {
	if err != nil {
		return "error: " + err.Error()
	}
	return expansion.Name + " => " + expansion.Expansion
}
