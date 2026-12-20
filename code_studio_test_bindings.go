package main

import (
	"context"

	"github.com/Andrea-Cavallo/adOmnia/internal/codestudio"
)

// StartTests avvia go test -json; l'albero dei risultati arriva con gli eventi tests.updated.
func (g *GoIDE) StartTests(request codestudio.TestRunRequest) (codestudio.TestRunSnapshot, error) {
	return g.service.StartTests(request)
}

// GetTestRun restituisce un'esecuzione di test con l'output di ogni nodo.
func (g *GoIDE) GetTestRun(runID string) (codestudio.TestRunSnapshot, error) {
	return g.service.GetTestRun(runID)
}

// GetTestOutput restituisce l'output di un solo test.
func (g *GoIDE) GetTestOutput(runID, nodeID string) (string, error) {
	return g.service.GetTestOutput(runID, nodeID)
}

// ListTestRuns restituisce le esecuzioni di test della sessione, dalla più recente.
func (g *GoIDE) ListTestRuns(sessionID string) ([]codestudio.TestRunSnapshot, error) {
	return g.service.ListTestRuns(sessionID)
}

// ListProfileFiles elenca i profili pprof (*.pprof) trovati nel progetto, per il Performance Studio.
func (g *GoIDE) ListProfileFiles(sessionID string) ([]codestudio.ProfileFile, error) {
	return g.service.ListProfileFiles(sessionID)
}

// CaptureLiveProfile salva nel progetto un profilo scaricato da /debug/pprof di un servizio locale.
func (g *GoIDE) CaptureLiveProfile(ctx context.Context, request codestudio.LiveProfileRequest) (codestudio.ProfileFile, error) {
	return g.service.CaptureLiveProfile(ctx, request)
}

// LoadProfile interpreta un profilo pprof del progetto in un report per il Performance Studio.
func (g *GoIDE) LoadProfile(sessionID, relativePath string) (codestudio.ProfileReport, error) {
	return g.service.LoadProfile(sessionID, relativePath)
}

// CaptureLiveTrace salva nel progetto una trace di esecuzione registrata da /debug/pprof/trace.
func (g *GoIDE) CaptureLiveTrace(ctx context.Context, request codestudio.LiveProfileRequest) (codestudio.ProfileFile, error) {
	return g.service.CaptureLiveTrace(ctx, request)
}

// ListTraceFiles elenca i file di esecuzione trace (`trace.out`, `*.trace`) del progetto.
func (g *GoIDE) ListTraceFiles(sessionID string) ([]codestudio.ProfileFile, error) {
	return g.service.ListTraceFiles(sessionID)
}

// LoadTrace interpreta un file trace del progetto in una timeline per il viewer.
func (g *GoIDE) LoadTrace(sessionID, relativePath string) (codestudio.TraceReport, error) {
	return g.service.LoadTrace(sessionID, relativePath)
}

// ListFuzzTargets elenca le funzioni Fuzz* con il corpus in testdata/fuzz e nella cache di Go.
func (g *GoIDE) ListFuzzTargets(sessionID string) ([]codestudio.FuzzTarget, error) {
	return g.service.ListFuzzTargets(sessionID)
}

// ReadFuzzInput interpreta un input del corpus fuzz.
func (g *GoIDE) ReadFuzzInput(sessionID, packageDir, target, source, name string) (codestudio.FuzzInputContent, error) {
	return g.service.ReadFuzzInput(sessionID, packageDir, target, source, name)
}

// PromoteFuzzInput copia un input generato in testdata/fuzz, dove ogni go test lo riesegue.
func (g *GoIDE) PromoteFuzzInput(sessionID, packageDir, target, name string) (string, error) {
	return g.service.PromoteFuzzInput(sessionID, packageDir, target, name)
}

// DeleteFuzzInput cancella un input dal corpus del progetto o dalla cache di Go.
func (g *GoIDE) DeleteFuzzInput(sessionID, packageDir, target, source, name string) error {
	return g.service.DeleteFuzzInput(sessionID, packageDir, target, source, name)
}

// PreviewTestRunnerInstall shows the command that installs a language's test runner (JUnit Console Launcher).
func (g *GoIDE) PreviewTestRunnerInstall(sessionID, languageID string) (codestudio.ServerInstallPreview, error) {
	return g.service.PreviewTestRunnerInstall(sessionID, languageID)
}

// InstallTestRunner installs a language's test runner in adOmnia's tools folder after confirmation.
func (g *GoIDE) InstallTestRunner(sessionID, languageID string, confirmed bool) (codestudio.Execution, error) {
	return g.service.InstallTestRunner(sessionID, languageID, confirmed)
}
