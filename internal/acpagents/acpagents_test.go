package acpagents

import (
	"errors"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/milk"
)

func TestBinary(t *testing.T) {
	spec, ok := Find("opencode")
	if !ok {
		t.Fatal("opencode missing from the catalog")
	}
	missing := func(string) (string, error) { return "", errors.New("no") }
	if _, err := spec.binary("", missing); !errors.Is(err, milk.ErrNotInstalled) {
		t.Fatalf("want ErrNotInstalled, got %v", err)
	}
	if got, _ := spec.binary("/custom/opencode", missing); got != "/custom/opencode" {
		t.Fatalf("custom binary ignored: %q", got)
	}
	if got, _ := spec.binary("", func(name string) (string, error) { return "/bin/" + name, nil }); got != "/bin/opencode" {
		t.Fatalf("PATH lookup: %q", got)
	}
	seen := map[string]bool{}
	for _, s := range Specs {
		if seen[s.ID] {
			t.Fatalf("duplicate id %s", s.ID)
		}
		seen[s.ID] = true
	}
}
