//go:build windows

package process

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestSubbInterruptAndHelperPath(t *testing.T) {
	if err := Interrupt(0, ""); err == nil || !strings.Contains(err.Error(), "not available") {
		t.Fatalf("empty helper = %v", err)
	}
	if err := Interrupt(0, filepath.Join(t.TempDir(), "missing-helper.exe")); err == nil {
		t.Fatal("missing helper must fail")
	}
	helper := InterruptHelperPath()
	if helper == "" || !strings.Contains(helper, "ctrlbreak") {
		t.Fatalf("InterruptHelperPath = %q", helper)
	}
}
