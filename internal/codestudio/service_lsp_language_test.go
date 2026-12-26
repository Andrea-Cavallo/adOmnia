package codestudio

import (
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/idetest"
)

func TestStartLanguageServerExplainsAProjectWithoutGo(t *testing.T) {
	root := t.TempDir()
	idetest.WriteFile(t, root, "Cargo.toml", "[package]\nname = \"demo\"\nversion = \"1.0.0\"\nedition = \"2021\"\n")
	idetest.WriteFile(t, root, "src/main.rs", "fn main() {}\n")
	service := NewService(nil, nil)
	defer service.Shutdown()
	session, err := service.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.StartLanguageServerFromUser(string(session.ID), LanguageServerSettings{}); err == nil || !strings.Contains(err.Error(), "no Go module") {
		t.Fatalf("start = %v", err)
	}
	if _, err := service.RestartLanguageServerFromUser(string(session.ID), LanguageServerSettings{}); err == nil || !strings.Contains(err.Error(), "no Go module") {
		t.Fatalf("restart = %v", err)
	}
}
