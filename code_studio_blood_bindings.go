package main

import (
	"context"

	"github.com/Andrea-Cavallo/adOmnia/internal/codestudio"
)

// BloodLibraries lists the packages of a Blood project (External Libraries).
func (g *GoIDE) BloodLibraries(sessionID string) (codestudio.LanguageLibraries, error) {
	return g.service.BloodLibraries(sessionID)
}

// BloodLibrarySource prepares the read-only source of a Blood package.
func (g *GoIDE) BloodLibrarySource(sessionID, name, module string) (codestudio.DependencySource, error) {
	return g.service.BloodLibrarySource(sessionID, name, module)
}

// BloodToolchains lists the installed Blood versions and the one every project chooses.
func (g *GoIDE) BloodToolchains(ctx context.Context, sessionID string) (codestudio.BloodToolchainReport, error) {
	return g.service.BloodToolchains(ctx, sessionID)
}

// PreviewBloodToolchainInstall shows the command that installs a Blood version.
func (g *GoIDE) PreviewBloodToolchainInstall(sessionID, version string) (codestudio.ServerInstallPreview, error) {
	return g.service.PreviewBloodToolchainInstall(sessionID, version)
}

// InstallBloodToolchain installs a Blood version after confirmation.
func (g *GoIDE) InstallBloodToolchain(sessionID, version string, confirmed bool) (codestudio.Execution, error) {
	return g.service.InstallBloodToolchain(sessionID, version, confirmed)
}

// PreviewBloodToolchainUse shows the command that chooses the Blood version of a project, and the file it edits.
func (g *GoIDE) PreviewBloodToolchainUse(sessionID, module, version string) (codestudio.BloodToolchainUse, error) {
	return g.service.PreviewBloodToolchainUse(sessionID, module, version)
}

// UseBloodToolchain chooses the Blood version of a project, after the user confirmed the file it edits.
func (g *GoIDE) UseBloodToolchain(sessionID, module, version, confirmedManifest string) (codestudio.Execution, error) {
	return g.service.UseBloodToolchain(sessionID, module, version, confirmedManifest)
}
