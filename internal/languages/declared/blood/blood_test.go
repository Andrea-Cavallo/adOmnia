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
	rows := declared.Languages()
	zig := slices.IndexFunc(rows, func(row language.Language) bool { return row.ID() == "zig" })
	if zig < 0 {
		t.Fatal("no zig row to compare against")
	}
	for method := range reflect.TypeOf(rows[zig]).Methods() {
		if _, ok := got.MethodByName(method.Name); !ok {
			t.Errorf("method %s is missing", method.Name)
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
	if len(suggestions) != 1 {
		t.Fatalf("suggestions = %+v", suggestions)
	}
	s := suggestions[0]
	if s.ID != ID+"|"+root+"|run" || s.Language != ID || s.Action != "run" || s.UnitRoot != root {
		t.Errorf("suggestion = %+v", s)
	}
	if s.Title != "Blood · blood run" {
		t.Errorf("title = %q", s.Title)
	}
	c := s.Configuration
	if c.Language != ID || c.Name != "blood run" || c.Kind != "command" || c.Target != "blood" ||
		!slices.Equal(c.ProgramArguments, []string{"run"}) || len(c.LanguageOptions) != 0 {
		t.Errorf("configuration = %+v", c)
	}
	spec, err := New().(language.ServerProvider).ServerSpec(root, t.TempDir())
	if err != nil || spec.Language != ID || spec.Name != "blood" || !slices.Equal(spec.Arguments, []string{"lsp"}) {
		t.Errorf("spec = %+v, %v", spec, err)
	}
	if id, ok := New().(language.DocumentSelector).DocumentLanguageID("src/Main.blood"); !ok || id != ID {
		t.Errorf("document language = %q, %v", id, ok)
	}
}
