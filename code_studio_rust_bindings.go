package main

import (
	"context"

	"github.com/Andrea-Cavallo/adOmnia/internal/codestudio"
	"github.com/Andrea-Cavallo/adOmnia/internal/languages/rust"
)

// NativeLibraries elenca le dipendenze dichiarate da un progetto C/C++ (External Libraries).
func (g *GoIDE) NativeLibraries(sessionID string) (codestudio.LanguageLibraries, error) {
	return g.service.NativeLibraries(sessionID)
}

// NativeLibrarySource prepara il codice di una dipendenza C/C++ trovata in FetchContent o vcpkg.
func (g *GoIDE) NativeLibrarySource(sessionID, name, module string) (codestudio.DependencySource, error) {
	return g.service.NativeLibrarySource(sessionID, name, module)
}

// RustToolchains elenca le toolchain Rust candidate del progetto (RS-2.4).
func (g *GoIDE) RustToolchains(sessionID string) (codestudio.RustToolchainReport, error) {
	return g.service.RustToolchains(sessionID)
}

// SetRustToolchain sceglie il cargo del progetto ("" = automatico); alimenta Run/Test/Debug e rust-analyzer.
func (g *GoIDE) SetRustToolchain(sessionID, path string) error {
	return g.service.SetRustToolchain(sessionID, path)
}

// SetRustLowResources turns Low-Resource Mode on or off for the rust-analyzer of the session (RS-9.5) and reports
// whether the running server must restart to take it.
func (g *GoIDE) SetRustLowResources(sessionID string, enabled bool) (bool, error) {
	return g.service.SetRustLowResources(sessionID, enabled)
}

// PreviewRustComponentInstall mostra il comando esatto che installerebbe un componente rustup.
func (g *GoIDE) PreviewRustComponentInstall(sessionID, component string) (codestudio.ServerInstallPreview, error) {
	return g.service.PreviewRustComponentInstall(sessionID, component)
}

// InstallRustComponent installa un componente rustup (es. rust-src, clippy) dopo conferma.
func (g *GoIDE) InstallRustComponent(sessionID, component string, confirmed bool) (codestudio.Execution, error) {
	return g.service.InstallRustComponent(sessionID, component, confirmed)
}

// PreviewRustToolchainInstall mostra il comando esatto che installerebbe un canale rustup.
func (g *GoIDE) PreviewRustToolchainInstall(sessionID, channel string) (codestudio.ServerInstallPreview, error) {
	return g.service.PreviewRustToolchainInstall(sessionID, channel)
}

// InstallRustToolchain installa un canale rustup (es. 1.85.0) dopo conferma.
func (g *GoIDE) InstallRustToolchain(sessionID, channel string, confirmed bool) (codestudio.Execution, error) {
	return g.service.InstallRustToolchain(sessionID, channel, confirmed)
}

// RustDependencyTree è l'albero delle dipendenze dal Cargo.lock (offline) con i duplicati in evidenza.
func (g *GoIDE) RustDependencyTree(sessionID string) ([]rust.CargoTreeNode, error) {
	return g.service.RustDependencyTree(sessionID)
}

// RustEnvironment è la vista dell'ambiente Rust del progetto: variabili, `.cargo/config.toml`,
// cartella target di rust-analyzer e stato di "Low resources" (RS-2).
func (g *GoIDE) RustEnvironment(sessionID string) (codestudio.RustEnvironmentReport, error) {
	return g.service.RustEnvironment(sessionID)
}

// CleanRustAnalyzerCache ferma rust-analyzer e cancella la sua cartella target, mai quella
// dell'utente e solo dopo conferma esplicita (RS-2).
func (g *GoIDE) CleanRustAnalyzerCache(sessionID string, confirmed bool) (codestudio.RustCacheCleanReport, error) {
	return g.service.CleanRustAnalyzerCache(sessionID, confirmed)
}

// PreviewRustInstall mostra il comando che installerebbe Rust (rustup) sulla macchina.
func (g *GoIDE) PreviewRustInstall(sessionID string) (codestudio.ServerInstallPreview, error) {
	return g.service.PreviewRustInstall(sessionID)
}

// InstallRust installa rustup e la toolchain stable dopo conferma.
func (g *GoIDE) InstallRust(sessionID string, confirmed bool) (codestudio.Execution, error) {
	return g.service.InstallRust(sessionID, confirmed)
}

// RustDependencies lists the crates of the workspace and the dependencies they declare.
func (g *GoIDE) RustDependencies(ctx context.Context, sessionID string) ([]codestudio.RustCrate, error) {
	return g.service.RustDependencies(ctx, sessionID)
}

// PreviewRustDependencyAdd shows the `cargo add` command for the crate in module.
func (g *GoIDE) PreviewRustDependencyAdd(sessionID, module string, change rust.DependencyChange) (codestudio.ServerInstallPreview, error) {
	return g.service.PreviewRustDependencyAdd(sessionID, module, change)
}

// AddRustDependency adds a dependency to the crate in module after confirmation.
func (g *GoIDE) AddRustDependency(sessionID, module string, change rust.DependencyChange, confirmed bool) (codestudio.Execution, error) {
	return g.service.AddRustDependency(sessionID, module, change, confirmed)
}

// PreviewRustDependencyRemove shows the `cargo remove` command for the crate in module.
func (g *GoIDE) PreviewRustDependencyRemove(sessionID, module string, change rust.DependencyChange) (codestudio.ServerInstallPreview, error) {
	return g.service.PreviewRustDependencyRemove(sessionID, module, change)
}

// RemoveRustDependency removes a dependency from the crate in module after confirmation.
func (g *GoIDE) RemoveRustDependency(sessionID, module string, change rust.DependencyChange, confirmed bool) (codestudio.Execution, error) {
	return g.service.RemoveRustDependency(sessionID, module, change, confirmed)
}

// PreviewRustDependencyUpdate shows the versions that `cargo update` would change, and writes nothing.
func (g *GoIDE) PreviewRustDependencyUpdate(ctx context.Context, sessionID, module string, crates []string) (codestudio.RustUpdatePreview, error) {
	return g.service.PreviewRustDependencyUpdate(ctx, sessionID, module, crates)
}

// UpdateRustDependencies updates Cargo.lock after confirmation.
func (g *GoIDE) UpdateRustDependencies(sessionID, module string, crates []string, confirmed bool) (codestudio.Execution, error) {
	return g.service.UpdateRustDependencies(sessionID, module, crates, confirmed)
}

// PreviewRustDoc shows the `cargo doc` command for the crate in module.
func (g *GoIDE) PreviewRustDoc(sessionID, module string, withDependencies bool) (codestudio.ServerInstallPreview, error) {
	return g.service.PreviewRustDoc(sessionID, module, withDependencies)
}

// RunRustDoc builds the documentation of the crate in module after confirmation.
func (g *GoIDE) RunRustDoc(sessionID, module string, withDependencies, confirmed bool) (codestudio.Execution, error) {
	return g.service.RunRustDoc(sessionID, module, withDependencies, confirmed)
}

// RustDocPage serves the last documentation built for the crate in module and returns its local web address.
func (g *GoIDE) RustDocPage(sessionID, module string) (string, error) {
	return g.service.RustDocPage(sessionID, module)
}
