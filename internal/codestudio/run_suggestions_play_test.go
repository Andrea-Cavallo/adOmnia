package codestudio

import (
	"encoding/json/v2"
	"os"
	"path/filepath"
	"testing"
)

// Il ▶ di ogni unità salva la proposta di avvio: una proposta senza nome (Rust) o cancellata da
// quella di un'altra unità con lo stesso ID rispondeva "nothing to start" / "name cannot be empty".
// ADOMNIA_PLAY_PROJECT prova lo stesso su un progetto reale (es. adomnia-logistics).
func TestEveryUnitRunSuggestionSaves(t *testing.T) {
	root := os.Getenv("ADOMNIA_PLAY_PROJECT")
	if root == "" {
		root = t.TempDir()
		for path, content := range map[string]string{
			"planner/Cargo.toml":     "[package]\nname = \"planner\"\nversion = \"0.1.0\"\n",
			"planner/src/main.rs":    "fn main() {}\n",
			"router/Cargo.toml":      "[package]\nname = \"router\"\nversion = \"0.1.0\"\n",
			"router/src/main.rs":     "fn main() {}\n",
			"billing/CMakeLists.txt": "project(billing)\n",
			"billing/src/main.cpp":   "int main() { return 0; }\n",
			"legacy/go.mod":          "module legacy\n\ngo 1.22\n",
			"legacy/main.go":         "package main\nfunc main() {}\n",
		} {
			full := filepath.Join(root, filepath.FromSlash(path))
			if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	service, id := openSweepSession(t, root, true)
	session, _ := service.session(id)
	suggestions, err := service.GetRunSuggestions(id)
	if err != nil {
		t.Fatal(err)
	}
	started := map[string]bool{}
	for _, suggestion := range suggestions {
		if suggestion.Action != "run" {
			continue
		}
		data, _ := json.Marshal(suggestion.Configuration)
		var config RunConfiguration
		if err := json.Unmarshal(data, &config); err != nil {
			t.Fatal(err)
		}
		config.SessionID = SessionID(id)
		if _, err := service.SaveRunConfiguration(id, config); err != nil {
			t.Errorf("%s: %v", suggestion.Title, err)
			continue
		}
		started[suggestion.UnitRoot] = true
	}
	for _, unit := range session.Project.Units {
		if !started[unit.Root] {
			t.Errorf("%s unit %s has no start for its ▶", unit.Language, unit.Root)
		}
	}
}
