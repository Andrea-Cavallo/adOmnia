package main

import (
	"context"

	"github.com/Andrea-Cavallo/adOmnia/internal/codestudio"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/run"
)

// GetRunSchema restituisce i campi che il linguaggio aggiunge a una configurazione Run del kind dato.
func (g *GoIDE) GetRunSchema(languageID, kind string) run.FieldSchema {
	return g.service.GetRunSchema(languageID, kind)
}

// GetRunSuggestions propone configurazioni Run per ogni unità di build del progetto.
func (g *GoIDE) GetRunSuggestions(sessionID string) ([]run.Suggestion, error) {
	return g.service.GetRunSuggestions(sessionID)
}

// StartConfiguredBuild compila una configurazione con tutti i suoi parametri.
func (g *GoIDE) StartConfiguredBuild(sessionID, configID string) (codestudio.Execution, error) {
	return g.service.StartConfiguredBuild(sessionID, configID)
}

// StartJavaMain esegue una classe Java con `main` (▶ nel gutter) senza una configurazione salvata.
func (g *GoIDE) StartJavaMain(sessionID, relativeFile, mainClass string) (codestudio.Execution, error) {
	return g.service.StartJavaMain(sessionID, relativeFile, mainClass)
}

// ListProcesses elenca i processi locali per Attach to Process.
func (g *GoIDE) ListProcesses() ([]codestudio.ProcessInfo, error) {
	return g.service.ListProcesses()
}

// StartRun avvia una build, run o tidy con argomenti strutturati.
func (g *GoIDE) StartRun(request codestudio.RunRequest) (codestudio.Execution, error) {
	return g.service.StartRun(request)
}

// StopRun arresta in modo idempotente l'esecuzione indicata.
func (g *GoIDE) StopRun(runID string) error {
	return g.service.StopRun(runID)
}

// RestartRun riavvia la configurazione associata a un'esecuzione.
func (g *GoIDE) RestartRun(runID string) (codestudio.Execution, error) {
	return g.service.RestartRun(runID)
}

// WriteRunInput invia input alla console dell'esecuzione indicata.
func (g *GoIDE) WriteRunInput(runID, text string) error {
	return g.service.WriteRunInput(runID, text)
}

// ForgetRun chiude dalla lista un'esecuzione terminata.
func (g *GoIDE) ForgetRun(runID string) error {
	return g.service.ForgetRun(runID)
}

// ListRuns restituisce le esecuzioni note per una sessione.
func (g *GoIDE) ListRuns(sessionID string) ([]codestudio.Execution, error) {
	return g.service.ListRuns(sessionID)
}

// HasActiveRuns indica se la sessione possiede processi attivi.
func (g *GoIDE) HasActiveRuns(sessionID string) bool {
	return g.service.HasActiveRuns(sessionID)
}

// settleCancelled trasforma in successo vuoto una chiamata annullata dal frontend: il runtime Wails
// scarta il risultato, mentre un errore arrivato dopo la cancellazione diventerebbe una rejection non gestita.
func settleCancelled[T any](ctx context.Context, value T, err error) (T, error) {
	if err != nil && ctx.Err() != nil {
		var zero T
		return zero, nil
	}
	return value, err
}

// ListRunConfigurations elenca le configurazioni Run salvate della sessione.
func (g *GoIDE) ListRunConfigurations(sessionID string) ([]codestudio.RunConfiguration, error) {
	return g.service.ListRunConfigurations(sessionID)
}

// ListRunTargets discovers runnable main packages across the project's language units.
func (g *GoIDE) ListRunTargets(sessionID string) ([]run.RunTarget, error) {
	return g.service.ListRunTargets(sessionID)
}

// SaveRunConfiguration crea o aggiorna una configurazione Run validata.
func (g *GoIDE) SaveRunConfiguration(sessionID string, config codestudio.RunConfiguration) (codestudio.RunConfiguration, error) {
	return g.service.SaveRunConfiguration(sessionID, config)
}

// DuplicateRunConfiguration copia una configurazione esistente.
func (g *GoIDE) DuplicateRunConfiguration(sessionID, configID string) (codestudio.RunConfiguration, error) {
	return g.service.DuplicateRunConfiguration(sessionID, configID)
}

// RenameRunConfiguration rinomina una configurazione esistente.
func (g *GoIDE) RenameRunConfiguration(sessionID, configID, name string) (codestudio.RunConfiguration, error) {
	return g.service.RenameRunConfiguration(sessionID, configID, name)
}

// ReorderRunConfigurations applica l'ordine scelto dall'utente.
func (g *GoIDE) ReorderRunConfigurations(sessionID string, configIDs []string) ([]codestudio.RunConfiguration, error) {
	return g.service.ReorderRunConfigurations(sessionID, configIDs)
}

// DeleteRunConfiguration elimina una configurazione salvata.
func (g *GoIDE) DeleteRunConfiguration(sessionID, configID string) error {
	return g.service.DeleteRunConfiguration(sessionID, configID)
}

// SetSharedEnvironment applica a ogni run le variabili dell'environment attivo di adOmnia.
func (g *GoIDE) SetSharedEnvironment(vars map[string]string) {
	g.service.SetSharedEnvironment(vars)
}

// StartConfiguredRun avvia una configurazione salvata con i soli segreti forniti a runtime.
func (g *GoIDE) StartConfiguredRun(sessionID, configID string, secrets map[string]string) (codestudio.Execution, error) {
	return g.service.StartConfiguredRun(sessionID, configID, secrets)
}

// ListTerminalProfiles rileva le shell disponibili (PowerShell, cmd, Git Bash, distro WSL, zsh…).
func (g *GoIDE) ListTerminalProfiles(sessionID string) ([]codestudio.TerminalProfile, error) {
	return g.service.ListTerminalProfiles(sessionID)
}

// ListRemoteTargets elenca gli ambienti in cui eseguire run e test: distro WSL, host SSH, container.
func (g *GoIDE) ListRemoteTargets() []codestudio.RemoteTarget {
	return g.service.ListRemoteTargets()
}

// OpenTerminal apre una shell interattiva reale nella working directory del progetto.
func (g *GoIDE) OpenTerminal(request codestudio.TerminalRequest) (codestudio.TerminalSession, error) {
	return g.service.OpenTerminal(request)
}

// WriteTerminal inoltra l'input dell'utente alla shell indicata.
func (g *GoIDE) WriteTerminal(terminalID, data string) error {
	return g.service.WriteTerminal(terminalID, data)
}

// ResizeTerminal adegua il PTY alle dimensioni correnti del pannello.
func (g *GoIDE) ResizeTerminal(terminalID string, columns, rows int) error {
	return g.service.ResizeTerminal(terminalID, columns, rows)
}

// RenameTerminal cambia il nome mostrato nel tab del terminale.
func (g *GoIDE) RenameTerminal(terminalID, name string) (codestudio.TerminalSession, error) {
	return g.service.RenameTerminal(terminalID, name)
}

// CloseTerminal termina shell e albero di processi del terminale.
func (g *GoIDE) CloseTerminal(terminalID string) error {
	return g.service.CloseTerminal(terminalID)
}

// ListTerminals elenca i terminali della sola sessione indicata.
func (g *GoIDE) ListTerminals(sessionID string) ([]codestudio.TerminalSession, error) {
	return g.service.ListTerminals(sessionID)
}

// HasActiveTerminals indica se la sessione possiede shell ancora vive.
func (g *GoIDE) HasActiveTerminals(sessionID string) bool {
	return g.service.HasActiveTerminals(sessionID)
}

// InterruptedProcesses elenca le esecuzioni interrotte dal crash dell'avvio precedente.
func (g *GoIDE) InterruptedProcesses() []codestudio.ProcessDescriptor {
	return g.service.InterruptedProcesses()
}

// DismissInterruptedProcess chiude la proposta di rilancio di un'esecuzione interrotta.
func (g *GoIDE) DismissInterruptedProcess(runID string) {
	g.service.DismissInterruptedProcess(runID)
}
