package main

import (
	"context"

	"github.com/Andrea-Cavallo/adOmnia/internal/codestudio"
)

// ImplementationMarkers restituisce i marcatori del gutter per implementazioni e interfacce implementate.
func (g *GoIDE) ImplementationMarkers(ctx context.Context, sessionID, documentID string) ([]codestudio.ImplementationMarker, error) {
	markers, err := g.service.ImplementationMarkers(ctx, sessionID, documentID)
	return settleCancelled(ctx, markers, err)
}

// DetectGopls individua gopls e ne legge la versione.
func (g *GoIDE) DetectGopls(sessionID string) (codestudio.GoplsInfo, error) {
	return g.service.DetectGopls(sessionID)
}

// ConfigureGopls imposta un binario gopls personalizzato; vuoto ripristina la ricerca automatica.
func (g *GoIDE) ConfigureGopls(sessionID, binary string) error {
	return g.service.ConfigureGopls(sessionID, binary)
}

// InstallGopls installa gopls nella cartella strumenti di adOmnia dopo conferma esplicita.
func (g *GoIDE) InstallGopls(sessionID string, confirmed bool) (codestudio.Execution, error) {
	return g.service.InstallGopls(sessionID, confirmed)
}

// StartLanguageServer avvia gopls per un progetto autorizzato.
func (g *GoIDE) StartLanguageServer(sessionID string, settings codestudio.LanguageServerSettings) (codestudio.LanguageServerStatus, error) {
	return g.service.StartLanguageServerFromUser(sessionID, settings)
}

// RestartLanguageServer riavvia gopls azzerando il contatore dei crash.
func (g *GoIDE) RestartLanguageServer(sessionID string, settings codestudio.LanguageServerSettings) (codestudio.LanguageServerStatus, error) {
	return g.service.RestartLanguageServerFromUser(sessionID, settings)
}

// StopLanguageServer arresta gopls della sessione.
func (g *GoIDE) StopLanguageServer(sessionID string) error {
	return g.service.StopLanguageServer(sessionID)
}

// GetLanguageServerStatus restituisce lo stato di gopls per la sessione.
func (g *GoIDE) GetLanguageServerStatus(sessionID string) (codestudio.LanguageServerStatus, error) {
	return g.service.LanguageServerStatus(sessionID)
}

// GetLanguageServerLog restituisce le ultime righe di log gopls.
func (g *GoIDE) GetLanguageServerLog(sessionID string) ([]string, error) {
	return g.service.LanguageServerLog(sessionID)
}

// Completion restituisce i suggerimenti gopls; la richiesta si annulla con la promise frontend.
func (g *GoIDE) Completion(ctx context.Context, sessionID, documentID string, line, column int) (codestudio.CompletionResult, error) {
	value, err := g.service.Completion(ctx, sessionID, documentID, line, column)
	return settleCancelled(ctx, value, err)
}

// SemanticTokens restituisce i token semantici del buffer, da decodificare con la legenda di gopls.
func (g *GoIDE) SemanticTokens(ctx context.Context, sessionID, documentID string) (codestudio.SemanticTokensResult, error) {
	value, err := g.service.SemanticTokens(ctx, sessionID, documentID)
	return settleCancelled(ctx, value, err)
}

// InlayHints restituisce i suggerimenti in linea per l'intervallo visibile.
func (g *GoIDE) InlayHints(ctx context.Context, sessionID, documentID string, visible codestudio.EditorRange) (codestudio.InlayHintsResult, error) {
	value, err := g.service.InlayHints(ctx, sessionID, documentID, visible)
	return settleCancelled(ctx, value, err)
}

// DocumentHighlights evidenzia occorrenze e punti di uscita al cursore.
func (g *GoIDE) DocumentHighlights(ctx context.Context, sessionID, documentID string, line, column int) (codestudio.HighlightsResult, error) {
	value, err := g.service.DocumentHighlights(ctx, sessionID, documentID, line, column)
	return settleCancelled(ctx, value, err)
}

// GenerateGoCode genera costruttore, getter/setter, interfaccia, benchmark o fuzz test sul testo indicato.
func (g *GoIDE) GenerateGoCode(request codestudio.CodeGenRequest) (codestudio.CodeGenResult, error) {
	return codestudio.GenerateGoCode(request)
}

// PrepareHierarchy apre Call Hierarchy o Type Hierarchy sul simbolo al cursore.
func (g *GoIDE) PrepareHierarchy(ctx context.Context, sessionID, documentID, kind string, line, column int) ([]codestudio.HierarchyItem, error) {
	return g.service.PrepareHierarchy(ctx, sessionID, documentID, kind, line, column)
}

// ExpandHierarchy carica i figli di un nodo della gerarchia.
func (g *GoIDE) ExpandHierarchy(ctx context.Context, sessionID, direction, token string) ([]codestudio.HierarchyItem, error) {
	return g.service.ExpandHierarchy(ctx, sessionID, direction, token)
}

// RecursiveCalls restituisce le chiamate ricorsive dirette del file.
func (g *GoIDE) RecursiveCalls(ctx context.Context, sessionID, documentID string) (codestudio.RecursiveCallsResult, error) {
	value, err := g.service.RecursiveCalls(ctx, sessionID, documentID)
	return settleCancelled(ctx, value, err)
}

// QuickDefinition restituisce il sorgente della dichiarazione al cursore per il popup Quick Definition.
func (g *GoIDE) QuickDefinition(ctx context.Context, sessionID, documentID string, line, column int) (codestudio.QuickDefinitionResult, error) {
	value, err := g.service.QuickDefinition(ctx, sessionID, documentID, line, column)
	return settleCancelled(ctx, value, err)
}

// ExpandMacro returns what the macro call at the position expands to.
func (g *GoIDE) ExpandMacro(ctx context.Context, sessionID, documentID string, line, column int) (codestudio.MacroExpansion, error) {
	value, err := g.service.ExpandMacro(ctx, sessionID, documentID, line, column)
	return settleCancelled(ctx, value, err)
}

// Hover restituisce la documentazione del simbolo sotto il cursore.
func (g *GoIDE) Hover(ctx context.Context, sessionID, documentID string, line, column int) (codestudio.HoverResult, error) {
	value, err := g.service.Hover(ctx, sessionID, documentID, line, column)
	return settleCancelled(ctx, value, err)
}

// SignatureHelp restituisce la firma della chiamata in corso.
func (g *GoIDE) SignatureHelp(ctx context.Context, sessionID, documentID string, line, column int) (codestudio.SignatureResult, error) {
	value, err := g.service.SignatureHelp(ctx, sessionID, documentID, line, column)
	return settleCancelled(ctx, value, err)
}

// Locations esegue definition, typeDefinition, implementation o references.
func (g *GoIDE) Locations(ctx context.Context, sessionID, documentID, kind string, line, column int) ([]codestudio.EditorLocation, error) {
	value, err := g.service.Locations(ctx, sessionID, documentID, kind, line, column)
	return settleCancelled(ctx, value, err)
}

// DocumentSymbols restituisce la struttura del file.
func (g *GoIDE) DocumentSymbols(ctx context.Context, sessionID, documentID string) (codestudio.DocumentSymbolsResult, error) {
	value, err := g.service.DocumentSymbols(ctx, sessionID, documentID)
	return settleCancelled(ctx, value, err)
}

// WorkspaceSymbols cerca simboli nel workspace.
func (g *GoIDE) WorkspaceSymbols(ctx context.Context, sessionID, query string) ([]codestudio.WorkspaceSymbol, error) {
	value, err := g.service.WorkspaceSymbols(ctx, sessionID, query)
	return settleCancelled(ctx, value, err)
}

// PrepareRename verifica il simbolo da rinominare.
func (g *GoIDE) PrepareRename(ctx context.Context, sessionID, documentID string, line, column int) (codestudio.RenameTarget, error) {
	value, err := g.service.PrepareRename(ctx, sessionID, documentID, line, column)
	return settleCancelled(ctx, value, err)
}

// Rename calcola l'anteprima del rename semantico.
func (g *GoIDE) Rename(ctx context.Context, sessionID, documentID string, line, column int, newName string) (codestudio.WorkspaceChange, error) {
	value, err := g.service.Rename(ctx, sessionID, documentID, line, column, newName)
	return settleCancelled(ctx, value, err)
}

// FormatDocument restituisce gli edit di formattazione del buffer.
func (g *GoIDE) FormatDocument(ctx context.Context, sessionID, documentID string) (codestudio.FormatResult, error) {
	value, err := g.service.FormatDocument(ctx, sessionID, documentID)
	return settleCancelled(ctx, value, err)
}

// CodeActions elenca le azioni disponibili per la selezione.
func (g *GoIDE) CodeActions(ctx context.Context, sessionID, documentID string, selection codestudio.EditorRange, only []string) ([]codestudio.CodeActionEntry, error) {
	value, err := g.service.CodeActions(ctx, sessionID, documentID, selection, only)
	return settleCancelled(ctx, value, err)
}

// ResolveCodeAction calcola l'anteprima delle modifiche dell'azione.
// ChangeSignature riordina o rimuove parametri e risultati della funzione al cursore (anteprima).
func (g *GoIDE) ChangeSignature(ctx context.Context, sessionID, documentID string, caret codestudio.EditorRange, params, results []int) (codestudio.WorkspaceChange, error) {
	value, err := g.service.ChangeSignature(ctx, sessionID, documentID, caret, params, results)
	return settleCancelled(ctx, value, err)
}
func (g *GoIDE) ResolveCodeAction(ctx context.Context, sessionID, actionID string) (codestudio.WorkspaceChange, error) {
	value, err := g.service.ResolveCodeAction(ctx, sessionID, actionID)
	return settleCancelled(ctx, value, err)
}

// OrganizeImports calcola la pulizia degli import del file.
func (g *GoIDE) OrganizeImports(ctx context.Context, sessionID, documentID string) (codestudio.WorkspaceChange, error) {
	value, err := g.service.OrganizeImports(ctx, sessionID, documentID)
	return settleCancelled(ctx, value, err)
}

// DetectLinter individua golangci-lint o staticcheck e la configurazione di progetto.
func (g *GoIDE) DetectLinter(sessionID string) (codestudio.LinterInfo, error) {
	return g.service.DetectLinter(sessionID)
}

// ConfigureLinter imposta un binario linter personalizzato; vuoto ripristina la ricerca automatica.
func (g *GoIDE) ConfigureLinter(sessionID, binary string) error {
	return g.service.ConfigureLinter(sessionID, binary)
}

// InstallLinter installa golangci-lint o staticcheck nella cartella strumenti dopo conferma esplicita.
func (g *GoIDE) InstallLinter(sessionID, kind string, confirmed bool) (codestudio.Execution, error) {
	return g.service.InstallLinter(sessionID, kind, confirmed)
}

// RunLint esegue il linter sul progetto; si annulla con la promise frontend.
func (g *GoIDE) RunLint(ctx context.Context, sessionID string) (codestudio.LintResult, error) {
	value, err := g.service.RunLint(ctx, sessionID)
	return settleCancelled(ctx, value, err)
}

// LinterConfigFile restituisce (o, con create, crea) il file di configurazione del linter del progetto.
func (g *GoIDE) LinterConfigFile(sessionID string, create bool) (string, error) {
	return g.service.LinterConfigFile(sessionID, create)
}

// SaveLintBaseline registra i problemi attuali del linter in .adomnia/lint-baseline.json.
func (g *GoIDE) SaveLintBaseline(ctx context.Context, sessionID string) (int, error) {
	value, err := g.service.SaveLintBaseline(ctx, sessionID)
	return settleCancelled(ctx, value, err)
}

// ClearLintBaseline rimuove la baseline del linter.
func (g *GoIDE) ClearLintBaseline(sessionID string) error {
	return g.service.ClearLintBaseline(sessionID)
}

// RunLintChanged esegue il linter solo sui file Go modificati; si annulla con la promise frontend.
func (g *GoIDE) RunLintChanged(ctx context.Context, sessionID string) (codestudio.LintResult, error) {
	value, err := g.service.RunLintChanged(ctx, sessionID)
	return settleCancelled(ctx, value, err)
}

// SearchProject cerca testo nel progetto; si annulla con la promise frontend.
func (g *GoIDE) SearchProject(ctx context.Context, query codestudio.SearchQuery) (codestudio.SearchResult, error) {
	value, err := g.service.SearchProject(ctx, query)
	return settleCancelled(ctx, value, err)
}

// StartProjectSearch avvia la ricerca progressiva (eventi search.matches / search.done).
func (g *GoIDE) StartProjectSearch(query codestudio.SearchQuery) (codestudio.SearchStreamInfo, error) {
	return g.service.StartProjectSearch(query)
}

// CancelProjectSearch ferma la ricerca progressiva precedente.
func (g *GoIDE) CancelProjectSearch(sessionID, id string) {
	g.service.CancelProjectSearch(sessionID, id)
}

// RipgrepStatus dice se Find in Files usa ripgrep o il motore Go di fallback.
func (g *GoIDE) RipgrepStatus() codestudio.RipgrepInfo {
	return g.service.RipgrepStatus()
}

// InstallRipgrep scarica il ripgrep pinnato nella cartella tools gestita (SHA-256 verificata).
func (g *GoIDE) InstallRipgrep(ctx context.Context) (codestudio.RipgrepInfo, error) {
	value, err := g.service.InstallRipgrep(ctx)
	return settleCancelled(ctx, value, err)
}

// Automatic entry points keep the existing editor-driven suspension policy.
func (g *GoIDE) StartAutomaticLanguageServer(sessionID string, settings codestudio.LanguageServerSettings) (codestudio.LanguageServerStatus, error) {
	return g.service.StartLanguageServer(sessionID, settings)
}
func (g *GoIDE) RestartAutomaticLanguageServer(sessionID string, settings codestudio.LanguageServerSettings) (codestudio.LanguageServerStatus, error) {
	return g.service.RestartLanguageServer(sessionID, settings)
}

// UsedDefinitions resolves the symbols at the given positions of a project file, open or not. Fake Run reads with it
// the types and values a function uses.
func (g *GoIDE) UsedDefinitions(ctx context.Context, sessionID, relativePath string, positions []codestudio.EditorRange) ([]codestudio.QuickDefinitionResult, error) {
	value, err := g.service.UsedDefinitions(ctx, sessionID, relativePath, positions)
	return settleCancelled(ctx, value, err)
}

func (g *GoIDE) HierarchyPreview(sessionID, token string) (codestudio.QuickDefinitionResult, error) {
	return g.service.HierarchyPreview(sessionID, token)
}
