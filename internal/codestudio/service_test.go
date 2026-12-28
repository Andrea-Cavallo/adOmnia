package codestudio

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/language"
	"github.com/Andrea-Cavallo/adOmnia/internal/languages/golang"
	"github.com/Andrea-Cavallo/adOmnia/internal/languages/java"
	"github.com/Andrea-Cavallo/adOmnia/internal/languages/python"
	"github.com/Andrea-Cavallo/adOmnia/internal/languages/rust"
	"github.com/Andrea-Cavallo/adOmnia/internal/languages/web"
)

type memoryStore struct {
	mu   sync.Mutex
	data []byte
}

func (s *memoryStore) Load() ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]byte(nil), s.data...), nil
}

func (s *memoryStore) Save(data []byte) error {
	s.mu.Lock()
	s.data = append([]byte(nil), data...)
	s.mu.Unlock()
	return nil
}

func TestServicePersistsAuthorizationWithoutExecutingProject(t *testing.T) {
	root := t.TempDir()
	marker := filepath.Join(root, "must-not-exist")
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example.test/service\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "main.go"), []byte("package main\n// execution would create must-not-exist\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	store := &memoryStore{}
	var events []EventEnvelope
	service := NewService(store, func(event EventEnvelope) { events = append(events, event) })
	t.Cleanup(service.Shutdown)
	session, err := service.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("opening the project produced an unexpected marker: %v", err)
	}
	if len(events) != 1 || events[0].Type != "session.opened" || events[0].SessionID != session.ID || events[0].Sequence != 1 {
		t.Fatalf("unexpected open event: %#v", events)
	}

	authorized, err := service.SetToolAuthorization(string(session.ID), true)
	if err != nil {
		t.Fatal(err)
	}
	if authorized.Project.Authorization != AuthorizationPermitted {
		t.Fatalf("authorization = %q", authorized.Project.Authorization)
	}
	if len(events) != 2 || events[1].Sequence != 2 || events[1].SessionID != session.ID {
		t.Fatalf("unexpected authorization event: %#v", events)
	}

	restored := NewService(store, nil)
	t.Cleanup(restored.Shutdown)
	sessions, err := restored.ListSessions()
	if err != nil {
		t.Fatal(err)
	}
	if len(sessions) != 1 || sessions[0].Project.Authorization != AuthorizationPermitted {
		t.Fatalf("unexpected restored sessions: %#v", sessions)
	}
}

func TestPersistenceRejectsFutureSchema(t *testing.T) {
	store := &memoryStore{data: []byte(`{"version":999,"sessions":[]}`)}
	service := NewService(store, nil)
	t.Cleanup(service.Shutdown)
	if _, err := service.ListSessions(); err == nil {
		t.Fatal("expected future schema to be rejected")
	}
}

func TestRunPathsStayInsideProjectAndMetadataOmitsSensitiveValues(t *testing.T) {
	root := t.TempDir()
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	session, err := service.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = service.SetToolAuthorization(string(session.ID), true); err != nil {
		t.Fatal(err)
	}
	if _, err = service.StartRun(RunRequest{SessionID: session.ID, Kind: "build", Target: "../outside"}); err == nil {
		t.Fatal("target esterno accettato")
	}
	if _, err = service.StartRun(RunRequest{SessionID: session.ID, Kind: "build", Target: ".", GoArguments: []string{"-o", "../outside.exe"}}); err == nil {
		t.Fatal("output esterno accettato")
	}
	execution, err := service.StartRun(RunRequest{
		SessionID: session.ID, Kind: "run", Target: ".",
		ProgramArguments: []string{"--token", "secret-value"},
		Environment:      map[string]string{"PRIVATE_TOKEN": "secret-value"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(execution.Command, "secret-value") || !strings.Contains(execution.Command, "<2 program args>") {
		t.Fatalf("metadati comando non sicuri: %q", execution.Command)
	}
}

func TestCapabilitiesListRegisteredLanguages(t *testing.T) {
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	languages := service.GetCapabilities().Languages
	ids := make([]string, 0, len(languages))
	for _, language := range languages {
		ids = append(ids, language.ID)
	}
	if want := []string{golang.ID, web.ScriptID, web.HTMLID, web.CSSID, web.JSONID, java.ID, python.ID, rust.ID,
		"cpp", "objective-c", "csharp", "fsharp", "php", "ruby", "lua", "kotlin", "swift", "dart", "shellscript", "scala", "elixir",
		"haskell", "zig", "blood", "perl", "r", "julia", "clojure", "xml", "dockerfile", "terraform", "graphql", "sql", "powershell",
		"yaml", "toml", "markdown", "nix", "latex", "ocaml", "erlang", "groovy", "cmake", "vue", "svelte", "proto"}; !slices.Equal(ids, want) || languages[0].Name != "Go" {
		t.Fatalf("languages = %+v, want %v", languages, want)
	}
	if capabilities := languages[0].Capabilities; !capabilities.Run || !capabilities.Tests || !capabilities.Debug || !capabilities.Documents {
		t.Fatalf("Go capabilities = %+v", capabilities)
	}
	// Python porta Run, Test (pytest), Debug (debugpy) e language server (basedpyright).
	pythonCaps := capabilitiesFor(t, languages, python.ID)
	if !pythonCaps.Run || !pythonCaps.Tests || !pythonCaps.Debug || !pythonCaps.LanguageServer {
		t.Fatalf("Python capabilities = %+v", pythonCaps)
	}
	// Rust in RS-2/3/4/5/6 rileva crate, documenti, esegue, ha rust-analyzer, test strutturati e debug
	// (CodeLLDB): tutte le capability minime sono accese.
	rustCaps := capabilitiesFor(t, languages, rust.ID)
	if !rustCaps.ProjectDetection || !rustCaps.Documents || !rustCaps.Run || !rustCaps.LanguageServer || !rustCaps.Tests || !rustCaps.Debug {
		t.Fatalf("Rust capabilities = %+v", rustCaps)
	}
}

func capabilitiesFor(t *testing.T, languages []language.Info, id string) language.Capabilities {
	t.Helper()
	for _, info := range languages {
		if info.ID == id {
			return info.Capabilities
		}
	}
	t.Fatalf("language %q not registered", id)
	return language.Capabilities{}
}
