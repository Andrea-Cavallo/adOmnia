//go:build windows

package nativeicon

import (
	"strings"
	"testing"
)

func TestSubbValidationErrorPaths(t *testing.T) {
	if err := Apply(nil, "sepia"); err == nil || !strings.Contains(err.Error(), "invalid") {
		t.Fatalf("Apply invalid mode = %v", err)
	}
	if err := ApplyPalette(nil, "sepia", "#F3C600"); err == nil {
		t.Fatal("ApplyPalette invalid mode must fail")
	}
	if err := ApplyPalette(nil, "dark", "not-a-color"); err == nil {
		t.Fatal("ApplyPalette invalid accent must fail")
	}
	if _, err := iconsForMode("sepia"); err == nil {
		t.Fatal("iconsForMode invalid mode must fail")
	}
	if err := setWindowMode(0, "sepia"); err == nil {
		t.Fatal("setWindowMode invalid mode must fail")
	}
	if _, err := loadPalettePair("sepia", "#F3C600"); err == nil {
		t.Fatal("loadPalettePair invalid mode must fail")
	}
	if _, err := loadPalettePair("dark", "bad"); err == nil {
		t.Fatal("loadPalettePair invalid accent must fail")
	}
}
