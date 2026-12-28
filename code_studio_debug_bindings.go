package main

import (
	"github.com/Andrea-Cavallo/adOmnia/internal/codestudio"
	"github.com/Andrea-Cavallo/adOmnia/internal/languages/java"
)

// DetectDelve individua dlv e ne legge la versione.
func (g *GoIDE) DetectDelve(sessionID string) (codestudio.DelveInfo, error) {
	return g.service.DetectDelve(sessionID)
}

// ConfigureDelve imposta un binario dlv personalizzato; vuoto ripristina la ricerca automatica.
func (g *GoIDE) ConfigureDelve(sessionID, binary string) error {
	return g.service.ConfigureDelve(sessionID, binary)
}

// DetectMake indica quale make userebbe la sessione per i Makefile del progetto.
func (g *GoIDE) DetectMake(sessionID string) (codestudio.MakeInfo, error) {
	return g.service.DetectMake(sessionID)
}

// ConfigureMake imposta un binario make personalizzato; vuoto ripristina la ricerca automatica.
func (g *GoIDE) ConfigureMake(sessionID, binary string) error {
	return g.service.ConfigureMake(sessionID, binary)
}

// InstallDelve installa dlv nella cartella strumenti di adOmnia dopo conferma esplicita.
func (g *GoIDE) InstallDelve(sessionID string, confirmed bool) (codestudio.Execution, error) {
	return g.service.InstallDelve(sessionID, confirmed)
}

// StartJavaDebug avvia il debug di una classe Java con `main` tramite il Java Debug Server di JDT LS.
func (g *GoIDE) StartJavaDebug(request codestudio.JavaDebugRequest) (codestudio.DebugSessionInfo, error) {
	return g.service.StartJavaDebug(request)
}

// StartDebug avvia una sessione Delve per un programma o un singolo test.
func (g *GoIDE) StartDebug(request codestudio.DebugRequest) (codestudio.DebugSessionInfo, error) {
	return g.service.StartDebug(request)
}

// StopDebug termina la sessione di debug e il processo debuggato.
func (g *GoIDE) StopDebug(debugID string) error {
	return g.service.StopDebug(debugID)
}

// DebugStep esegue continue, pause, next, stepIn o stepOut.
func (g *GoIDE) DebugStep(debugID, action string, threadID int) error {
	return g.service.DebugStep(debugID, action, threadID)
}

// DebugThreads elenca le goroutine della sessione di debug.
func (g *GoIDE) DebugThreads(debugID string) ([]codestudio.DebugThread, error) {
	return g.service.DebugThreads(debugID)
}

// DebugStackTrace restituisce i frame di una goroutine.
func (g *GoIDE) DebugStackTrace(debugID string, threadID int) ([]codestudio.DebugFrame, error) {
	return g.service.DebugStackTrace(debugID, threadID)
}

// DebugGoroutines restituisce le goroutine della pausa corrente per la vista Concurrency.
func (g *GoIDE) DebugGoroutines(debugID string) (codestudio.GoroutineOverview, error) {
	return g.service.DebugGoroutines(debugID)
}

// DebugScopes restituisce gli scope di un frame.
func (g *GoIDE) DebugScopes(debugID string, frameID int) ([]codestudio.DebugScope, error) {
	return g.service.DebugScopes(debugID, frameID)
}

// DebugReadMemory legge la memoria da un indirizzo o dall'indirizzo di un'espressione nel frame.
func (g *GoIDE) DebugReadMemory(debugID, location string, length, frameID int) (codestudio.DebugMemory, error) {
	return g.service.DebugReadMemory(debugID, location, length, frameID)
}

// DebugShowRegisters mostra o nasconde lo scope Registers nelle variabili dei frame.
func (g *GoIDE) DebugShowRegisters(debugID string, show bool) error {
	return g.service.DebugShowRegisters(debugID, show)
}

// DebugDisassemble restituisce il codice macchina attorno all'istruzione corrente di un frame.
func (g *GoIDE) DebugDisassemble(debugID, address string, before, after int) ([]codestudio.DebugInstruction, error) {
	return g.service.DebugDisassemble(debugID, address, before, after)
}

// DebugVariables espande un riferimento a variabili.
func (g *GoIDE) DebugVariables(debugID string, reference int) ([]codestudio.DebugVariable, error) {
	return g.service.DebugVariables(debugID, reference)
}

// DebugEvaluate valuta un'espressione nel frame indicato.
func (g *GoIDE) DebugEvaluate(debugID, expression string, frameID int, context string) (codestudio.EvaluateResult, error) {
	return g.service.DebugEvaluate(debugID, expression, frameID, context)
}

// ListDebugSessions elenca le sessioni di debug del progetto.
func (g *GoIDE) ListDebugSessions(sessionID string) ([]codestudio.DebugSessionInfo, error) {
	return g.service.ListDebugSessions(sessionID)
}

// SetBreakpoints sostituisce i breakpoint di un file (con condizione, hit count o logpoint) e li applica alle sessioni attive.
func (g *GoIDE) SetBreakpoints(sessionID, relativePath string, breakpoints []codestudio.Breakpoint) ([]codestudio.BreakpointState, error) {
	return g.service.SetBreakpoints(sessionID, relativePath, breakpoints)
}

// ListFunctionBreakpoints restituisce i breakpoint di funzione e il panic breakpoint del progetto.
func (g *GoIDE) ListFunctionBreakpoints(sessionID string) (codestudio.FunctionBreakpointsView, error) {
	return g.service.ListFunctionBreakpoints(sessionID)
}

// SetFunctionBreakpoints sostituisce i breakpoint di funzione e il panic breakpoint del progetto.
func (g *GoIDE) SetFunctionBreakpoints(sessionID string, settings codestudio.FunctionBreakpointSettings) (codestudio.FunctionBreakpointsView, error) {
	return g.service.SetFunctionBreakpoints(sessionID, settings)
}

// ListExceptionBreakpoints restituisce i breakpoint su eccezione del progetto.
func (g *GoIDE) ListExceptionBreakpoints(sessionID string) (codestudio.ExceptionBreakpointsView, error) {
	return g.service.ListExceptionBreakpoints(sessionID)
}

// SetExceptionBreakpoints sostituisce i breakpoint su eccezione del progetto e li applica alle sessioni attive.
func (g *GoIDE) SetExceptionBreakpoints(sessionID string, settings codestudio.ExceptionBreakpointSettings) (codestudio.ExceptionBreakpointsView, error) {
	return g.service.SetExceptionBreakpoints(sessionID, settings)
}

// DebugRunToCursor riprende il programma in pausa fino alla riga indicata.
func (g *GoIDE) DebugRunToCursor(debugID, relativePath string, line, threadID int) error {
	return g.service.DebugRunToCursor(debugID, relativePath, line, threadID)
}

// ListBreakpoints restituisce i breakpoint salvati della sessione.
func (g *GoIDE) ListBreakpoints(sessionID string) ([]codestudio.FileBreakpoints, error) {
	return g.service.ListBreakpoints(sessionID)
}

// StartPythonDebug avvia il debug di uno script, di un modulo o di test pytest con debugpy.
func (g *GoIDE) StartPythonDebug(request codestudio.PythonDebugRequest) (codestudio.DebugSessionInfo, error) {
	return g.service.StartPythonDebug(request)
}

// StartRustDebug avvia il debug di un bin o di un example Cargo con CodeLLDB.
func (g *GoIDE) StartRustDebug(request codestudio.RustDebugRequest) (codestudio.DebugSessionInfo, error) {
	return g.service.StartRustDebug(request)
}

// StartNativeDebug avvia il debug di un eseguibile nativo (C/C++, Objective-C, Zig, Swift) con CodeLLDB.
func (g *GoIDE) StartNativeDebug(request codestudio.NativeDebugRequest) (codestudio.DebugSessionInfo, error) {
	return g.service.StartNativeDebug(request)
}

// PreviewRustDebuggerInstall mostra il comando esatto che installerebbe CodeLLDB.
func (g *GoIDE) PreviewRustDebuggerInstall(sessionID string) (codestudio.ServerInstallPreview, error) {
	return g.service.PreviewRustDebuggerInstall(sessionID)
}

// InstallRustDebugger installa CodeLLDB (release pinnata, checksum verificato) dopo conferma.
func (g *GoIDE) InstallRustDebugger(sessionID string, confirmed bool) (codestudio.Execution, error) {
	return g.service.InstallRustDebugger(sessionID, confirmed)
}

// PreviewDebuggerInstall mostra il comando esatto che installerebbe il debugger del linguaggio
// (PHP: VSIX pinnato; C/C++ e nativi: CodeLLDB).
func (g *GoIDE) PreviewDebuggerInstall(sessionID, languageID string) (codestudio.ServerInstallPreview, error) {
	return g.service.PreviewDebuggerInstall(sessionID, languageID)
}

// InstallDebugger installa il debugger del linguaggio dopo conferma esplicita; il comando gira nella
// console Run e non tocca progetto né strumenti globali.
func (g *GoIDE) InstallDebugger(sessionID, languageID string, confirmed bool) (codestudio.Execution, error) {
	return g.service.InstallDebugger(sessionID, languageID, confirmed)
}

// StartWebDebug avvia il debug JS/TS con js-debug: un file del progetto o lo script del package manager.
func (g *GoIDE) StartWebDebug(request codestudio.WebDebugRequest) (codestudio.DebugSessionInfo, error) {
	return g.service.StartWebDebug(request)
}

// PreviewWebDebuggerInstall mostra il comando esatto che installerebbe js-debug.
func (g *GoIDE) PreviewWebDebuggerInstall(sessionID string) (codestudio.ServerInstallPreview, error) {
	return g.service.PreviewWebDebuggerInstall(sessionID)
}

// InstallWebDebugger installa js-debug (release pinnata, checksum verificato) dopo conferma.
func (g *GoIDE) InstallWebDebugger(sessionID string, confirmed bool) (codestudio.Execution, error) {
	return g.service.InstallWebDebugger(sessionID, confirmed)
}

// CamelDebugStatus dice se il route debugger Camel è pronto: adapter, JDK, dipendenze per modulo, JVM locali.
func (g *GoIDE) CamelDebugStatus(sessionID string) (codestudio.CamelDebugStatus, error) {
	return g.service.CamelDebugStatus(sessionID)
}

// PreviewCamelDebuggerInstall mostra il comando che scarica il Camel Debug Adapter.
func (g *GoIDE) PreviewCamelDebuggerInstall(sessionID string) (codestudio.ServerInstallPreview, error) {
	return g.service.PreviewCamelDebuggerInstall(sessionID)
}

// InstallCamelDebugger scarica il Camel Debug Adapter nella cartella strumenti dopo la conferma.
func (g *GoIDE) InstallCamelDebugger(sessionID string, confirmed bool) (codestudio.Execution, error) {
	return g.service.InstallCamelDebugger(sessionID, confirmed)
}

// CamelDebugSetup prepara (in anteprima) l'aggiunta di camel-debug al build file di un modulo.
func (g *GoIDE) CamelDebugSetup(sessionID, moduleRoot string) (codestudio.WorkspaceChange, error) {
	return g.service.CamelDebugSetup(sessionID, moduleRoot)
}

// StartCamelDebug collega il route debugger Camel a una JVM in esecuzione.
func (g *GoIDE) StartCamelDebug(sessionID string, target java.CamelDebugTarget) (codestudio.DebugSessionInfo, error) {
	return g.service.StartCamelDebug(sessionID, target)
}

// PreviewSystemToolInstall mostra il comando che installerebbe un tool di sistema non trovato (g++, cmake, php…).
func (g *GoIDE) PreviewSystemToolInstall(sessionID, tool string) (codestudio.ServerInstallPreview, error) {
	return g.service.PreviewSystemToolInstall(sessionID, tool)
}

// InstallSystemTool installa il tool con il gestore di pacchetti del sistema dopo conferma.
func (g *GoIDE) InstallSystemTool(sessionID, tool string, confirmed bool) (codestudio.Execution, error) {
	return g.service.InstallSystemTool(sessionID, tool, confirmed)
}
