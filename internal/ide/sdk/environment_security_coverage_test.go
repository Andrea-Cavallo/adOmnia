package sdk

import (
	"maps"
	"strings"
	"testing"
)

func TestSSHLanguagesURLCredentialsCoverOpaqueAndMalformedForms(t *testing.T) {
	for value, want := range map[string]bool{
		"jdbc:user:pass@host/db":  true,
		"://user:pass@host/db":    true,
		"//user:pass@host/db":     true,
		"mailto:user@example.com": false,
		"https://proxy.example":   false,
		"ordinary configuration":  false,
	} {
		if got := HasURLCredentials(value); got != want {
			t.Errorf("HasURLCredentials(%q) = %v, want %v", value, got, want)
		}
	}
}

func TestSSHLanguagesPersistableEnvironmentDropsOpaqueCredentials(t *testing.T) {
	got := PersistableEnvironment(map[string]string{
		"JDBC":   "jdbc:user:pass@host/db",
		"BROKEN": "://user:pass@host/db",
		"SAFE":   "https://proxy.example",
	})
	want := map[string]string{"SAFE": "https://proxy.example"}
	if !maps.Equal(got, want) {
		t.Fatalf("PersistableEnvironment = %v, want %v", got, want)
	}
}

func TestSSHLanguagesRedactURLListMasksOpaqueCredentials(t *testing.T) {
	got := RedactURLList("jdbc:user:pass@host/db,://other:secret@host/db")
	if strings.Contains(got, "pass") || strings.Contains(got, "secret") {
		t.Fatalf("credentials leaked: %q", got)
	}
	if !strings.Contains(got, "host/db") {
		t.Fatalf("non-secret URL content was lost: %q", got)
	}
}
