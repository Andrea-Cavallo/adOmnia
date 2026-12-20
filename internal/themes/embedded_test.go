package themes

import "testing"

func TestLoadEmbeddedThemeFallsBackOnInvalidJSON(t *testing.T) {
	got := loadEmbeddedTheme([]byte(`{`), Theme{ID: "fallback", Name: "Fallback"})
	if got.ID != "fallback" || got.Name != "Fallback" {
		t.Fatalf("fallback theme = %#v", got)
	}
}
