package codestudio

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/run"
	"github.com/Andrea-Cavallo/adOmnia/internal/languages/python"
)

func pcovOpenPythonProject(t *testing.T) (*Service, string, string) {
	t.Helper()
	root := t.TempDir()
	writeFixtureFiles(t, root, map[string]string{
		"ml/pyproject.toml":           "[project]\nname = 'ml'\nrequires-python = '>=3.10'\n",
		"ml/requirements.txt":         "pytest==9.1.1\n",
		"ml/uv.lock":                  "version = 1\n",
		"ml/app.py":                   "print('hi')\n",
		"ml/.venv/" + venvInterpreter: "",
	})
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	session, err := service.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}
	return service, string(session.ID), root
}

func TestPythonCoverageRejectsUnknownSessionAndBadUnits(t *testing.T) {
	service, id, root := pcovOpenPythonProject(t)
	if _, err := service.PythonInterpreters("missing"); err == nil {
		t.Fatal("PythonInterpreters accepted an unknown session")
	}
	if _, err := service.PythonUnitInterpreters("missing", ""); err == nil {
		t.Fatal("PythonUnitInterpreters accepted an unknown session")
	}
	if err := service.SetPythonInterpreter("missing", "", ""); err == nil {
		t.Fatal("SetPythonInterpreter accepted an unknown session")
	}
	if _, err := service.PythonEnvironment("missing", ""); err == nil {
		t.Fatal("PythonEnvironment accepted an unknown session")
	}
	if _, err := service.CreatePythonEnvironment("missing", "", "", true); err == nil {
		t.Fatal("CreatePythonEnvironment accepted an unknown session")
	}
	if _, err := service.InstallPythonDependencies("missing", "", true); err == nil {
		t.Fatal("InstallPythonDependencies accepted an unknown session")
	}
	if _, err := service.InstallPythonTool("missing", "", "debugpy", true); err == nil {
		t.Fatal("InstallPythonTool accepted an unknown session")
	}
	if _, err := service.PythonDependencies("missing"); err == nil {
		t.Fatal("PythonDependencies accepted an unknown session")
	}

	for _, bad := range []string{"../outside", "missing", "ml/pyproject.toml"} {
		if _, err := service.PythonUnitInterpreters(id, bad); err == nil {
			t.Fatalf("PythonUnitInterpreters accepted unit %q", bad)
		}
		if _, err := service.PythonEnvironment(id, bad); err == nil {
			t.Fatalf("PythonEnvironment accepted unit %q", bad)
		}
		if err := service.SetPythonInterpreter(id, bad, ""); err == nil {
			t.Fatalf("SetPythonInterpreter accepted unit %q", bad)
		}
		if _, err := service.CreatePythonEnvironment(id, bad, "", true); err == nil {
			t.Fatalf("CreatePythonEnvironment accepted unit %q", bad)
		}
		if _, err := service.InstallPythonDependencies(id, bad, true); err == nil {
			t.Fatalf("InstallPythonDependencies accepted unit %q", bad)
		}
	}

	// pythonEnvironmentDirectory covers empty/valid/escaping/missing/file branches directly.
	if directory, err := pythonEnvironmentDirectory(root, "  "); err != nil || directory != root {
		t.Fatalf("empty unit = %q, %v", directory, err)
	}
	if directory, err := pythonEnvironmentDirectory(root, "ml"); err != nil || !strings.HasSuffix(filepath.ToSlash(directory), "/ml") {
		t.Fatalf("ml unit = %q, %v", directory, err)
	}
	if _, err := pythonEnvironmentDirectory(root, "../escape"); err == nil {
		t.Fatal("escaping unit accepted")
	}
	if _, err := pythonEnvironmentDirectory(root, "no-such-unit"); err == nil {
		t.Fatal("missing unit accepted")
	}
	if _, err := pythonEnvironmentDirectory(root, "ml/app.py"); err == nil {
		t.Fatal("file unit accepted")
	}
}

func TestPythonCoverageReportsDependenciesAndInterpreters(t *testing.T) {
	service, id, _ := pcovOpenPythonProject(t)
	report, err := service.PythonUnitInterpreters(id, "ml")
	if err != nil {
		t.Fatal(err)
	}
	if report.Probed {
		t.Fatal("untrusted project must not probe interpreters")
	}
	if _, err := service.SetToolAuthorization(id, true); err != nil {
		t.Fatal(err)
	}
	probed, err := service.PythonUnitInterpreters(id, "ml")
	if err != nil {
		t.Fatal(err)
	}
	if !probed.Probed {
		t.Fatal("authorized project must probe interpreters")
	}
	if probed.RequiresPython != ">=3.10" {
		t.Fatalf("requires-python = %q", probed.RequiresPython)
	}
	plan, err := service.PythonEnvironment(id, "ml")
	if err != nil {
		t.Fatal(err)
	}
	if plan.Root != "ml" || plan.Manager != python.ManagerUV || plan.Lockfile != "uv.lock" {
		t.Fatalf("plan = %+v", plan)
	}
	units, err := service.PythonDependencies(id)
	if err != nil {
		t.Fatal(err)
	}
	if len(units) != 1 || units[0].Unit != "ml" || units[0].Manager != python.ManagerUV || len(units[0].Dependencies) == 0 {
		t.Fatalf("dependencies = %+v", units)
	}
	if _, err := service.PythonInterpreters(id); err != nil {
		t.Fatal(err)
	}
}

func TestPythonCoverageGuardsCreateInstallAndTools(t *testing.T) {
	service, id, root := pcovOpenPythonProject(t)
	if _, err := service.CreatePythonEnvironment(id, "ml", "", true); err == nil || !strings.Contains(err.Error(), "authorize") {
		t.Fatalf("untrusted create = %v", err)
	}
	if _, err := service.InstallPythonDependencies(id, "ml", true); err == nil || !strings.Contains(err.Error(), "authorize") {
		t.Fatalf("untrusted install = %v", err)
	}
	if _, err := service.InstallPythonTool(id, "", "debugpy", true); err == nil || !strings.Contains(err.Error(), "authorize") {
		t.Fatalf("untrusted tool install = %v", err)
	}
	if _, err := service.SetToolAuthorization(id, true); err != nil {
		t.Fatal(err)
	}
	if _, err := service.CreatePythonEnvironment(id, "ml", "", false); err == nil || !strings.Contains(err.Error(), "confirm") {
		t.Fatalf("unconfirmed create = %v", err)
	}
	if _, err := service.InstallPythonDependencies(id, "ml", false); err == nil || !strings.Contains(err.Error(), "confirm") {
		t.Fatalf("unconfirmed install = %v", err)
	}
	if _, err := service.InstallPythonTool(id, "", "debugpy", false); err == nil || !strings.Contains(err.Error(), "confirm") {
		t.Fatalf("unconfirmed tool = %v", err)
	}
	if _, err := service.InstallPythonTool(id, "", "unknown-tool", true); err == nil || !strings.Contains(err.Error(), "unknown Python tool") {
		t.Fatalf("unknown tool = %v", err)
	}
	// The environment already exists, so creating it again is refused before any process starts.
	if _, err := service.CreatePythonEnvironment(id, "ml", "", true); err == nil || !strings.Contains(err.Error(), "environment") {
		t.Fatalf("create over existing environment = %v", err)
	}
	// Missing environment: installation is refused because there is nothing to install into.
	if _, err := service.InstallPythonDependencies(id, "", true); err == nil {
		t.Fatal("install without environment should fail")
	}
	// Missing executable is reported by the process manager.
	missing := filepath.Join(t.TempDir(), "missing-python.exe")
	if _, err := service.InstallPythonTool(id, missing, "debugpy", true); err == nil {
		t.Fatal("installing a tool into a missing interpreter should fail")
	}

	// Set/clear an interpreter selection at unit and project level.
	if err := service.SetPythonInterpreter(id, "ml", filepath.Join(t.TempDir(), "missing.exe")); err == nil {
		t.Fatal("a missing interpreter must be rejected")
	}
	saved := filepath.Join(t.TempDir(), "python.exe")
	if err := os.WriteFile(saved, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := service.SetPythonInterpreter(id, "ml", saved); err != nil {
		t.Fatal(err)
	}
	if got := python.ProjectInterpreter(root, filepath.Join(root, "ml")); got != saved {
		t.Fatalf("saved unit interpreter = %q, want %q", got, saved)
	}
	if err := service.SetPythonInterpreter(id, "ml", ""); err != nil {
		t.Fatal(err)
	}
	if err := service.SetPythonInterpreter(id, "", ""); err != nil {
		t.Fatal(err)
	}
	_ = root
}

func TestPythonCoverageStartEnvironmentCommandAndHelpers(t *testing.T) {
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	session := Session{ID: "py-cov"}
	directory := t.TempDir()

	if _, err := service.startEnvironmentCommand(session, directory, python.CommandPlan{}, "fallback reason"); err == nil || !strings.Contains(err.Error(), "fallback reason") {
		t.Fatalf("unavailable plan fallback = %v", err)
	}
	if _, err := service.startEnvironmentCommand(session, directory, python.CommandPlan{Reason: "explicit reason"}, "fallback"); err == nil || !strings.Contains(err.Error(), "explicit reason") {
		t.Fatalf("unavailable plan reason = %v", err)
	}
	if _, err := service.startEnvironmentCommand(session, directory, python.CommandPlan{Available: true, Executable: filepath.Join(directory, "not-python")}, "fallback"); err == nil {
		t.Fatal("invalid plan command must be rejected")
	}

	root := t.TempDir()
	writeFixtureFiles(t, root, map[string]string{
		"pyproject.toml":           "[project]\nname = 'p'\n",
		"requirements.txt":         "pytest==9.1.1\n",
		".venv/" + venvInterpreter: "",
		"pyproject.toml.backup":    "x",
	})
	// pythonBaseInterpreter must not panic without any interpreter.
	_ = pythonBaseInterpreter(root, root)
	_ = pythonBaseInterpreter(root, filepath.Join(root, "missing"))
	if err := run.ValidateTarget(root, root, "."); err != nil {
		t.Fatal(err)
	}
}
