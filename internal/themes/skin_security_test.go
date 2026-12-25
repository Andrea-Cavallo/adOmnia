package themes

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSaveSkinToDirectoryRejectsPathTraversal(t *testing.T) {
	tm := NewThemeManager()
	skinsDir := tm.GetSkinsDirectory()
	outside := filepath.Join(filepath.Dir(skinsDir), "outside.json")
	_ = os.Remove(outside)
	t.Cleanup(func() { _ = os.Remove(outside) })

	for _, id := range []string{"../outside", `..\outside`, "/absolute", ".", "..", "nul\x00id"} {
		t.Run(id, func(t *testing.T) {
			theme := validTheme("Traversal")
			theme.ID = id
			if _, err := tm.SaveSkinToDirectory(theme); err == nil || !strings.Contains(err.Error(), "invalid theme id") {
				t.Fatalf("SaveSkinToDirectory(%q) error = %v, want invalid theme id", id, err)
			}
		})
	}
	if _, err := os.Stat(outside); !os.IsNotExist(err) {
		t.Fatalf("traversal created a file outside skins: %v", err)
	}
}

func TestSaveSkinToDirectoryKeepsValidIDInsideSkins(t *testing.T) {
	tm := NewThemeManager()
	theme := validTheme("Valid ID")
	theme.ID = "custom-skin_1.2"
	path, err := tm.SaveSkinToDirectory(theme)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(path) })

	want := filepath.Join(tm.GetSkinsDirectory(), "custom-skin_1.2.json")
	if path != want {
		t.Fatalf("path = %q, want %q", path, want)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("valid skin was not written: %v", err)
	}
}
