package codestudio

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/lsp"
	"github.com/Andrea-Cavallo/adOmnia/internal/languages/rust"
)

const rustSettingsPath = ".adomnia/rust.local.json"

// launchRustServer does what the host does at a launch: it asks the spec of the session for its options, and
// reports whether they leave procedural macros on.
func launchRustServer(t *testing.T, service *Service, session Session) bool {
	t.Helper()
	spec := service.lowResources.apply(session, rust.New(), lsp.ServerSpec{Language: rust.ID, PerUnitSpec: func(string) (lsp.ServerSpec, error) {
		return lsp.ServerSpec{Language: rust.ID}, nil
	}})
	unit, err := spec.PerUnitSpec(session.Project.RealPath)
	if err != nil {
		t.Fatal(err)
	}
	options, _ := unit.InitializationOptionsAtLaunch().(map[string]any)
	macros, _ := options["procMacro"].(map[string]any)
	enabled, ok := macros["enable"].(bool)
	if !ok {
		t.Fatalf("options = %#v", options)
	}
	return enabled
}

func setRustLow(t *testing.T, service *Service, session Session, enabled, wantRestart bool) {
	t.Helper()
	restart, err := service.SetRustLowResources(string(session.ID), enabled)
	if err != nil || restart != wantRestart {
		t.Fatalf("set %v in %s: restart = %v, %v; want %v", enabled, session.ID, restart, err, wantRestart)
	}
}

// Two sessions can have the same project open, each with its own server.
func TestLowResourcesRestartTheServerOfEverySessionOnTheSameProject(t *testing.T) {
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	first := openRustProject(t, service, t.TempDir())
	second := first
	second.ID = "second"
	service.workspace.ReplaceSessions([]Session{first, second})

	for _, session := range []Session{first, second} {
		if !launchRustServer(t, service, session) {
			t.Fatal("procedural macros must be on by default")
		}
	}
	setRustLow(t, service, first, true, true)
	setRustLow(t, service, second, true, true)
	// Until it restarts, a server keeps the old value: asking again still says so.
	setRustLow(t, service, first, true, true)
	for _, session := range []Session{first, second} {
		if launchRustServer(t, service, session) {
			t.Fatal("procedural macros survived the restart")
		}
		setRustLow(t, service, session, true, false)
	}
	setRustLow(t, service, first, false, true)
}

func TestLowResourcesReachServersStartedLaterAndEndWithTheSession(t *testing.T) {
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	session := openRustProject(t, service, t.TempDir())
	// No server yet: nothing to restart, and the first launch already has the value.
	setRustLow(t, service, session, true, false)
	if report, err := service.RustEnvironment(string(session.ID)); err != nil || !report.LowResources {
		t.Fatalf("environment = %+v, %v", report, err)
	}
	if launchRustServer(t, service, session) {
		t.Fatal("the server started with procedural macros on")
	}
	// A server the user stopped has no old value left to replace.
	if err := service.StopProvidedLanguageServer(string(session.ID), rust.ID); err != nil {
		t.Fatal(err)
	}
	setRustLow(t, service, session, false, false)

	setRustLow(t, service, session, true, false)
	if err := service.CloseSession(string(session.ID)); err != nil {
		t.Fatal(err)
	}
	if service.lowResources.wanted(lowResourceKey{session.ID, rust.ID}) {
		t.Fatal("the value outlived its session")
	}
	if _, err := service.SetRustLowResources(string(session.ID), true); err == nil {
		t.Fatal("a closed session was accepted")
	}
}

// The mode belongs to the app: no project file is created, rewritten, deleted or obeyed because of it.
func TestLowResourcesNeverTouchTheProjectFile(t *testing.T) {
	for name, content := range map[string]string{
		"no file":       "",
		"old option":    `{"lowResources":true}`,
		"own toolchain": "{\n\t\"lowResources\": true, \"units\": {\"a\": \"/opt/cargo\"}}\n",
		"invalid":       "{not json",
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			if content != "" {
				writeFixtureFile(t, root, rustSettingsPath, content)
			}
			service := NewService(&memoryStore{}, nil)
			t.Cleanup(service.Shutdown)
			session := openRustProject(t, service, root)
			if !launchRustServer(t, service, session) {
				t.Fatal("the option in the file was obeyed")
			}
			for _, enabled := range []bool{true, false} {
				setRustLow(t, service, session, enabled, true)
				launchRustServer(t, service, session)
				setRustLow(t, service, session, enabled, false)
			}
			if err := service.CloseSession(string(session.ID)); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rustSettingsPath)))
			if content == "" {
				if !os.IsNotExist(err) {
					t.Fatalf("the file was created: %q, %v", data, err)
				}
				return
			}
			if err != nil || string(data) != content {
				t.Fatalf("the file changed: %q, %v", data, err)
			}
		})
	}
}
