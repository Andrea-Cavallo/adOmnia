package codestudio

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/agenttask"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/project"
	"github.com/Andrea-Cavallo/adOmnia/internal/languages/golang"
	"github.com/Andrea-Cavallo/adOmnia/internal/mock"
)

func TestCSA2MockObservationAnnotateHitsAndEmpty(t *testing.T) {
	mux := http.NewServeMux()
	mock.RegisterHandlers(mux)
	control := httptest.NewServer(mux)
	defer control.Close()

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	_ = listener.Close()
	body := fmt.Sprintf(`{"port":%d,"endpoints":[{"id":"ep1","path":"/users/:id","method":"GET","responses":[{"id":"r1","name":"ok","status":200,"body":"{}","isActive":true}]}]}`, port)
	response, err := http.Post(control.URL+"/mock/start", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("mock start status = %d", response.StatusCode)
	}
	t.Cleanup(func() {
		stop, err := http.Post(control.URL+"/mock/stop", "application/json", strings.NewReader(`{}`))
		if err == nil {
			_ = stop.Body.Close()
		}
	})

	empty := observeMock()
	if !empty.running {
		t.Fatal("mock should be running after start")
	}
	annotated := empty.annotate(agenttask.Evidence{Log: "base"})
	if len(annotated.Observations) != 1 || annotated.Observations[0].Name != "mockHits" || annotated.Observations[0].Value != "0" || annotated.Log != "base" {
		t.Fatalf("empty mock annotate = %+v", annotated)
	}

	before := observeMock()
	resp1, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/users/42", port))
	if err != nil {
		t.Fatal(err)
	}
	_ = resp1.Body.Close()
	resp2, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/unknown", port))
	if err != nil {
		t.Fatal(err)
	}
	_ = resp2.Body.Close()

	annotated = before.annotate(agenttask.Evidence{Log: "base"})
	if len(annotated.Observations) != 1 || annotated.Observations[0].Value != "2" {
		t.Fatalf("mock hits observation = %+v", annotated.Observations)
	}
	for _, wanted := range []string{"--- mock server calls", "/users/:id", "ok", "no match", "No endpoint matched"} {
		if !strings.Contains(annotated.Log, wanted) {
			t.Fatalf("mock log missing %q:\n%s", wanted, annotated.Log)
		}
	}
	// Not running mock server is not "no calls".
	stopped := mockObservation{running: false}
	annotated = stopped.annotate(agenttask.Evidence{})
	if len(annotated.Observations) != 1 || !strings.Contains(annotated.Observations[0].Value, "not collected") {
		t.Fatalf("stopped mock annotate = %+v", annotated.Observations)
	}
}

func TestCSA2BrokerAndDatabaseObservationErrors(t *testing.T) {
	if obs := observeBroker(agenttask.VerificationWatch{}); obs.watch.Enabled() || obs.err != nil {
		t.Fatalf("disabled broker = %+v", obs)
	}
	if obs := observeDatabase(context.Background(), ""); obs.connectionID != "" {
		t.Fatalf("empty database = %+v", obs)
	}
	if obs := observeDatabase(context.Background(), "missing-connection"); obs.err == nil {
		t.Fatal("missing connection should record an error")
	}
	if obs := observeDatabase(context.Background(), "missing-connection"); len(obs.annotate(context.Background(), agenttask.Evidence{}).Observations) != 1 {
		t.Fatal("database observation error not annotated")
	}

	watch := agenttask.VerificationWatch{Topics: []string{"orders"}, Brokers: []string{"127.0.0.1:1"}}
	if !watch.Enabled() {
		t.Fatal("watch with topic should be enabled")
	}
	broker := brokerObservation{watch: watch, err: errors.New("broker down")}
	evidence := broker.annotate(context.Background(), agenttask.Evidence{})
	if len(evidence.Observations) != 1 || evidence.Observations[0].Name != "brokerMessages" || !strings.Contains(evidence.Observations[0].Value, "broker down") {
		t.Fatalf("broker error annotate = %+v", evidence.Observations)
	}
	// Enabled broker with nil error and empty marks tries to connect and reports not collected.
	unreachable := brokerObservation{watch: watch}
	evidence = unreachable.annotate(context.Background(), agenttask.Evidence{})
	if len(evidence.Observations) != 1 || !strings.Contains(evidence.Observations[0].Value, "not collected") {
		t.Fatalf("unreachable broker annotate = %+v", evidence.Observations)
	}

	// Database with an unreadable saved connection reports not collected.
	database := databaseObservation{connectionID: "missing-connection"}
	evidence = database.annotate(context.Background(), agenttask.Evidence{})
	if len(evidence.Observations) != 1 || evidence.Observations[0].Name != "databaseQueries" || !strings.Contains(evidence.Observations[0].Value, "not collected") {
		t.Fatalf("database unreadable annotate = %+v", evidence.Observations)
	}
}

func TestCSA2MemoryModelAtSyncAndErrors(t *testing.T) {
	root := t.TempDir()
	writeFixtureFile(t, root, "go.mod", "module example.com/mem\n\ngo 1.22\n")
	writeFixtureFile(t, root, "pkg/main.go", `package main

import "sync"

func worker() {
	var mu sync.Mutex
	mu.Lock()
	mu.Unlock()
}

func plain() {
	_ = 1
}

func main() {
	go worker()
}
`)
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	session, err := service.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}
	id := string(session.ID)
	if _, err := service.SetToolAuthorization(id, true); err != nil {
		t.Fatal(err)
	}
	service.DetectToolchain(id)
	if _, err := service.AnalyzeArchitecture(id); err != nil {
		t.Skipf("go toolchain unavailable: %v", err)
	}
	report, err := service.MemoryModelAt(id, "pkg/main.go", 7)
	if err != nil {
		t.Fatal(err)
	}
	if report.Function != "worker" || report.Package == "" || report.Text == "" || len(report.Groups) == 0 {
		t.Fatalf("MemoryModelAt = %+v", report)
	}
	// Backslash separators are normalized.
	if _, err := service.MemoryModelAt(id, `pkg\main.go`, 7); err != nil {
		t.Fatalf("backslash path: %v", err)
	}
	if _, err := service.MemoryModelAt(id, "pkg/main.go", 12); err == nil || !strings.Contains(err.Error(), "does not synchronize") {
		t.Fatalf("plain function = %v", err)
	}
	if _, err := service.MemoryModelAt("missing", "pkg/main.go", 1); err == nil {
		t.Fatal("missing session accepted")
	}
}

func TestCSA2DocumentsImageAndExternalEdges(t *testing.T) {
	root := t.TempDir()
	missing := filepath.Join(root, "missing.png")
	if _, _, _, err := readImageFile(missing); err == nil || !strings.Contains(err.Error(), "could not read the image") {
		t.Fatalf("missing image = %v", err)
	}
	if _, _, _, err := readImageFile(root); err == nil || !strings.Contains(err.Error(), "folder") {
		t.Fatalf("image folder = %v", err)
	}
	writeFixtureFile(t, root, "large.png", strings.Repeat("x", int(MaxDocumentBytes)+1))
	if _, _, _, err := readImageFile(filepath.Join(root, "large.png")); err == nil || !strings.Contains(err.Error(), "too large") {
		t.Fatalf("large image = %v", err)
	}
	writeFixtureFile(t, root, "small.png", "\x89PNG\r\n\x1a\n")
	manager := NewDocumentManager()
	session := testSession(root)
	external, err := manager.OpenExternalDocument(session, filepath.Join(root, "small.png"), []string{root})
	if err != nil || !external.Document.ReadOnly || external.Document.Language != "image" || !strings.HasPrefix(external.DataURL, "data:image/png;base64,") {
		t.Fatalf("external image = %+v, %v", external, err)
	}
	// Extensionless external image falls back to octet-stream.
	writeFixtureFile(t, root, "blob", "data")
	blob, err := manager.OpenExternalDocument(session, filepath.Join(root, "blob"), []string{root})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(blob.Content, "data") && blob.Content != "" {
		t.Fatalf("blob content = %q", blob.Content)
	}
	if _, err := resolveExternalPath(filepath.Join(root, "no-such-file"), []string{root}); err == nil {
		t.Fatal("missing external path accepted")
	}
	if withinAnyRoot(filepath.Join(root, "blob"), []string{"", "   ", filepath.Join(root, "missing-root")}) {
		t.Fatal("withinAnyRoot accepted empty/missing roots")
	}
	// ListExternalDirectory reports files and folders sorted.
	writeFixtureFile(t, root, "tree/b.go", "package tree\n")
	writeFixtureFile(t, root, "tree/a.txt", "a")
	if err := os.MkdirAll(filepath.Join(root, "tree", "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	entries, err := manager.ListExternalDirectory(filepath.Join(root, "tree"), []string{root})
	if err != nil || len(entries) != 3 || !entries[0].Directory || entries[0].Name != "sub" {
		t.Fatalf("ListExternalDirectory = %+v, %v", entries, err)
	}
	// ListDirectory respects .gitignore folders unless includeIgnored is requested.
	writeFixtureFile(t, root, ".gitignore", "ignored/\n")
	writeFixtureFile(t, root, "ignored/secret.txt", "x")
	entries, err = manager.ListDirectory(testSession(root).Project, "", false)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.Name == "ignored" {
			t.Fatalf("ignored folder listed without includeIgnored: %+v", entries)
		}
	}
	entries, err = manager.ListDirectory(testSession(root).Project, "", true)
	if err != nil {
		t.Fatal(err)
	}
	foundIgnored := false
	for _, entry := range entries {
		if entry.Name == "ignored" && entry.Ignored && entry.Directory {
			foundIgnored = true
		}
	}
	if !foundIgnored {
		t.Fatalf("ignored folder not shown as ignored: %+v", entries)
	}
}

func TestCSA2FileOpsMoveRewritesImportsAndDuplicate(t *testing.T) {
	root := t.TempDir()
	writeFixtureFile(t, root, "go.mod", "module example.com/app\n\ngo 1.22\n")
	writeFixtureFile(t, root, "oldpkg/old.go", "package oldpkg\n\nconst Name = \"old\"\n")
	writeFixtureFile(t, root, "oldpkg/sub/sub.go", "package sub\n")
	writeFixtureFile(t, root, "main.go", "package main\n\nimport (\n\t\"example.com/app/oldpkg\"\n\t_ \"example.com/app/oldpkg/sub\"\n)\n\nfunc main() { _ = oldpkg.Name }\n")
	writeFixtureFile(t, root, "other/main.go", "package other\n\n// \"example.com/app/oldpkg\" stays in a comment\n")
	proj := testSession(root).Project
	proj.Units = []project.Unit{{Language: golang.ID, Kind: golang.UnitModule, Root: root, Name: "example.com/app", Manifest: filepath.Join(root, "go.mod")}}
	manager := NewDocumentManager()

	if err := manager.MovePath(proj, "oldpkg", "newpkg"); err != nil {
		t.Fatal(err)
	}
	updated, err := os.ReadFile(filepath.Join(root, "main.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(updated), `"example.com/app/newpkg"`) || !strings.Contains(string(updated), `"example.com/app/newpkg/sub"`) {
		t.Fatalf("imports not rewritten:\n%s", updated)
	}
	other, err := os.ReadFile(filepath.Join(root, "other", "main.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(other), `// "example.com/app/oldpkg" stays in a comment`) {
		t.Fatalf("comment rewritten:\n%s", other)
	}
	if _, err := os.Stat(filepath.Join(root, "newpkg", "old.go")); err != nil {
		t.Fatalf("moved file missing: %v", err)
	}

	// Module import path resolution for root and nested directories.
	if importPath, ok := moduleImportPath(proj, "newpkg/sub"); !ok || importPath != "example.com/app/newpkg/sub" {
		t.Fatalf("moduleImportPath nested = %q, %v", importPath, ok)
	}
	if importPath, ok := moduleImportPath(proj, "."); !ok || importPath != "example.com/app" {
		t.Fatalf("moduleImportPath root = %q, %v", importPath, ok)
	}
	if _, ok := moduleImportPath(testSession(t.TempDir()).Project, "."); ok {
		t.Fatal("moduleImportPath without module succeeded")
	}

	// DuplicatePath copies a folder tree and a file.
	if err := manager.DuplicatePath(proj, "newpkg", "copied"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "copied", "sub", "sub.go")); err != nil {
		t.Fatalf("duplicated tree missing: %v", err)
	}
	if err := manager.DuplicatePath(proj, "main.go", "main-copy.go"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "main-copy.go")); err != nil {
		t.Fatal(err)
	}
	if err := manager.DuplicatePath(proj, "main.go", "copied"); err == nil {
		t.Fatal("DuplicatePath overwrote existing destination")
	}
	// Duplicating a symlink is rejected when the OS allows creating one.
	link := filepath.Join(root, "link.txt")
	if err := os.Symlink(filepath.Join(root, "main.go"), link); err == nil {
		if err := manager.DuplicatePath(proj, "link.txt", "link-copy.txt"); err == nil || !strings.Contains(err.Error(), "symbolic links") {
			t.Fatalf("DuplicatePath symlink = %v", err)
		}
	}
	// copyFileExclusive fails when destination already exists.
	pfs, err := openProjectFS(proj)
	if err != nil {
		t.Fatal(err)
	}
	defer pfs.Close()
	if err := copyFileExclusive(pfs, "main.go", "main-copy.go"); err == nil {
		t.Fatal("copyFileExclusive overwrote existing destination")
	}
	// MovePath onto existing destination is refused.
	if err := manager.MovePath(proj, "main-copy.go", "main.go"); err == nil {
		t.Fatal("MovePath overwrote existing destination")
	}
	// DeletePath with nil keep still removes the file.
	if err := manager.DeletePath(proj, "main-copy.go", nil); err != nil {
		t.Fatal(err)
	}

	// symlink source is skipped by DeletePath history walk when supported.
	if data, err := os.ReadFile(link); err == nil {
		_ = data
		var kept []string
		if err := manager.DeletePath(proj, "link.txt", func(relativePath, content string) {
			kept = append(kept, relativePath)
		}); err != nil {
			t.Fatal(err)
		}
		if len(kept) != 0 {
			t.Fatalf("symlink content entered history: %v", kept)
		}
	}
}

//nolint:gocyclo // linear list of independent assertions
func TestCSA2CrashStatusModuleGraphAndHandlerTools(t *testing.T) {
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	if service.CrashRecoveryStatus().PreviousCrashed {
		t.Fatal("fresh service reports crash")
	}
	service.SetCrashStatus(CrashStatus{PreviousCrashed: true})
	if !service.CrashRecoveryStatus().PreviousCrashed {
		t.Fatal("crash status not stored")
	}
	service.AcknowledgeCrash()
	if service.CrashRecoveryStatus().PreviousCrashed {
		t.Fatal("AcknowledgeCrash did not clear status")
	}
	var nilLock *RuntimeLock
	nilLock.Release()

	if _, err := service.WorkspaceModuleGraph("missing"); err == nil {
		t.Fatal("WorkspaceModuleGraph accepted unknown session")
	}
	root := t.TempDir()
	writeFixtureFile(t, root, "go.mod", "module example.com/app\n\ngo 1.22\n")
	writeFixtureFile(t, root, "lib/go.mod", "module example.com/lib\n\ngo 1.22\n\nrequire example.com/app v0.0.0\n\nreplace example.com/app => ..\n")
	writeFixtureFile(t, root, "broken/go.mod", "not a go.mod\n")
	session, err := service.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}
	id := string(session.ID)
	graph, err := service.WorkspaceModuleGraph(id)
	if err != nil || len(graph) < 2 {
		t.Fatalf("WorkspaceModuleGraph = %+v, %v", graph, err)
	}
	foundLib := false
	for _, module := range graph {
		if module.ModulePath == "example.com/lib" {
			foundLib = true
			if len(module.Requires) != 1 || module.Requires[0] != "example.com/app" || len(module.Replaced) != 1 {
				t.Fatalf("lib module graph = %+v", module)
			}
		}
	}
	if !foundLib {
		t.Fatalf("lib module missing from graph: %+v", graph)
	}
	// Invalid go.mod reports an Error entry; missing go.mod too.
	graph = workspaceModuleGraph(root, []GoModule{
		{Path: filepath.Join(root, "broken"), ModulePath: "example.com/broken"},
		{Path: filepath.Join(root, "missing"), ModulePath: "example.com/missing"},
		{Path: filepath.Join(root, "lib")},
	})
	for _, module := range graph {
		if (module.ModulePath == "example.com/broken" || module.ModulePath == "example.com/missing") && module.Error == "" {
			t.Fatalf("expected error for %+v", module)
		}
		if module.ModulePath == "example.com/lib" && module.Directory != "lib" {
			t.Fatalf("derived module path/directory = %+v", module)
		}
	}

	if _, err := service.GoWorkState("missing"); err == nil {
		t.Fatal("GoWorkState accepted unknown session")
	}
	state, err := service.GoWorkState(id)
	if err != nil || state.Exists || len(state.Modules) == 0 {
		t.Fatalf("GoWorkState without go.work = %+v, %v", state, err)
	}
	writeFixtureFile(t, root, "go.work", "go 1.22\n\nuse (\n\t.\n\t./lib\n\t./missing\n)\n")
	state, err = service.GoWorkState(id)
	if err != nil || !state.Exists || state.GoVersion != "1.22" || len(state.Missing) != 1 || state.Missing[0] != "missing" {
		t.Fatalf("GoWorkState = %+v, %v", state, err)
	}
	inWorkspace := map[string]bool{}
	for _, module := range state.Modules {
		inWorkspace[module.Directory] = module.InWorkspace
	}
	if !inWorkspace["."] || !inWorkspace["lib"] {
		t.Fatalf("modules not marked in workspace: %+v", state.Modules)
	}
	badWorkRoot := t.TempDir()
	writeFixtureFile(t, badWorkRoot, "go.work", "use (\n")
	badSession, err := service.OpenProject(badWorkRoot)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.GoWorkState(string(badSession.ID)); err == nil || !strings.Contains(err.Error(), "invalid go.work") {
		t.Fatalf("invalid go.work state = %v", err)
	}

	// Handler test generation and retry policies.
	writeFixtureFile(t, root, "api.go", "package handlers\n\nimport \"net/http\"\n\nfunc Health(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }\n")
	if _, err := service.GenerateHandlerTest("missing", "api.go", "", golang.HandlerTestInput{}); err == nil {
		t.Fatal("GenerateHandlerTest accepted unknown session")
	}
	if _, err := service.GenerateHandlerTest(id, "go.mod", "module x\n", golang.HandlerTestInput{}); err == nil || !strings.Contains(err.Error(), "Go handler") {
		t.Fatalf("GenerateHandlerTest non-go = %v", err)
	}
	if _, err := service.GenerateHandlerTest(id, "missing.go", "", golang.HandlerTestInput{}); err == nil {
		t.Fatal("GenerateHandlerTest missing file accepted")
	}
	source := "package handlers\n\nimport \"net/http\"\n\nfunc Health(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }\n"
	preview, err := service.GenerateHandlerTest(id, "api.go", source, golang.HandlerTestInput{
		Line: 5, Method: "GET", Path: "/health", ExpectedStatus: 204,
	})
	if err != nil || preview.Handler != "Health" || preview.RelativePath != "adomnia_health_test.go" || preview.Framework != "net/http" {
		t.Fatalf("GenerateHandlerTest = %+v, %v", preview, err)
	}
	if _, err := service.FindRetryPolicies("missing", "api.go", "", 1); err == nil {
		t.Fatal("FindRetryPolicies accepted unknown session")
	}
	if _, err := service.FindRetryPolicies(id, "api.go", strings.Repeat("x", (2<<20)+1), 1); err == nil || !strings.Contains(err.Error(), "2 MiB") {
		t.Fatalf("FindRetryPolicies large source = %v", err)
	}
	if _, err := service.FindRetryPolicies(id, "missing.go", "", 1); err == nil {
		t.Fatal("FindRetryPolicies missing file accepted")
	}
	if _, err := service.FindRetryPolicies(id, "api.go", source, 1); err != nil {
		t.Fatalf("FindRetryPolicies valid: %v", err)
	}
	// Debug wrappers fail cleanly for unknown sessions.
	if _, err := service.DebugPendingDefers("missing", 1); err == nil {
		t.Fatal("DebugPendingDefers accepted unknown debug session")
	}
	if _, err := service.DebugGoroutineCreation("missing", 1); err == nil {
		t.Fatal("DebugGoroutineCreation accepted unknown debug session")
	}
	if _, err := service.debug.PendingDefers("missing", 1); err == nil {
		t.Fatal("PendingDefers accepted unknown debug session")
	}
	if _, err := service.debug.GoroutineCreation("missing", 1); err == nil {
		t.Fatal("GoroutineCreation accepted unknown debug session")
	}
}
