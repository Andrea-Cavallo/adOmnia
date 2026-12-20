package main

import (
	"github.com/Andrea-Cavallo/adOmnia/internal/codestudio"
)

// DetectToolchain rileva la toolchain Go su richiesta dell'utente.
func (g *GoIDE) DetectToolchain(sessionID string) (codestudio.ToolchainInfo, error) {
	return g.service.DetectToolchain(sessionID)
}

// ConfigureToolchain imposta binario e variabili della sessione dopo validazione.
func (g *GoIDE) ConfigureToolchain(sessionID string, config codestudio.ToolchainConfiguration) error {
	return g.service.ConfigureToolchain(sessionID, config)
}

// ToolchainSettings restituisce la toolchain del progetto e quella globale.
func (g *GoIDE) ToolchainSettings(sessionID string) (codestudio.ToolchainSettings, error) {
	return g.service.ToolchainSettings(sessionID)
}

// ConfigureGlobalToolchain imposta la toolchain predefinita dei progetti.
func (g *GoIDE) ConfigureGlobalToolchain(config codestudio.ToolchainConfiguration) error {
	return g.service.ConfigureGlobalToolchain(config)
}

// UseGlobalToolchain riporta il progetto alla toolchain globale.
func (g *GoIDE) UseGlobalToolchain(sessionID string) error {
	return g.service.UseGlobalToolchain(sessionID)
}

// ListToolchainReleases restituisce il catalogo ufficiale compatibile su richiesta esplicita.
func (g *GoIDE) ListToolchainReleases(sessionID string) ([]codestudio.ToolchainRelease, error) {
	return g.service.ListToolchainReleases(sessionID)
}

// ListInstalledToolchains restituisce le versioni Go isolate disponibili localmente.
func (g *GoIDE) ListInstalledToolchains(sessionID string) ([]codestudio.InstalledToolchain, error) {
	return g.service.ListInstalledToolchains(sessionID)
}

// InstallToolchain avvia download, checksum ed estrazione della versione scelta.
func (g *GoIDE) InstallToolchain(request codestudio.InstallToolchainRequest) (codestudio.ToolchainInstallation, error) {
	return g.service.InstallToolchain(request)
}

// CancelToolchainInstall annulla l'installazione indicata.
func (g *GoIDE) CancelToolchainInstall(installID string) error {
	return g.service.CancelToolchainInstall(installID)
}

// SelectInstalledToolchain seleziona la versione Go attiva per una sessione.
func (g *GoIDE) SelectInstalledToolchain(sessionID, version string) error {
	return g.service.SelectInstalledToolchain(sessionID, version)
}

// RemoveInstalledToolchain elimina una versione gestita non in uso.
func (g *GoIDE) RemoveInstalledToolchain(version string, confirmed bool) error {
	return g.service.RemoveInstalledToolchain(version, confirmed)
}

// ListDependencies legge le dipendenze del modulo senza eseguire comandi.
func (g *GoIDE) ListDependencies(sessionID, moduleDirectory string) (codestudio.DependencyState, error) {
	return g.service.ListDependencies(sessionID, moduleDirectory)
}

// ResolveDependencySource localizza il codice sorgente di una dipendenza del go.mod.
func (g *GoIDE) ResolveDependencySource(sessionID, moduleDirectory, modulePath string) (codestudio.DependencySource, error) {
	return g.service.ResolveDependencySource(sessionID, moduleDirectory, modulePath)
}

// ListExternalDirectory legge una cartella del sorgente di una dipendenza, in sola lettura.
func (g *GoIDE) ListExternalDirectory(sessionID, path string) ([]codestudio.FileEntry, error) {
	return g.service.ListExternalDirectory(sessionID, path)
}

// ListModuleVersions elenca le versioni pubblicate di una dipendenza, dalla più recente.
func (g *GoIDE) ListModuleVersions(sessionID, moduleDirectory, modulePath string) ([]string, error) {
	return g.service.ListModuleVersions(sessionID, moduleDirectory, modulePath)
}

// StartDependencyAction applica un go get strutturato dopo conferma esplicita.
func (g *GoIDE) StartDependencyAction(request codestudio.DependencyActionRequest) (codestudio.Execution, error) {
	return g.service.StartDependencyAction(request)
}

// DependencyGraph costruisce il grafo delle dipendenze del modulo senza rete (albero, duplicati, licenze, peso).
func (g *GoIDE) DependencyGraph(sessionID, moduleDirectory string) (codestudio.DependencyGraphReport, error) {
	return g.service.DependencyGraph(sessionID, moduleDirectory)
}

// DependencyUpdates elenca le versioni più recenti disponibili per i moduli (richiede rete).
func (g *GoIDE) DependencyUpdates(sessionID, moduleDirectory string) ([]codestudio.DependencyUpdate, error) {
	return g.service.DependencyUpdates(sessionID, moduleDirectory)
}

// DependencyVulnerabilities esegue govulncheck sul modulo (richiede rete e govulncheck installato).
func (g *GoIDE) DependencyVulnerabilities(sessionID, moduleDirectory string) ([]codestudio.DependencyVulnerability, error) {
	return g.service.DependencyVulnerabilities(sessionID, moduleDirectory)
}

// VulnerabilityScan esegue govulncheck con percorsi di chiamata, versione corretta e catena di dipendenze.
func (g *GoIDE) VulnerabilityScan(sessionID, moduleDirectory string) (codestudio.VulnReport, error) {
	return g.service.VulnerabilityScan(sessionID, moduleDirectory)
}

// PreviewGoTool mostra il comando Go Tools esatto prima dell'esecuzione.
func (g *GoIDE) PreviewGoTool(request codestudio.GoToolRequest) (codestudio.GoToolPreview, error) {
	return g.service.PreviewGoTool(request)
}

// StartGoTool esegue un comando Go Tools nella Run console.
func (g *GoIDE) StartGoTool(request codestudio.GoToolRequest) (codestudio.Execution, error) {
	return g.service.StartGoTool(request)
}

// GoWorkState legge go.work e i moduli rilevati del progetto.
func (g *GoIDE) GoWorkState(sessionID string) (codestudio.GoWorkState, error) {
	return g.service.GoWorkState(sessionID)
}

// UpdateGoWork porta go.work all'insieme di moduli indicato con i comandi go work ufficiali.
func (g *GoIDE) UpdateGoWork(sessionID string, directories []string) (codestudio.GoWorkState, error) {
	return g.service.UpdateGoWork(sessionID, directories)
}

// DetectGoTool cerca un tool Go (govulncheck, goimports, mockgen, stringer o personalizzato).
func (g *GoIDE) DetectGoTool(sessionID, binary string) (codestudio.GoToolInfo, error) {
	return g.service.DetectGoTool(sessionID, binary)
}

// InstallGoModule esegue go install di un modulo@versione nella cartella strumenti, dopo conferma.
func (g *GoIDE) InstallGoModule(sessionID, module string, confirmed bool) (codestudio.Execution, error) {
	return g.service.InstallGoModule(sessionID, module, confirmed)
}

// RunGoTool esegue un tool Go rilevato con argomenti strutturati nella cartella indicata.
func (g *GoIDE) RunGoTool(sessionID, binary string, arguments []string, workingDirectory string) (codestudio.Execution, error) {
	return g.service.RunGoTool(sessionID, binary, arguments, workingDirectory)
}

// RenameGoModule previews a module rename or applies a reviewed digest.
func (g *GoIDE) RenameGoModule(sessionID, directory, old, next, digest string) (codestudio.ModuleRename, error) {
	return g.service.RenameGoModule(sessionID, directory, old, next, digest)
}
