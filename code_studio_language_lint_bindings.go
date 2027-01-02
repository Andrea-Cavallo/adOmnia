package main

import (
	"context"

	"github.com/Andrea-Cavallo/adOmnia/internal/codestudio"
)

// LintLanguageProject lints every project of a language; cancelling the frontend promise stops it.
func (g *GoIDE) LintLanguageProject(ctx context.Context, sessionID, language string) (codestudio.LanguageLintResult, error) {
	value, err := g.service.LintLanguageProject(ctx, sessionID, language)
	return settleCancelled(ctx, value, err)
}

// PreviewLanguageLintFix prepares the automatic lint fixes without writing them.
func (g *GoIDE) PreviewLanguageLintFix(ctx context.Context, sessionID, language string) (codestudio.LanguageLintFix, error) {
	value, err := g.service.PreviewLanguageLintFix(ctx, sessionID, language)
	return settleCancelled(ctx, value, err)
}

// ApplyLanguageLintFix writes the fixes of a preview after confirmation, and returns the changed files.
func (g *GoIDE) ApplyLanguageLintFix(sessionID, language, previewID string, confirmed bool) ([]string, error) {
	return g.service.ApplyLanguageLintFix(sessionID, language, previewID, confirmed)
}
