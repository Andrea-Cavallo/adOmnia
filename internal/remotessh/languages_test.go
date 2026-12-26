package remotessh

import (
	"encoding/json/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/codestudio"
)

// Every language tool of P6 is callable, and none of them runs anything before the folder is trusted.
func TestLanguageToolsNeedTrust(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "main.py"), []byte("print(1)\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	service := codestudio.NewService(&MemoryStore{}, nil)
	defer service.Shutdown()
	dispatcher := NewDispatcher(service)
	opened, err := service.OpenProject(dir)
	if err != nil {
		t.Fatal(err)
	}
	for method := range languageTools {
		if !slices.Contains(SessionMethods, method) {
			t.Errorf("%s is not in SessionMethods", method)
		}
		// The session is the first argument, or the sessionId of the request: trust is checked before the rest.
		for _, first := range []any{string(opened.ID), map[string]any{"sessionId": string(opened.ID)}} {
			payload, err := json.Marshal(map[string]any{"args": []any{first}})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := dispatcher.Invoke(t.Context(), method, payload); err == nil || !strings.Contains(err.Error(), "trust this remote folder") {
				t.Errorf("%s in an untrusted folder: %v", method, err)
			}
		}
	}
}

func TestLoginEnvironmentKeepsLanguageHomes(t *testing.T) {
	output := loginEnvMark + "\nPATH=/usr/bin\nJAVA_HOME=/opt/jdk\nCARGO_HOME=/opt/cargo\nRUSTUP_HOME=/opt/rustup\nSECRET_TOKEN=x\n" + loginEnvMark + "\n"
	values := parseLoginEnvironment(output)
	for name, want := range map[string]string{"JAVA_HOME": "/opt/jdk", "CARGO_HOME": "/opt/cargo", "RUSTUP_HOME": "/opt/rustup", "SECRET_TOKEN": ""} {
		if values[name] != want {
			t.Errorf("%s = %q, want %q", name, values[name], want)
		}
	}
}
