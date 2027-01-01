package rust

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/toolmanifest"
)

// TestCovRustVerifyManagedRustAnalyzerRejectsUnreadableReport: un report di installazione
// illeggibile non verifica l'installazione gestita di rust-analyzer.
func TestCovRustVerifyManagedRustAnalyzerRejectsUnreadableReport(t *testing.T) {
	tools := t.TempDir()
	writeFile(t, rustAnalyzerDirectory(tools), toolmanifest.ReportFile, "this is not json")
	if err := verifyManagedRustAnalyzer(tools); err == nil || !strings.Contains(err.Error(), "not verified") {
		t.Fatalf("err = %v", err)
	}
}

// TestCovRustVerifyManagedRustAnalyzerRejectsMismatchedReport: un report valido ma di un'altra
// versione non corrisponde al release pinnato: l'installazione non viene usata.
func TestCovRustVerifyManagedRustAnalyzerRejectsMismatchedReport(t *testing.T) {
	_ = pinnedRustAnalyzerAsset(t)
	tools := t.TempDir()
	report := `{"tool":"rust-analyzer","version":"0.0.0","artifacts":[{"name":"other.zip","version":"0.0.0","url":"https://example.invalid/x","sha256":"` + strings.Repeat("a", 64) + `"}]}`
	writeFile(t, rustAnalyzerDirectory(tools), toolmanifest.ReportFile, report)
	if err := verifyManagedRustAnalyzer(tools); err == nil || !strings.Contains(err.Error(), "does not match the pinned") {
		t.Fatalf("err = %v", err)
	}
}

// TestCovRustVerifyManagedRustAnalyzerNeedsTheBinary: report pinnato valido ma binario mancante:
// l'installazione non è utilizzabile e va reinstallata.
func TestCovRustVerifyManagedRustAnalyzerNeedsTheBinary(t *testing.T) {
	asset := pinnedRustAnalyzerAsset(t)
	tools := t.TempDir()
	report, err := rustAnalyzerReport(asset)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, rustAnalyzerDirectory(tools), toolmanifest.ReportFile, string(report))
	if err := verifyManagedRustAnalyzer(tools); err == nil || !strings.Contains(err.Error(), "no binary") {
		t.Fatalf("err = %v", err)
	}
}

// TestCovRustStandaloneInstallPlanPrepareCreatesTheDirectory: il piano standalone si costruisce
// con strumenti finti (nessun download) e il suo Prepare crea la cartella dell'installazione.
func TestCovRustStandaloneInstallPlanPrepareCreatesTheDirectory(t *testing.T) {
	asset := pinnedRustAnalyzerAsset(t)
	tools := t.TempDir()
	plan, err := rustAnalyzerStandaloneInstallPlan(tools)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Task != rustAnalyzerInstallTask || plan.Directory != tools || len(plan.Languages) != 1 || plan.Languages[0] != ID {
		t.Fatalf("plan = %+v", plan)
	}
	if !strings.Contains(plan.Command, asset.sha256) || !strings.Contains(plan.Note, asset.name) {
		t.Fatalf("plan does not pin the asset: command=%q note=%q", plan.Command, plan.Note)
	}
	if runtime.GOOS == "windows" && (plan.Executable != "powershell.exe" || len(plan.Arguments) != 4 || plan.Arguments[0] != "-NoProfile") {
		t.Fatalf("windows command = %q %v", plan.Executable, plan.Arguments)
	}
	directory := rustAnalyzerDirectory(tools)
	if _, err := os.Stat(directory); !os.IsNotExist(err) {
		t.Fatalf("the install directory must not exist before Prepare: %v", err)
	}
	if err := plan.Prepare(); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(directory); err != nil || !info.IsDir() {
		t.Fatalf("Prepare must create %s: info=%v err=%v", directory, info, err)
	}
}

// TestCovRustRustInstallPlanBuildsThePlatformCommand: RustInstallPlan costruisce il comando della
// piattaforma con un installer finto (winget su Windows, sh altrove): nessun download reale.
func TestCovRustRustInstallPlanBuildsThePlatformCommand(t *testing.T) {
	original := lookPath
	defer func() { lookPath = original }()
	if runtime.GOOS == "windows" {
		lookPath = func(name string) (string, error) {
			if name == "winget.exe" {
				return filepath.Join(t.TempDir(), "winget.exe"), nil
			}
			return "", errNotFound
		}
	} else {
		lookPath = func(name string) (string, error) {
			if name == "sh" {
				return "/bin/sh", nil
			}
			return "", errNotFound
		}
	}
	plan, err := New().RustInstallPlan()
	if err != nil {
		t.Fatal(err)
	}
	if plan.Task != "install-rust" || len(plan.Languages) != 1 || plan.Languages[0] != ID {
		t.Fatalf("plan = %+v", plan)
	}
	if runtime.GOOS == "windows" {
		if !strings.Contains(plan.Command, "winget install --id Rustlang.Rustup") || !strings.Contains(plan.Note, "Visual Studio") {
			t.Fatalf("windows plan = %+v", plan)
		}
	} else if plan.Executable != "/bin/sh" || !strings.Contains(plan.Command, "https://sh.rustup.rs") {
		t.Fatalf("posix plan = %+v", plan)
	}
}

// TestCovRustRustInstallPlanWithoutInstallerPointsToRustup: senza installer (winget o sh) il piano
// rimanda alla pagina ufficiale di rustup invece di proporne uno che non può partire.
func TestCovRustRustInstallPlanWithoutInstallerPointsToRustup(t *testing.T) {
	original := lookPath
	lookPath = func(string) (string, error) { return "", errNotFound }
	defer func() { lookPath = original }()
	if _, err := New().RustInstallPlan(); err == nil || !strings.Contains(err.Error(), RustupURL) {
		t.Fatalf("err = %v", err)
	}
}
