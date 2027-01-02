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

// LanguageLintFixCommands returns the commands that PreviewLanguageLintFix runs, to show them first.
func (g *GoIDE) LanguageLintFixCommands(ctx context.Context, sessionID, language string) ([]codestudio.LanguageLintCommand, error) {
	value, err := g.service.LanguageLintFixCommands(ctx, sessionID, language)
	return settleCancelled(ctx, value, err)
}

// PreviewLanguageLintFix prepares the automatic lint fixes without writing them.
func (g *GoIDE) PreviewLanguageLintFix(ctx context.Context, sessionID, language string) (codestudio.LanguageLintFix, error) {
	value, err := g.service.PreviewLanguageLintFix(ctx, sessionID, language)
	return settleCancelled(ctx, value, err)
}

// ApplyLanguageLintFix writes the fixes of a preview after confirmation, and returns the changed files.
func (g *GoIDE) ApplyLanguageLintFix(sessionID, language, previewID string, confirmed bool) (codestudio.LanguageLintFixed, error) {
	return g.service.ApplyLanguageLintFix(sessionID, language, previewID, confirmed)
}

// DiscardLanguageLintFix drops a preview the user closed without applying it.
func (g *GoIDE) DiscardLanguageLintFix(sessionID, language, previewID string) {
	g.service.DiscardLanguageLintFix(sessionID, language, previewID)
}
