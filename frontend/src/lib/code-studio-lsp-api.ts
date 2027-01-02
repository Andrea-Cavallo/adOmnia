import * as GoIDEBindings from '../../bindings/github.com/Andrea-Cavallo/adOmnia/goide'
import type { CancellablePromise } from '@wailsio/runtime'
import type {
  CodeActionEntry,
  ImplementationMarker,
  CompletionResult,
  DocumentSymbolsResult,
  EditorLocation,
  EditorRange,
  FormatResult,
  GoplsInfo,
  HoverResult,
  LanguageServerSettings,
  LanguageServerStatus,
  OpenDocument,
  RenameTarget,
  SearchMatch,
  SearchQuery,
  SearchResult,
  SearchStreamInfo,
  RipgrepInfo,
  SignatureResult,
  WorkspaceChange,
  WorkspaceSymbol,
  Execution,
  LanguageLintCommand,
  LanguageLintFix,
  LanguageLintFixed,
  LanguageLintResult,
  LintResult,
  LinterInfo,
  SemanticTokensResult,
  InlayHintsResult,
  HighlightsResult,
  RecursiveCallsResult,
  QuickDefinitionResult, HierarchyItem } from '../../bindings/github.com/Andrea-Cavallo/adOmnia/internal/codestudio/models'
// Types nested only inside other results are generated in the package that declares them.
import type { EditorTextEdit, FileChange, LanguageServerFeatures, MacroExpansion, SymbolNode } from '../../bindings/github.com/Andrea-Cavallo/adOmnia/internal/ide/langserver/models'

export type GoIDELanguageServerStatus = LanguageServerStatus
export type GoIDELanguageServerFeatures = LanguageServerFeatures
export type GoIDEInlayHintsResult = InlayHintsResult
export type GoIDEHighlightsResult = HighlightsResult
export type GoIDEQuickDefinition = QuickDefinitionResult
export type GoIDELanguageServerSettings = LanguageServerSettings
export type GoIDEGoplsInfo = GoplsInfo
export type GoIDEEditorRange = EditorRange
export type GoIDEEditorTextEdit = EditorTextEdit
export type GoIDEEditorLocation = EditorLocation
export type GoIDESymbolNode = SymbolNode
export type GoIDEWorkspaceSymbol = WorkspaceSymbol
/** A computed change and the session it was computed for: the answer is stale once another project is active. */
export type GoIDEWorkspaceChange = WorkspaceChange & { sessionId?: string }
export type GoIDEFileChange = FileChange
export type GoIDECodeAction = CodeActionEntry
export type GoIDESearchQuery = SearchQuery
export type GoIDELinterInfo = LinterInfo
export type GoIDELintResult = LintResult
export type GoIDELinterKind = 'golangci-lint' | 'staticcheck'
export type GoIDESearchMatch = SearchMatch
export type GoIDESearchResult = SearchResult
export type GoIDESearchStreamInfo = SearchStreamInfo
export type GoIDERipgrepInfo = RipgrepInfo
/** Payload dell'evento `lsp.diagnostics` (codeStudio.DiagnosticsReport). */
export interface GoIDEDiagnostic {
  range: EditorRange
  severity: number
  message: string
  source?: string
  code?: string
  /** Solo linter: direttiva ufficiale per ignorare la riga (//nolint:x o //lint:ignore). */
  suppression?: string
  /** Altri punti coinvolti, spesso in altri file (es. la prima dichiarazione). */
  related?: Array<{ location: EditorLocation; message: string }>
  /** Solo linter: correzioni proposte, valide sul file così come è stato analizzato. */
  fixes?: Array<{ title: string; edits: EditorTextEdit[] }>
}

export interface GoIDEDiagnosticsReport {
  uri: string
  path: string
  relativePath?: string
  documentId?: string
  diagnostics: GoIDEDiagnostic[]
}

/** Payload dell'evento `lsp.progress` (codeStudio.LanguageServerProgress). */
export interface GoIDELanguageServerProgress {
  token: string
  kind: 'begin' | 'report' | 'end'
  title?: string
  message?: string
  percentage?: number
}

/** `plainReferences` leaves `usage` empty: for who counts or lists references, because finding the usage costs requests. */
export type GoIDELocationKind = 'definition' | 'typeDefinition' | 'implementation' | 'references' | 'plainReferences'

// Gestione del language server: promise normali.
export async function detectGopls(sessionId: string): Promise<GoplsInfo> {
  return GoIDEBindings.DetectGopls(sessionId)
}

export async function configureGopls(sessionId: string, binary: string): Promise<void> {
  await GoIDEBindings.ConfigureGopls(sessionId, binary)
}

export async function installGopls(sessionId: string): Promise<Execution> {
  return GoIDEBindings.InstallGopls(sessionId, true)
}

export async function startLanguageServer(sessionId: string, settings: LanguageServerSettings, userInitiated = true): Promise<LanguageServerStatus> {
  return userInitiated ? GoIDEBindings.StartLanguageServer(sessionId, settings) : GoIDEBindings.StartAutomaticLanguageServer(sessionId, settings)
}

export async function restartLanguageServer(sessionId: string, settings: LanguageServerSettings, userInitiated = true): Promise<LanguageServerStatus> {
  return userInitiated ? GoIDEBindings.RestartLanguageServer(sessionId, settings) : GoIDEBindings.RestartAutomaticLanguageServer(sessionId, settings)
}

export async function stopLanguageServer(sessionId: string): Promise<void> {
  await GoIDEBindings.StopLanguageServer(sessionId)
}

export async function getLanguageServerStatus(sessionId: string): Promise<LanguageServerStatus> {
  return GoIDEBindings.GetLanguageServerStatus(sessionId)
}

export async function getLanguageServerLog(sessionId: string): Promise<string[]> {
  return GoIDEBindings.GetLanguageServerLog(sessionId)
}

export async function updateDocumentBuffer(sessionId: string, documentId: string, version: number, text: string): Promise<void> {
  await GoIDEBindings.UpdateDocumentBuffer(sessionId, documentId, version, text)
}

export async function openExternalDocument(sessionId: string, path: string): Promise<OpenDocument> {
  return GoIDEBindings.OpenExternalDocument(sessionId, path)
}

export async function detectLinter(sessionId: string): Promise<LinterInfo> {
  return GoIDEBindings.DetectLinter(sessionId)
}

export async function configureLinter(sessionId: string, binary: string): Promise<void> {
  await GoIDEBindings.ConfigureLinter(sessionId, binary)
}

export async function installLinter(sessionId: string, kind: GoIDELinterKind): Promise<Execution> {
  return GoIDEBindings.InstallLinter(sessionId, kind, true)
}

/** File di configurazione del linter (relativo al progetto); '' se manca e create è falso. */
export function linterConfigFile(sessionId: string, create: boolean): Promise<string> {
  return GoIDEBindings.LinterConfigFile(sessionId, create)
}

/** Registra i problemi attuali del linter in .adomnia/lint-baseline.json; restituisce quanti sono. */
export function saveLintBaseline(sessionId: string): Promise<number> {
  return GoIDEBindings.SaveLintBaseline(sessionId)
}

export function clearLintBaseline(sessionId: string): Promise<void> {
  return GoIDEBindings.ClearLintBaseline(sessionId)
}

/** changedOnly: solo i package dei file Go modificati (git status), riportando solo quei file. */
export function requestLint(sessionId: string, changedOnly = false): CancellablePromise<LintResult> {
  return changedOnly ? GoIDEBindings.RunLintChanged(sessionId) : GoIDEBindings.RunLint(sessionId)
}

/** Lints every project of a language with its own tool. cancel() stops it. */
export function lintLanguageProject(sessionId: string, language: string): CancellablePromise<LanguageLintResult> {
  return GoIDEBindings.LintLanguageProject(sessionId, language)
}

export type { LanguageLintCommand }

/** The commands that previewLanguageLintFix runs, to confirm them first. cancel() stops it. */
export function languageLintFixCommands(sessionId: string, language: string): CancellablePromise<LanguageLintCommand[]> {
  return GoIDEBindings.LanguageLintFixCommands(sessionId, language)
}

/** Prepares the automatic fixes of a linter without writing them. cancel() stops it. */
export function previewLanguageLintFix(sessionId: string, language: string): CancellablePromise<LanguageLintFix> {
  return GoIDEBindings.PreviewLanguageLintFix(sessionId, language)
}

/** Writes the fixes of a preview the user confirmed; refused when one of its files changed since. */
export function applyLanguageLintFix(sessionId: string, language: string, previewId: string): Promise<LanguageLintFixed> {
  return GoIDEBindings.ApplyLanguageLintFix(sessionId, language, previewId, true)
}

/** Drops a preview that was closed without applying it. */
export function discardLanguageLintFix(sessionId: string, language: string, previewId: string): Promise<void> {
  return GoIDEBindings.DiscardLanguageLintFix(sessionId, language, previewId)
}

// Richieste semantiche: restituiscono la CancellablePromise del binding, così cancel() annulla il ctx Go e gopls.
export function requestCompletion(sessionId: string, documentId: string, line: number, column: number): CancellablePromise<CompletionResult> {
  return GoIDEBindings.Completion(sessionId, documentId, line, column)
}

export function requestHover(sessionId: string, documentId: string, line: number, column: number): CancellablePromise<HoverResult> {
  return GoIDEBindings.Hover(sessionId, documentId, line, column)
}

export function requestSignatureHelp(sessionId: string, documentId: string, line: number, column: number): CancellablePromise<SignatureResult> {
  return GoIDEBindings.SignatureHelp(sessionId, documentId, line, column)
}

export function requestLocations(sessionId: string, documentId: string, kind: GoIDELocationKind, line: number, column: number): CancellablePromise<EditorLocation[]> {
  return GoIDEBindings.Locations(sessionId, documentId, kind, line, column)
}

export function requestDocumentSymbols(sessionId: string, documentId: string): CancellablePromise<DocumentSymbolsResult> {
  return GoIDEBindings.DocumentSymbols(sessionId, documentId)
}

export function requestWorkspaceSymbols(sessionId: string, query: string): CancellablePromise<WorkspaceSymbol[]> {
  return GoIDEBindings.WorkspaceSymbols(sessionId, query)
}

export function requestPrepareRename(sessionId: string, documentId: string, line: number, column: number): CancellablePromise<RenameTarget> {
  return GoIDEBindings.PrepareRename(sessionId, documentId, line, column)
}

function changeOf(sessionId: string, request: CancellablePromise<WorkspaceChange>): CancellablePromise<GoIDEWorkspaceChange> {
  return request.then((change) => ({ ...change, sessionId }))
}

export function requestRename(sessionId: string, documentId: string, line: number, column: number, newName: string): CancellablePromise<GoIDEWorkspaceChange> {
  return changeOf(sessionId, GoIDEBindings.Rename(sessionId, documentId, line, column, newName))
}

export function requestFormatting(sessionId: string, documentId: string): CancellablePromise<FormatResult> {
  return GoIDEBindings.FormatDocument(sessionId, documentId)
}

export type GoIDEImplementationMarker = ImplementationMarker

export function requestImplementationMarkers(sessionId: string, documentId: string): CancellablePromise<ImplementationMarker[]> {
  return GoIDEBindings.ImplementationMarkers(sessionId, documentId)
}

export function requestCodeActions(sessionId: string, documentId: string, selection: EditorRange, only: string[] = []): CancellablePromise<CodeActionEntry[]> {
  return GoIDEBindings.CodeActions(sessionId, documentId, selection, only)
}

/** Riordina o rimuove parametri e risultati (indici dei campi attuali) di firma e chiamate; restituisce l'anteprima. */
export function requestChangeSignature(sessionId: string, documentId: string, caret: EditorRange, params: number[], results: number[]): CancellablePromise<GoIDEWorkspaceChange> {
  return changeOf(sessionId, GoIDEBindings.ChangeSignature(sessionId, documentId, caret, params, results))
}

export function requestResolveCodeAction(sessionId: string, actionId: string): CancellablePromise<GoIDEWorkspaceChange> {
  return changeOf(sessionId, GoIDEBindings.ResolveCodeAction(sessionId, actionId))
}

export function requestOrganizeImports(sessionId: string, documentId: string): CancellablePromise<GoIDEWorkspaceChange> {
  return changeOf(sessionId, GoIDEBindings.OrganizeImports(sessionId, documentId))
}

export function requestProjectSearch(query: SearchQuery): CancellablePromise<SearchResult> {
  return GoIDEBindings.SearchProject(query)
}

/** Avvia la ricerca progressiva: i risultati arrivano con gli eventi `search.matches`. */
export function startProjectSearch(query: SearchQuery): Promise<GoIDESearchStreamInfo> {
  return GoIDEBindings.StartProjectSearch(query)
}

/** Ferma la ricerca progressiva precedente (cambio query, chiusura del pannello). */
export function cancelProjectSearch(sessionId: string, id: string): Promise<void> {
  return GoIDEBindings.CancelProjectSearch(sessionId, id)
}

/** Dice se Find in Files usa ripgrep (veloce) o il motore Go di fallback. */
export function requestRipgrepStatus(): Promise<GoIDERipgrepInfo> {
  return GoIDEBindings.RipgrepStatus()
}

/** Scarica il ripgrep pinnato nella cartella tools gestita (SHA-256 verificata dal backend). */
export function installRipgrep(): Promise<GoIDERipgrepInfo> {
  return GoIDEBindings.InstallRipgrep()
}

export function requestSemanticTokens(sessionId: string, documentId: string): CancellablePromise<SemanticTokensResult> {
  return GoIDEBindings.SemanticTokens(sessionId, documentId)
}

export function requestInlayHints(sessionId: string, documentId: string, visible: EditorRange): CancellablePromise<InlayHintsResult> {
  return GoIDEBindings.InlayHints(sessionId, documentId, visible)
}

export function requestDocumentHighlights(sessionId: string, documentId: string, line: number, column: number): CancellablePromise<HighlightsResult> {
  return GoIDEBindings.DocumentHighlights(sessionId, documentId, line, column)
}

export function requestRecursiveCalls(sessionId: string, documentId: string): CancellablePromise<RecursiveCallsResult> {
  return GoIDEBindings.RecursiveCalls(sessionId, documentId)
}

export function requestQuickDefinition(sessionId: string, documentId: string, line: number, column: number): CancellablePromise<QuickDefinitionResult> {
  return GoIDEBindings.QuickDefinition(sessionId, documentId, line, column)
}

/** What the macro at the position expands to. Fails with a message for the user when there is no macro there. */
export function requestExpandMacro(sessionId: string, documentId: string, line: number, column: number): CancellablePromise<MacroExpansion> {
  return GoIDEBindings.ExpandMacro(sessionId, documentId, line, column)
}

/** Le dichiarazioni dei simboli alle posizioni indicate di un file, anche chiuso; il sorgente c'è solo per quelle del progetto. */
export function requestUsedDefinitions(sessionId: string, relativePath: string, positions: GoIDEEditorRange[]): Promise<GoIDEQuickDefinition[]> {
  return GoIDEBindings.UsedDefinitions(sessionId, relativePath, positions)
}

export type GoIDEHierarchyItem = HierarchyItem

/** Call Hierarchy ("call") o Type Hierarchy ("type") sul simbolo alla posizione indicata. */
export function requestPrepareHierarchy(sessionId: string, documentId: string, kind: 'call' | 'type', line: number, column: number): CancellablePromise<HierarchyItem[]> {
  return GoIDEBindings.PrepareHierarchy(sessionId, documentId, kind, line, column)
}

/** Figli di un nodo: incoming/outgoing per le chiamate, supertypes/subtypes per i tipi. */
export function requestExpandHierarchy(sessionId: string, direction: string, token: string): CancellablePromise<HierarchyItem[]> {
  return GoIDEBindings.ExpandHierarchy(sessionId, direction, token)
}

export function requestHierarchyPreview(sessionId: string, token: string): Promise<GoIDEQuickDefinition> {
  return GoIDEBindings.HierarchyPreview(sessionId, token)
}
