package swaggerwindow

import (
	"strings"
	"testing"
)

func TestOpenWithoutDesktopFailsCleanly(t *testing.T) {
	var manager *Manager
	if err := manager.Open(); err == nil {
		t.Fatal("nil manager must fail")
	}
	if err := New(nil).Open(); err == nil || !strings.Contains(err.Error(), "desktop runtime") {
		t.Fatalf("missing desktop runtime: %v", err)
	}
}

func TestNewKeepsTheProvidedApp(t *testing.T) {
	manager := New(nil)
	if manager == nil {
		t.Fatal("New must return a manager")
	}
	if manager.app != nil || manager.window != nil {
		t.Fatalf("fresh manager should start empty: %+v", manager)
	}
}
