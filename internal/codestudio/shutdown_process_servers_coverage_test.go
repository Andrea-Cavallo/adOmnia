package codestudio

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/process"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/startup"
)

func TestShutdownCoverageInterruptHelperAndErrors(t *testing.T) {
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)

	// On Unix there is no helper: InterruptHelperPath is empty.
	if helper := process.InterruptHelperPath(); helper == "" {
		if got, err := service.interruptHelper(context.Background(), executable{}); err != nil || got != "" {
			t.Fatalf("unix interruptHelper = %q, %v", got, err)
		}
	} else {
		// Point the cache directory into a temp folder.
		cacheRoot := t.TempDir()
		t.Setenv("LocalAppData", cacheRoot)
		t.Setenv("XDG_CACHE_HOME", cacheRoot)
		helper := process.InterruptHelperPath()
		if helper == "" {
			t.Skip("helper path depends on platform environment")
		}
		built := executable{goBinary: filepath.Join(cacheRoot, "missing-go"), environment: os.Environ()}
		if _, err := service.interruptHelper(context.Background(), built); err == nil {
			t.Fatal("interruptHelper with missing go binary should fail")
		} else if _, ok := errors.AsType[*shutdownError](err); !ok || !strings.Contains(err.Error(), "building the interrupt helper") {
			t.Fatalf("interruptHelper error = %T %v", err, err)
		}
		if err := os.MkdirAll(filepath.Dir(helper), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(helper, []byte("cached"), 0o755); err != nil {
			t.Fatal(err)
		}
		got, err := service.interruptHelper(context.Background(), built)
		if err != nil || got != helper {
			t.Fatalf("cached interruptHelper = %q, %v", got, err)
		}
	}

	// shutdownError is a normal error.
	if err := (&shutdownError{message: "boom"}).Error(); !strings.Contains(err, "boom") {
		t.Fatalf("shutdownError = %q", err)
	}
}

func TestShutdownCoverageAnalysisValidationErrors(t *testing.T) {
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	if _, err := service.ShutdownAnalysis("missing", ".", "", 5); err == nil {
		t.Fatal("ShutdownAnalysis accepted unknown session")
	}
	root := t.TempDir()
	writeFixtureFile(t, root, "main.go", "package main\n\nfunc main() {}\n")
	session, err := service.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}
	id := string(session.ID)
	if _, err := service.ShutdownAnalysis(id, ".", "", 5); err == nil || !strings.Contains(err.Error(), "trust") {
		t.Fatalf("untrusted shutdown = %v", err)
	}
	if _, err := service.SetToolAuthorization(id, true); err != nil {
		t.Fatal(err)
	}
	// Invalid target is rejected before building.
	if _, err := service.ShutdownAnalysis(id, "../outside", "", 5); err == nil {
		t.Fatal("escaping target accepted")
	}
	// Missing go binary fails cleanly after normalizing target/health/grace branches.
	t.Setenv("PATH", t.TempDir())
	if err := service.toolchain.Configure(SessionID(id), ToolchainConfiguration{}); err != nil {
		t.Fatal(err)
	}
	if _, err := service.ShutdownAnalysis(id, "  ", "health", 0); err == nil {
		t.Fatal("shutdown with missing go should fail")
	}
	if _, err := service.ShutdownAnalysis(id, ".", "/health", 999); err == nil {
		t.Fatal("shutdown with missing go should fail")
	}
	_ = startup.Options{}
}

func TestProcessListCoverageListsProcesses(t *testing.T) {
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	processes, err := service.ListProcesses()
	if err != nil {
		t.Fatalf("ListProcesses: %v", err)
	}
	own := os.Getpid()
	for index, process := range processes {
		if process.PID <= 0 {
			t.Fatalf("invalid pid in %+v", process)
		}
		if process.PID == own {
			t.Fatal("own process must not be listed")
		}
		if index > 0 && processes[index-1].PID < process.PID {
			t.Fatalf("processes not sorted descending at %d: %+v", index, processes[index-1:index+1])
		}
	}
	if len(processes) > maxListedProcesses {
		t.Fatalf("too many processes: %d", len(processes))
	}
}

func TestServersCoverageErrorsAndPerUnitSpec(t *testing.T) {
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	if _, err := service.serverProvider("no-such-language"); err == nil {
		t.Fatal("serverProvider accepted unknown language")
	}
	if _, err := service.ProvidedLanguageServers("missing"); err == nil {
		t.Fatal("ProvidedLanguageServers accepted unknown session")
	}
	if _, err := service.StartProvidedLanguageServer("missing", "go"); err == nil {
		t.Fatal("StartProvidedLanguageServer accepted unknown session")
	}
	if err := service.StopProvidedLanguageServer("missing", "go"); err == nil {
		t.Fatal("StopProvidedLanguageServer accepted unknown session")
	}
	if _, err := service.ProvidedLanguageServerStatus("missing", "go"); err == nil {
		t.Fatal("ProvidedLanguageServerStatus accepted unknown session")
	}
	if _, err := service.PreviewServerInstall("missing", "go"); err == nil {
		t.Fatal("PreviewServerInstall accepted unknown session")
	}
	if _, err := service.InstallProvidedLanguageServer("missing", "go", true); err == nil {
		t.Fatal("InstallProvidedLanguageServer accepted unknown session")
	}

	root := t.TempDir()
	session, err := service.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}
	id := string(session.ID)
	if _, err := service.InstallProvidedLanguageServer(id, "go", false); err == nil || !strings.Contains(err.Error(), "confirm") {
		t.Fatalf("unconfirmed install = %v", err)
	}
	if _, err := service.InstallProvidedLanguageServer(id, "go", true); err == nil || !strings.Contains(err.Error(), "trust") {
		t.Fatalf("untrusted install = %v", err)
	}
	if _, err := service.SetToolAuthorization(id, true); err != nil {
		t.Fatal(err)
	}
	if _, err := service.StartProvidedLanguageServer(id, "no-such-language"); err == nil {
		t.Fatal("StartProvidedLanguageServer accepted unknown language")
	}
	if _, err := service.PreviewServerInstall(id, "no-such-language"); err == nil {
		t.Fatal("PreviewServerInstall accepted unknown language")
	}
	// Go has no managed server provider.
	if _, err := service.StartProvidedLanguageServer(id, "go"); err == nil || !strings.Contains(err.Error(), "no managed language server") {
		t.Fatalf("StartProvidedLanguageServer(go) = %v", err)
	}
	if _, err := service.PreviewServerInstall(id, "go"); err == nil {
		t.Fatal("PreviewServerInstall(go) succeeded")
	}

	servers, err := service.ProvidedLanguageServers(id)
	if err != nil {
		t.Fatal(err)
	}
	for _, server := range servers {
		if server.Language == "" {
			t.Fatalf("server without language: %+v", server)
		}
	}
	if servers == nil {
		// Some catalog is always expected to expose managed servers; just ensure no panic.
		t.Log("no managed language servers in catalog")
	}
	// Unknown language IDs are skipped by providedServers.
	if got := service.providedServers(session, []string{"no-such-language"}); len(got) != 0 {
		t.Fatalf("providedServers unknown = %+v", got)
	}
	if got := service.perUnitSpec("no-such-language", root); got != nil {
		t.Fatal("perUnitSpec unknown language != nil")
	}
	// Stop/Status on a language without a running server succeed.
	if err := service.StopProvidedLanguageServer(id, "go"); err != nil {
		t.Fatal(err)
	}
	if status, err := service.ProvidedLanguageServerStatus(id, "go"); err != nil || status.Language != "go" {
		t.Fatalf("status = %+v, %v", status, err)
	}

	// runInstallPlan propagates Prepare failures and process start errors.
	if _, err := service.runInstallPlan(session, ServerInstallPreview{Prepare: func() error { return os.ErrPermission }}); err == nil || !strings.Contains(err.Error(), "prepare the tools folder") {
		t.Fatalf("runInstallPlan prepare = %v", err)
	}
	if _, err := service.runInstallPlan(session, ServerInstallPreview{Executable: filepath.Join(root, "missing-tool"), Directory: root, Command: "missing"}); err == nil {
		t.Fatal("runInstallPlan with missing executable should fail")
	}
	_ = startup.Options{}
}
