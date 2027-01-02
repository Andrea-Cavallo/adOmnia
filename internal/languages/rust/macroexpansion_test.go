package rust

import (
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/sdk"
)

func TestMacroExpansionRefusal(t *testing.T) {
	// The text rust-analyzer 1.97.0 answers for a procedural macro with procMacro.enable off.
	const disabled = "Expansion had errors:\nproc-macro expansion is disabled\n\n"
	cases := []struct {
		name         string
		lowResources bool
		expansion    string
		refused      bool
	}{
		{name: "no macro, normal resources"},
		{name: "no macro, low resources", lowResources: true, refused: true},
		{name: "procedural macro, low resources", lowResources: true, expansion: disabled, refused: true},
		{name: "macro_rules, low resources", lowResources: true, expansion: "n + n\n"},
		{name: "procedural macro, normal resources", expansion: "fn hi() {}"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			if _, err := SetProjectLowResources(root, test.lowResources); err != nil {
				t.Fatal(err)
			}
			got := macroExpansionRefusal(root)(test.expansion)
			if refused := got != ""; refused != test.refused {
				t.Fatalf("refusal = %q", got)
			}
			if test.refused && (!strings.Contains(got, "Procedural macros are off") || !strings.Contains(got, "View > Low-Resource Mode")) {
				t.Fatalf("refusal = %q", got)
			}
		})
	}
}

// rust-analyzer decides on procedural macros while it starts, before it ever asks for workspace/configuration.
func TestServerStartsWithTheProjectSettings(t *testing.T) {
	bin := t.TempDir()
	binary := writeFile(t, bin, sdk.ExecutableName(rustAnalyzerName), "")
	original := lookPath
	lookPath = func(string) (string, error) { return binary, nil }
	defer func() { lookPath = original }()
	root := t.TempDir()
	spec, err := New().UnitServerSpec(root, root, "")
	if err != nil {
		t.Fatal(err)
	}
	// The same spec serves every launch: a server resumed after the option changed starts with the new value.
	for _, lowResources := range []bool{false, true, false} {
		if _, err := SetProjectLowResources(root, lowResources); err != nil {
			t.Fatal(err)
		}
		options, ok := spec.InitializationOptionsAtLaunch().(map[string]any)
		if !ok {
			t.Fatalf("initialization options = %#v", spec.InitializationOptionsAtLaunch())
		}
		if macros, _ := options["procMacro"].(map[string]any); macros["enable"] != !lowResources {
			t.Fatalf("low resources %v: procMacro = %#v", lowResources, options["procMacro"])
		}
	}
}
