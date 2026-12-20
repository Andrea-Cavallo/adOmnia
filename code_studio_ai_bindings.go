package main

import (
	"github.com/Andrea-Cavallo/adOmnia/internal/aipolicy"
	"github.com/Andrea-Cavallo/adOmnia/internal/copilot"
)

// AIProjectPolicy restituisce la politica AI del progetto: "allowed", "local-only" o "off".
func (g *GoIDE) AIProjectPolicy(sessionID string) (string, error) {
	root, err := g.sessionRoot(sessionID)
	if err != nil {
		return "", err
	}
	return aipolicy.Load(root), nil
}

// AIProjectRules loads bounded root guidance through the existing project AI filter.
func (g *GoIDE) AIProjectRules(sessionID string) ([]copilot.ProjectRule, error) {
	root, err := g.sessionRoot(sessionID)
	if err != nil {
		return nil, err
	}
	return copilot.ProjectRules(root), nil
}

// SetAIProjectPolicy scrive .adomnia/ai-policy.json (o lo rimuove per "allowed").
func (g *GoIDE) SetAIProjectPolicy(sessionID, policy string) error {
	root, err := g.sessionRoot(sessionID)
	if err != nil {
		return err
	}
	return aipolicy.Save(root, policy)
}

// AIExcludedPaths restituisce, tra i percorsi indicati, quelli che non devono mai lasciare la
// macchina verso un provider AI: segreti noti (.env, chiavi, certificati) e .adomnia/aiignore del progetto.
// localProvider indica un modello su questa macchina: conta per la politica "local-only" del progetto.
func (g *GoIDE) AIExcludedPaths(sessionID string, relativePaths []string, localProvider bool) ([]string, error) {
	root, err := g.sessionRoot(sessionID)
	if err != nil {
		return nil, err
	}
	return copilot.ExcludedPaths(root, relativePaths, localProvider), nil
}
