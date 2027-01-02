package codestudio

import (
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/languages/rust"
)

const (
	cargoTestApp = "[package]\nname = \"app\"\nversion = \"0.1.0\"\nedition = \"2021\"\n"
	cargoTestLib = "[package]\nname = \"lib\"\nversion = \"0.1.0\"\nedition = \"2021\"\n"
)

// openCargoWorkspace opens a workspace with the members app and crates/lib.
func openCargoWorkspace(t *testing.T, trusted bool) (*Service, Session) {
	t.Helper()
	return openWatchedCargoWorkspace(t, trusted, nil)
}

func openWatchedCargoWorkspace(t *testing.T, trusted bool, sink func(EventEnvelope)) (*Service, Session) {
	t.Helper()
	root := t.TempDir()
	writeFixtureFiles(t, root, map[string]string{
		"Cargo.toml":     "[workspace]\nmembers = [\"app\", \"crates/lib\"]\nresolver = \"2\"\n",
		"app/Cargo.toml": cargoTestApp, "app/src/main.rs": "fn main() {}\n",
		"crates/lib/Cargo.toml": cargoTestLib, "crates/lib/src/lib.rs": "//! A library.\n",
	})
	service := NewService(&memoryStore{}, sink)
	t.Cleanup(service.Shutdown)
	session := openRustProject(t, service, root)
	if trusted {
		var err error
		if session, err = service.SetToolAuthorization(string(session.ID), true); err != nil {
			t.Fatal(err)
		}
	}
	return service, session
}

// fakeCargoOnPath answers the question about the workspace, then runs body.
func fakeCargoOnPath(t *testing.T, body string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake command is a shell script")
	}
	bin := t.TempDir()
	script := "#!/bin/sh\nif [ \"$1\" = locate-project ]; then d=$(pwd); while [ ! -f \"$d/Cargo.toml\" ] || ! grep -q workspace \"$d/Cargo.toml\"; do d=$(dirname \"$d\"); done; echo \"$d/Cargo.toml\"; exit; fi\n" + body + "\n"
	if err := os.WriteFile(filepath.Join(bin, "cargo"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func readProjectFile(t *testing.T, session Session, name string) string {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(session.Project.RealPath, filepath.FromSlash(name)))
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}

func TestCargoCommandsNeedTrustAndConfirmation(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "ran")
	fakeCargoOnPath(t, "touch '"+marker+"'")
	change := rust.DependencyChange{Package: "app", Crate: "serde"}
	commands := func(service *Service, id string, confirmed bool) map[string]func() error {
		return map[string]func() error{
			"add":    func() error { _, err := service.AddRustDependency(id, "app", change, confirmed); return err },
			"remove": func() error { _, err := service.RemoveRustDependency(id, "app", change, confirmed); return err },
			"update": func() error { _, err := service.UpdateRustDependencies(id, "app", nil, confirmed); return err },
			"doc":    func() error { _, err := service.RunRustDoc(id, "app", false, confirmed); return err },
		}
	}
	untrusted, session := openCargoWorkspace(t, false)
	checks := commands(untrusted, string(session.ID), true)
	checks["update preview"] = func() error {
		_, err := untrusted.PreviewRustDependencyUpdate(t.Context(), string(session.ID), "app", nil)
		return err
	}
	for name, run := range checks {
		if err := run(); err == nil || !strings.Contains(err.Error(), "trust the project") {
			t.Errorf("untrusted %s = %v", name, err)
		}
	}
	trusted, session := openCargoWorkspace(t, true)
	for name, run := range commands(trusted, string(session.ID), false) {
		if err := run(); err == nil || !strings.Contains(err.Error(), "confirmation") {
			t.Errorf("unconfirmed %s = %v", name, err)
		}
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("cargo ran")
	}
}

func TestAddRustDependencyActsOnTheChosenMember(t *testing.T) {
	fakeCargoOnPath(t, `printf '%s' "$*" >used.txt`)
	service, session := openCargoWorkspace(t, true)
	id := string(session.ID)
	change := rust.DependencyChange{Package: "lib", Crate: "serde", Version: "1"}
	plan, err := service.PreviewRustDependencyAdd(id, "crates/lib", change)
	if err != nil || plan.Command != "cargo add --package lib serde@1" {
		t.Fatalf("preview = %+v, %v", plan, err)
	}
	started, err := service.AddRustDependency(id, "crates/lib", change, true)
	if err != nil {
		t.Fatal(err)
	}
	if finished := waitRun(t, service, started); finished.Status != "exited" || finished.Command != plan.Command {
		t.Fatalf("run = %+v", finished)
	}
	if got := readProjectFile(t, session, "crates/lib/used.txt"); got != "add --package lib serde@1" {
		t.Errorf("arguments = %q", got)
	}
	if _, err := service.AddRustDependency(id, "app", change, true); err == nil {
		t.Error("the package of another folder was accepted")
	}
	if _, err := service.AddRustDependency(id, "nowhere", change, true); err == nil || !strings.Contains(err.Error(), "nowhere") {
		t.Errorf("unknown folder = %v", err)
	}
}

func TestCargoEditAnnouncesTheManifestAndTheLockfile(t *testing.T) {
	fakeCargoOnPath(t, "touch ../Cargo.lock")
	var mu sync.Mutex
	announced := map[string]bool{}
	service, session := openWatchedCargoWorkspace(t, true, func(event EventEnvelope) {
		mu.Lock()
		defer mu.Unlock()
		if batch, ok := event.Payload.(FilesChanged); ok {
			for _, change := range batch.Changes {
				announced[change.RelativePath] = true
			}
		}
	})
	service.watcher.Shutdown() // only the command itself can announce a change
	started, err := service.UpdateRustDependencies(string(session.ID), "app", nil, true)
	if err != nil {
		t.Fatal(err)
	}
	waitRun(t, service, started)
	mu.Lock()
	defer mu.Unlock()
	if !announced["app/Cargo.toml"] || !announced["Cargo.lock"] || !announced["Cargo.toml"] {
		t.Errorf("announced = %v", announced)
	}
}

func TestFailedOrStoppedCargoEditRestoresTheManifest(t *testing.T) {
	change := rust.DependencyChange{Package: "app", Crate: "serde"}
	for name, test := range map[string]struct {
		body string
		stop bool
	}{"failed": {body: "echo broken >>Cargo.toml; exit 101"}, "stopped": {body: "echo broken >>Cargo.toml; touch written; sleep 30", stop: true}} {
		t.Run(name, func(t *testing.T) {
			fakeCargoOnPath(t, test.body)
			service, session := openCargoWorkspace(t, true)
			started, err := service.AddRustDependency(string(session.ID), "app", change, true)
			if err != nil {
				t.Fatal(err)
			}
			if test.stop {
				waitForFile(t, filepath.Join(session.Project.RealPath, "app", "written"))
				if _, err := service.RemoveRustDependency(string(session.ID), "crates/lib", rust.DependencyChange{Package: "lib", Crate: "serde"}, true); err == nil || !strings.Contains(err.Error(), "wait") {
					t.Errorf("a second edit of the workspace = %v", err)
				}
				if err := service.StopRun(string(started.ID)); err != nil {
					t.Fatal(err)
				}
			}
			waitRun(t, service, started)
			if got := readProjectFile(t, session, "app/Cargo.toml"); got != cargoTestApp {
				t.Errorf("manifest = %q", got)
			}
		})
	}
}

func waitForFile(t *testing.T, path string) {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if _, err := os.Stat(path); err == nil {
			return
		}
	}
	t.Fatalf("%s did not appear", path)
}

func TestRustDependenciesListsEveryCrate(t *testing.T) {
	service, session := openCargoWorkspace(t, false)
	writeFixtureFile(t, session.Project.RealPath, "app/Cargo.toml", cargoTestApp+"\n[dev-dependencies]\ninsta = \"1\"\n")
	got, err := service.RustDependencies(string(session.ID))
	if err != nil || len(got) != 3 {
		t.Fatalf("crates = %+v, %v", got, err)
	}
	if got[0].Module != "" || got[0].Package != "" || got[1].Module != "app" || got[1].Package != "app" || got[2].Module != "crates/lib" {
		t.Errorf("crates = %+v", got)
	}
	if want := (rust.PackageDependency{Crate: "insta", Version: "1", Kind: rust.DependencyDev}); len(got[1].Dependencies) != 1 || got[1].Dependencies[0] != want {
		t.Errorf("dependencies = %+v", got[1].Dependencies)
	}
}

func TestRustDocPageNeedsABuild(t *testing.T) {
	service, session := openCargoWorkspace(t, true)
	if _, err := service.RustDocPage(string(session.ID)); err == nil || !strings.Contains(err.Error(), "build the documentation") {
		t.Errorf("page = %v", err)
	}
}

// requireRealCargo skips a test that needs the Cargo of this machine.
func requireRealCargo(t *testing.T) {
	t.Helper()
	if os.Getenv("ADOMNIA_TEST_CARGO") == "" {
		t.Skip("ADOMNIA_TEST_CARGO is not set: opt in with ADOMNIA_TEST_CARGO=1 to run real-tool tests")
	}
	if _, err := exec.LookPath("cargo"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CARGO_NET_OFFLINE", "true")
}

func TestRealCargoAddAndRemoveAPathCrate(t *testing.T) {
	requireRealCargo(t)
	service, session := openCargoWorkspace(t, true)
	id, root := string(session.ID), readProjectFile(t, session, "Cargo.toml")
	change := rust.DependencyChange{Package: "app", Crate: "lib", Kind: rust.DependencyBuild, Optional: true}
	started, err := service.AddRustDependency(id, "app", change, true)
	if err != nil {
		t.Fatal(err)
	}
	if finished := waitRun(t, service, started); finished.Status != "exited" {
		t.Fatalf("add = %+v", finished)
	}
	manifest := readProjectFile(t, session, "app/Cargo.toml")
	if !strings.Contains(manifest, "[build-dependencies]") || !strings.Contains(manifest, `path = "../crates/lib"`) {
		t.Errorf("manifest = %s", manifest)
	}
	crates, err := service.RustDependencies(id)
	if err != nil || len(crates[1].Dependencies) != 1 || !crates[1].Dependencies[0].Optional {
		t.Errorf("dependencies = %+v, %v", crates, err)
	}
	if started, err = service.RemoveRustDependency(id, "app", change, true); err != nil {
		t.Fatal(err)
	}
	if finished := waitRun(t, service, started); finished.Status != "exited" {
		t.Fatalf("remove = %+v", finished)
	}
	if got := readProjectFile(t, session, "app/Cargo.toml"); strings.Contains(got, "../crates/lib") {
		t.Errorf("manifest = %s", got)
	}
	if readProjectFile(t, session, "Cargo.toml") != root || readProjectFile(t, session, "crates/lib/Cargo.toml") != cargoTestLib {
		t.Error("another manifest of the workspace changed")
	}
}

func TestRealCargoFailureLeavesTheManifestUntouched(t *testing.T) {
	requireRealCargo(t)
	service, session := openCargoWorkspace(t, true)
	id := string(session.ID)
	// Offline, cargo finds the path crate and edits the manifest, then misses what that crate needs.
	writeFixtureFile(t, session.Project.RealPath, "extra/Cargo.toml", "[package]\nname = \"extra\"\nversion = \"0.1.0\"\n\n[dependencies]\nadomnia-no-such-crate = \"1\"\n")
	writeFixtureFile(t, session.Project.RealPath, "extra/src/lib.rs", "")
	for name, crate := range map[string]string{"not found": "adomnia-no-such-crate", "not resolved": "extra"} {
		if name == "not resolved" {
			writeFixtureFile(t, session.Project.RealPath, "Cargo.toml", "[workspace]\nmembers = [\"app\", \"crates/lib\"]\nresolver = \"2\"\n\n[workspace.dependencies]\nextra = { path = \"extra\" }\n")
		}
		started, err := service.AddRustDependency(id, "app", rust.DependencyChange{Package: "app", Crate: crate}, true)
		if err != nil {
			t.Fatal(err)
		}
		if finished := waitRun(t, service, started); finished.Status != "failed" {
			t.Fatalf("%s = %+v", name, finished)
		}
		if got := readProjectFile(t, session, "app/Cargo.toml"); got != cargoTestApp {
			t.Errorf("%s: manifest = %q", name, got)
		}
	}
}

func TestRealCargoDocOpensThroughTheLocalServer(t *testing.T) {
	requireRealCargo(t)
	service, session := openCargoWorkspace(t, true)
	id := string(session.ID)
	started, err := service.RunRustDoc(id, "crates/lib", false, true)
	if err != nil {
		t.Fatal(err)
	}
	if !service.processes.WaitStopped(started.ID, 2*time.Minute) {
		t.Fatal("cargo doc did not finish")
	}
	page, err := service.RustDocPage(id)
	if err != nil || !strings.HasPrefix(page, "http://127.0.0.1:") || !strings.HasSuffix(page, "/lib/index.html") {
		t.Fatalf("page = %q, %v", page, err)
	}
	response, err := http.Get(page)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if body, err := io.ReadAll(response.Body); err != nil || !strings.Contains(string(body), "A library.") {
		t.Errorf("body = %v", err)
	}
}
