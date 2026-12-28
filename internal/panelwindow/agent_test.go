package panelwindow

import (
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func TestSavedPlaceOnAGoneMonitorIsRefused(t *testing.T) {
	left := &application.Screen{WorkArea: application.Rect{Width: 1920, Height: 1040}}
	right := &application.Screen{WorkArea: application.Rect{X: 1920, Width: 1920, Height: 1040}}
	place := application.Rect{X: 2100, Y: 100, Width: 800, Height: 600}
	if !onScreen(place, []*application.Screen{left, right}) {
		t.Error("the second monitor is connected")
	}
	if onScreen(place, []*application.Screen{left}) {
		t.Error("the second monitor is gone")
	}
}

func TestAgentWindowKeyRefusesUnsafeIDs(t *testing.T) {
	if _, err := AgentWindowKey("a&window=panel", AgentTerminal); err == nil {
		t.Error("unsafe id accepted")
	}
	if _, err := AgentWindowKey("a1", "settings"); err == nil {
		t.Error("unknown view accepted")
	}
}
