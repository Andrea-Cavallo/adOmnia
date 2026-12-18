package languagecatalog

import "testing"

func TestNewRegistryRegistersEveryAdapter(t *testing.T) {
	adapters := Adapters()
	registry := NewRegistry()
	if len(registry.All()) != len(adapters) {
		t.Fatalf("registry has %d languages, want %d", len(registry.All()), len(adapters))
	}
	for _, id := range []string{"go", "java", "python", "rust"} {
		if _, ok := registry.Get(id); !ok {
			t.Errorf("language %q not registered", id)
		}
	}
}
