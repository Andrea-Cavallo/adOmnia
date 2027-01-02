// Package blood is the language adapter of Blood: the shared native adapter of
// internal/languages/declared, plus what `blood lsp` leaves out and the project's packages.
package blood

import (
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/language"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/lsp"
	"github.com/Andrea-Cavallo/adOmnia/internal/languages/declared"
)

const (
	// ID is stable: it is persisted in run data and keys the language server.
	ID   = "blood"
	hint = "run `curl -fsSL https://blood-lang.org/install.sh | sh` (Windows: install.ps1 from github.com/anomalyco/blood); the language server is `blood lsp`, found in ~/.blood/bin"
)

type adapter struct{ declared.Native }

// New returns the Blood adapter.
func New() language.Language {
	return adapter{declared.NewNative(declared.NativeConfig{
		ID: ID, Name: "Blood", Extension: ".blood",
		Server: []string{"blood", "lsp"}, Hint: hint,
		Manifest: packageManifest, RunCommand: []string{"blood", "run"},
		Test: declared.TestConfig{Command: "blood", Args: []string{"--json", "test"}, Parser: newBloodParser, Rerun: rerunBlood},
	})}
}

// InstallPlan installs Blood itself: its language server is part of the toolchain.
func (adapter) InstallPlan(toolsRoot string) (lsp.InstallPlan, error) {
	return InstallPlan(toolsRoot, "")
}

// ServerSpec is overridden with UnitServerSpec: the embedded one would not call ours.
func (a adapter) ServerSpec(root, toolsRoot string) (lsp.ServerSpec, error) {
	return a.UnitServerSpec(root, root, toolsRoot)
}

// UnitServerSpec adds what `blood lsp` leaves out: the definitions of the standard library, completion and
// Find Usages.
func (a adapter) UnitServerSpec(projectRoot, root, toolsRoot string) (lsp.ServerSpec, error) {
	spec, err := a.Native.UnitServerSpec(projectRoot, root, toolsRoot)
	if err != nil {
		return lsp.ServerSpec{}, err
	}
	spec.DefinitionFallback = newBloodDefinitions(spec.Binary, root).find
	names := newIndex(projectRoot)
	spec.CompletionFallback = names.complete
	spec.ReferencesFallback = (&bloodReferences{binary: spec.Binary, unit: root, index: names}).find
	return spec, nil
}
