package main

import "github.com/Andrea-Cavallo/adOmnia/internal/codestudio"

// BloodLibraries lists the packages of a Blood project (External Libraries).
func (g *GoIDE) BloodLibraries(sessionID string) (codestudio.LanguageLibraries, error) {
	return g.service.BloodLibraries(sessionID)
}

// BloodLibrarySource prepares the read-only source of a Blood package.
func (g *GoIDE) BloodLibrarySource(sessionID, name, module string) (codestudio.DependencySource, error) {
	return g.service.BloodLibrarySource(sessionID, name, module)
}
