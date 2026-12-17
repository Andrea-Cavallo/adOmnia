package standard

import (
	"slices"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/securityintel"
)

func TestEngineComposesEveryEcosystemAndCache(t *testing.T) {
	directory := t.TempDir()
	engine, cache := Engine(directory, map[string]string{"osv": "http://mirror.invalid/osv"})
	if engine == nil || cache == nil || cache.Dir != directory {
		t.Fatalf("engine=%v cache=%+v", engine, cache)
	}
	ecosystems := engine.Ecosystems()
	for _, want := range securityintel.Ecosystems {
		if !slices.Contains(ecosystems, want) {
			t.Errorf("ecosystem %s is not wired", want)
		}
	}
	if len(ecosystems) != len(securityintel.Ecosystems) {
		t.Fatalf("ecosystems = %v", ecosystems)
	}
}
