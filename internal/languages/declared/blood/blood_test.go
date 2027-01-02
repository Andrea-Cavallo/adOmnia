package blood

import (
	"reflect"
	"slices"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/language"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/project"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/run"
	"github.com/Andrea-Cavallo/adOmnia/internal/languages/declared"
)

// Capabilities are found by type assertion: a lost method silently removes a feature.
func TestBloodKeepsEveryCapabilityOfANativeRow(t *testing.T) {
	registry := language.NewRegistry()
	if err := registry.Register(New()); err != nil {
		t.Fatal(err)
	}
	registered, _ := registry.Get(ID)
	want := language.Capabilities{Debug: true, Run: true, Tests: true, ProjectDetection: true, Documents: true, LanguageServer: true}
	if got := language.InfoOf(registered); got.Capabilities != want || got.Name != "Blood" {
		t.Errorf("info = %+v", got)
	}
	got := reflect.TypeOf(registered)
	for _, row := range declared.Languages() {
		if row.ID() != "zig" {
			continue
		}
		native := reflect.TypeOf(row)
		for method := range native.Methods() {
			if _, ok := got.MethodByName(method.Name); !ok {
				t.Errorf("method %s is missing", method.Name)
			}
		}
	}
	_, lldb := registered.(language.NativeLLDBDebugger)
	_, units := registered.(language.UnitServers)
	_, suggests := registered.(run.SuggestionProvider)
	_, scans := registered.(language.UnitScanner)
	if !lldb || !units || !suggests || !scans {
		t.Errorf("lldb=%v units=%v suggests=%v scans=%v", lldb, units, suggests, scans)
	}
}

func TestBloodProjectRunsAndServesWithItsOwnCommands(t *testing.T) {
	fakeBloodToolchain(t, nil)
	root := t.TempDir()
	unit := project.Unit{Language: ID, Root: root, Manifest: root + "/package.blood"}
	suggestions := New().(run.SuggestionProvider).Suggest(t.Context(), root, unit)
	if len(suggestions) != 1 || suggestions[0].Title != "Blood · blood run" ||
		suggestions[0].Configuration.Target != "blood" || !slices.Equal(suggestions[0].Configuration.ProgramArguments, []string{"run"}) {
		t.Errorf("suggestions = %+v", suggestions)
	}
	spec, err := New().(language.ServerProvider).ServerSpec(root, t.TempDir())
	if err != nil || spec.Language != ID || spec.Name != "blood" || !slices.Equal(spec.Arguments, []string{"lsp"}) {
		t.Errorf("spec = %+v, %v", spec, err)
	}
	if id, ok := New().(language.DocumentSelector).DocumentLanguageID("src/Main.blood"); !ok || id != ID {
		t.Errorf("document language = %q, %v", id, ok)
	}
}
