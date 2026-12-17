package loadtest

import (
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/httpexec"
)

func TestPresetsAreValid(t *testing.T) {
	presets := Presets()
	if len(presets) < 6 {
		t.Fatalf("presets = %d, want the six built-ins", len(presets))
	}
	for _, preset := range presets {
		scenario := Scenario{Request: &httpexec.HTTPExecRequest{Method: "GET", URL: "http://127.0.0.1/"}, Workload: preset.Workload, Gates: preset.Gates}
		if err := scenario.Validate(); err != nil {
			t.Errorf("preset %s does not validate: %v", preset.ID, err)
		}
		if got, err := PresetByID(preset.Name); err != nil || got.ID != preset.ID {
			t.Errorf("PresetByID(%q) = %v, %v", preset.Name, got.ID, err)
		}
	}
	if _, err := PresetByID("nope"); err == nil {
		t.Fatal("an unknown preset was accepted")
	}
}
