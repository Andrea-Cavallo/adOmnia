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

// finishedCargoRuns are the runs whose run.finished event has come.
var finishedCargoRuns sync.Map

// waitCargo waits also for what the host does at the end of a command, such as the restore: a run leaves the list of
// the active ones before that.
func waitCargo(t *testing.T, service *Service, started Execution) Execution {
	t.Helper()
	finished := waitRun(t, service, started)
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if _, done := finishedCargoRuns.Load(string(started.ID)); done {
			return finished
		}
	}
	t.Fatal("the run did not report its end")
	return finished
}

// openCargoWorkspaceWith opens the trusted workspace with more files in it.
func openCargoWorkspaceWith(t *testing.T, files map[string]string) (*Service, Session) {
	t.Helper()
	service, session := openCargoWorkspace(t, true)
	writeFixtureFiles(t, session.Project.RealPath, files)
	if err := service.CloseSession(string(session.ID)); err != nil {
		t.Fatal(err)
	}
	reopened := openRustProject(t, service, session.Project.RealPath)
	reopened, err := service.SetToolAuthorization(string(reopened.ID), true)
	if err != nil {
		t.Fatal(err)
	}
	return service, reopened
}

func openWatchedCargoWorkspace(t *testing.T, trusted bool, sink func(EventEnvelope)) (*Service, Session) {
	t.Helper()
	root := t.TempDir()
	writeFixtureFiles(t, root, map[string]string{
		"Cargo.toml":     "[workspace]\nmembers = [\"app\", \"crates/lib\"]\nresolver = \"2\"\n",
		"app/Cargo.toml": cargoTestApp, "app/src/main.rs": "fn main() {}\n",
		"crates/lib/Cargo.toml": cargoTestLib, "crates/lib/src/lib.rs": "//! A library.\n",
	})
	service := NewService(&memoryStore{}, func(event EventEnvelope) {
		if sink != nil {
			sink(event)
		}
		if event.Type == "run.finished" {
			finishedCargoRuns.Store(event.ResourceID, true)
		}
	})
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

// fakeCargoQueries answers the questions of adOmnia about a workspace like Cargo, in the folder of a crate.
const fakeCargoQueries = `#!/bin/sh
here=$(pwd)
case "$1" in
locate-project)
	while ! grep -qs '\[workspace\]' "$here/Cargo.toml"; do here=$(dirname "$here"); done
	echo "$here/Cargo.toml"; exit ;;
metadata)
	if [ -n "$CARGO_CALLS" ]; then echo "$here" >>"$CARGO_CALLS"; fi
	root=$here
	case "$here" in */tools) ;; *) while ! grep -qs '\[workspace\]' "$root/Cargo.toml"; do root=$(dirname "$root"); done ;; esac
	# One malformed member makes Cargo refuse the whole workspace; an excluded crate is on its own.
	for manifest in "$root/Cargo.toml" "$root"/app/Cargo.toml "$root"/crates/*/Cargo.toml; do
		if grep -qs unclosed "$manifest"; then echo 'error: unclosed array' >&2; exit 101; fi
	done
	case "$here" in "$root" | "$root"/app | "$root"/crates/*) ;; *) echo "error: current package believes it's in a workspace when it's not: $here/Cargo.toml" >&2; exit 101 ;; esac
	package=
	if grep -q '\[package\]' Cargo.toml; then package="{\"name\":\"$(basename "$here")\",\"manifest_path\":\"$here/Cargo.toml\",\"dependencies\":[]}"; fi
	echo "{\"packages\":[$package]}"; exit ;;
esac
`

// fakeCargoOnPath answers the questions about the workspace, then runs body.
func fakeCargoOnPath(t *testing.T, body string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake command is a shell script")
	}
	bin := t.TempDir()
	script := fakeCargoQueries + body + "\n"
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
	checks["remove preview"] = func() error {
		_, err := untrusted.PreviewRustDependencyRemove(string(session.ID), "app", change)
		return err
	}
	checks["list"] = func() error { _, err := untrusted.RustDependencies(t.Context(), string(session.ID)); return err }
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
	if finished := waitCargo(t, service, started); finished.Status != "exited" || finished.Command != plan.Command {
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
	waitCargo(t, service, started)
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
			waitCargo(t, service, started)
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

func TestFailedCargoEditKeepsWhatTheUserSavedMeanwhile(t *testing.T) {
	const saved = cargoTestApp + "# mine\n"
	change := rust.DependencyChange{Package: "app", Crate: "serde"}
	for name, test := range map[string]struct {
		store      Store
		want, says string
	}{
		"kept in the history": {store: &memoryStore{}, want: cargoTestApp, says: "Local File History"},
		"no copy possible":    {store: brokenStore{}, want: saved, says: "by hand"},
	} {
		t.Run(name, func(t *testing.T) {
			fakeCargoOnPath(t, "echo broken >>Cargo.toml; touch written; while [ ! -f go ]; do sleep 0.02; done; exit 101")
			var mu sync.Mutex
			var notices strings.Builder
			service, session := openWatchedCargoWorkspace(t, true, func(event EventEnvelope) {
				mu.Lock()
				defer mu.Unlock()
				if output, ok := event.Payload.(ProcessOutput); ok {
					notices.WriteString(output.Text)
				}
			})
			if err := service.ConfigureHistoryStore(test.store); err != nil {
				t.Fatal(err)
			}
			started, err := service.AddRustDependency(string(session.ID), "app", change, true)
			if err != nil {
				t.Fatal(err)
			}
			root := session.Project.RealPath
			waitForFile(t, filepath.Join(root, "app", "written"))
			writeFixtureFile(t, root, "app/Cargo.toml", saved)
			writeFixtureFile(t, root, "app/go", "")
			waitCargo(t, service, started)
			if got := readProjectFile(t, session, "app/Cargo.toml"); got != test.want {
				t.Errorf("manifest = %q", got)
			}
			said := func() bool { // events are published by another goroutine
				mu.Lock()
				defer mu.Unlock()
				return strings.Contains(notices.String(), test.says)
			}
			for deadline := time.Now().Add(10 * time.Second); !said(); time.Sleep(10 * time.Millisecond) {
				if time.Now().After(deadline) {
					t.Fatalf("the console does not say %q", test.says)
				}
			}
			if test.want == saved {
				return
			}
			revisions, err := service.ListLocalHistory(string(session.ID), "app/Cargo.toml")
			if err != nil || len(revisions) != 1 || revisions[0].Label != "Before Cargo restore" {
				t.Fatalf("history = %+v, %v", revisions, err)
			}
			if content, err := service.LocalHistoryContent(string(session.ID), "app/Cargo.toml", revisions[0].ID); err != nil || content != saved {
				t.Errorf("copy = %q, %v", content, err)
			}
		})
	}
}

// brokenStore cannot save.
type brokenStore struct{}

func (brokenStore) Load() ([]byte, error) { return nil, nil }
func (brokenStore) Save([]byte) error     { return os.ErrPermission }

func TestRustDependenciesExplainsAMalformedWorkspace(t *testing.T) {
	fakeCargoOnPath(t, "")
	calls := filepath.Join(t.TempDir(), "calls")
	t.Setenv("CARGO_CALLS", calls)
	checkMalformedWorkspace(t)
	asked, err := os.ReadFile(calls)
	if err != nil || strings.Count(string(asked), "\n") != 2 {
		t.Errorf("cargo metadata ran in %q, %v, want once for the workspace and once for the excluded crate", asked, err)
	}
}

func TestRustDependenciesShowsEveryStrayCrateItsOwnError(t *testing.T) {
	fakeCargoOnPath(t, "")
	checkStrayCrates(t)
}

func TestRealCargoShowsEveryStrayCrateItsOwnError(t *testing.T) {
	requireRealCargo(t)
	checkStrayCrates(t)
}

// checkStrayCrates: a crate under a workspace that neither lists nor excludes it has a problem of its own.
func checkStrayCrates(t *testing.T) {
	t.Helper()
	service, session := openCargoWorkspaceWith(t, map[string]string{
		"one/Cargo.toml": strings.ReplaceAll(cargoTestLib, "lib", "one"), "one/src/lib.rs": "",
		"two/Cargo.toml": strings.ReplaceAll(cargoTestLib, "lib", "two"), "two/src/lib.rs": "",
	})
	crates, err := service.RustDependencies(t.Context(), string(session.ID))
	if err != nil || len(crates) != 5 {
		t.Fatalf("crates = %+v, %v", crates, err)
	}
	for _, crate := range crates {
		stray := crate.Module == "one" || crate.Module == "two"
		if stray && !strings.Contains(crate.Problem, filepath.FromSlash("/"+crate.Module+"/Cargo.toml")) || !stray && crate.Problem != "" {
			t.Errorf("crate = %+v", crate)
		}
	}
}

func TestRealCargoExplainsAMalformedWorkspace(t *testing.T) {
	requireRealCargo(t)
	checkMalformedWorkspace(t)
}

// checkMalformedWorkspace: Cargo refuses every crate of a workspace with one malformed manifest, not the others.
func checkMalformedWorkspace(t *testing.T) {
	t.Helper()
	root := t.TempDir()
	writeFixtureFiles(t, root, map[string]string{
		"Cargo.toml":     "[workspace]\nmembers = [\"app\", \"crates/lib\"]\nexclude = [\"tools\"]\nresolver = \"2\"\n",
		"app/Cargo.toml": cargoTestApp + "unclosed = [\n", "app/src/main.rs": "fn main() {}\n",
		"crates/lib/Cargo.toml": cargoTestLib, "crates/lib/src/lib.rs": "",
		"tools/Cargo.toml": strings.ReplaceAll(cargoTestLib, "lib", "tools"), "tools/src/lib.rs": "",
	})
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	session := openRustProject(t, service, root)
	if _, err := service.SetToolAuthorization(string(session.ID), true); err != nil {
		t.Fatal(err)
	}
	crates, err := service.RustDependencies(t.Context(), string(session.ID))
	if err != nil || len(crates) != 4 {
		t.Fatalf("crates = %+v, %v", crates, err)
	}
	for _, crate := range crates {
		if crate.Module == "tools" {
			if crate.Package != "tools" || crate.Problem != "" {
				t.Errorf("excluded crate = %+v", crate)
			}
		} else if crate.Package != "" || !strings.Contains(crate.Problem, "unclosed array") {
			t.Errorf("crate of the malformed workspace = %+v", crate)
		}
	}
}

func TestRustDocPageBelongsToItsCrate(t *testing.T) {
	fakeCargoOnPath(t, `page="$(dirname "$PWD")/target/doc/app/index.html"; mkdir -p "$(dirname "$page")"; echo "$CARGO_TERM_QUIET" >"$page"; echo "   Generated $page" >&2`)
	t.Setenv("CARGO_TERM_QUIET", "true")
	service, session := openCargoWorkspace(t, true)
	id := string(session.ID)
	started, err := service.RunRustDoc(id, "app", false, true)
	if err != nil {
		t.Fatal(err)
	}
	waitCargo(t, service, started)
	if page, err := service.RustDocPage(id, "app"); err != nil || !strings.HasSuffix(page, "/app/index.html") {
		t.Errorf("page = %q, %v", page, err)
	}
	if got := readProjectFile(t, session, "target/doc/app/index.html"); got != "false\n" {
		t.Errorf("CARGO_TERM_QUIET = %q: cargo would not report the page", got)
	}
	if page, err := service.RustDocPage(id, "crates/lib"); err == nil || !strings.Contains(err.Error(), "build the documentation") {
		t.Errorf("page of another crate = %q, %v", page, err)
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
	if finished := waitCargo(t, service, started); finished.Status != "exited" {
		t.Fatalf("add = %+v", finished)
	}
	manifest := readProjectFile(t, session, "app/Cargo.toml")
	if !strings.Contains(manifest, "[build-dependencies]") || !strings.Contains(manifest, `path = "../crates/lib"`) {
		t.Errorf("manifest = %s", manifest)
	}
	crates, err := service.RustDependencies(t.Context(), id)
	if err != nil || len(crates[1].Dependencies) != 1 || !crates[1].Dependencies[0].Optional {
		t.Errorf("dependencies = %+v, %v", crates, err)
	}
	if started, err = service.RemoveRustDependency(id, "app", change, true); err != nil {
		t.Fatal(err)
	}
	if finished := waitCargo(t, service, started); finished.Status != "exited" {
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
		if finished := waitCargo(t, service, started); finished.Status != "failed" {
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
	waitCargo(t, service, started)
	page, err := service.RustDocPage(id, "crates/lib")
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
