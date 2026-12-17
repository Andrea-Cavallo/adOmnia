package loadtest

import (
	_ "embed"
	"encoding/json/v2"
	"fmt"
	"strings"
)

// Preset is a ready workload with its gates, the "thread group templates" of the Performance Lab:
// smoke, average load, stress, spike, soak and breakpoint. The app (Performance Lab), the MCP
// tools and `adomnia stress` all read the same presets.json.
type Preset struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Workload    Workload `json:"workload"`
	Gates       *Gates   `json:"gates,omitempty"`
}

//go:embed presets.json
var presetsJSON []byte

// Presets returns the built-in presets, in the order the lab shows them.
func Presets() []Preset {
	var presets []Preset
	if err := json.Unmarshal(presetsJSON, &presets); err != nil {
		panic(fmt.Sprintf("loadtest: invalid embedded presets.json: %v", err)) // covered by TestPresetsAreValid
	}
	return presets
}

// PresetByID finds a built-in preset by id or name, ignoring case.
func PresetByID(id string) (Preset, error) {
	id = strings.TrimSpace(id)
	var ids []string
	for _, preset := range Presets() {
		if strings.EqualFold(preset.ID, id) || strings.EqualFold(preset.Name, id) {
			return preset, nil
		}
		ids = append(ids, preset.ID)
	}
	return Preset{}, fmt.Errorf("unknown preset %q: use one of %s", id, strings.Join(ids, ", "))
}
