package process

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSubbManagedRegistryAndContainment(t *testing.T) {
	path := filepath.Join(t.TempDir(), "managed.json")
	registry := OpenRegistry(path)
	SetManagedRegistry(registry)
	t.Cleanup(func() { SetManagedRegistry(nil) })

	// Invalid pid is ignored entirely.
	RegisterManagedChild(0, "ignored")
	RegisterManagedChild(-1, "ignored")
	if got := registry.Children(); len(got) != 0 {
		t.Fatalf("invalid pids registered: %v", got)
	}
	// Valid pid is persisted and containment is attempted (OS errors are best-effort).
	RegisterManagedChild(999999999, "ghost.exe")
	children := registry.Children()
	if len(children) != 1 || children[0].PID != 999999999 || children[0].Name != "ghost.exe" {
		t.Fatalf("children = %+v", children)
	}
	reloaded := OpenRegistry(path)
	if len(reloaded.Children()) != 1 {
		t.Fatalf("registry not persisted: %+v", reloaded.Children())
	}
	ReleaseManagedChild(999999999)
	if got := registry.Children(); len(got) != 0 {
		t.Fatalf("child not released: %+v", got)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("registry file should be removed when empty, stat err = %v", err)
	}

	// Without a registry all operations are safe no-ops.
	SetManagedRegistry(nil)
	RegisterManagedChild(1234, "noop")
	ReleaseManagedChild(1234)
}

func TestSubbManagedNilAndSaveErrors(t *testing.T) {
	var nilRegistry *Registry
	nilRegistry.Add(1, "x")
	nilRegistry.Remove(1)
	if nilRegistry.Children() != nil || nilRegistry.Sweep() != nil {
		t.Fatal("nil registry must be inert")
	}
	// A registry without a path still keeps children in memory but skips persistence.
	registry := OpenRegistry("")
	registry.Add(7, "dlv")
	if got := registry.Children(); len(got) != 1 || got[0].PID != 7 {
		t.Fatalf("in-memory registry = %+v", got)
	}
	// Add/Remove on nil receiver are no-ops.
	registry.Remove(999)
	if len(registry.Children()) != 1 {
		t.Fatal("removing unknown pid must keep children")
	}
}
