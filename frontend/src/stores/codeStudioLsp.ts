import { isRemoteSessionId } from '@/lib/code-studio/remoteSession'
import { diagnosticEventBatch } from '@/lib/code-studio/diagnosticEvents'
import { patchToolView, toolKey, useStudioTools } from '@/components/code-studio/studioToolState'
import type { CodeStudioResourceMode } from '@/components/code-studio/codeStudioResourceMode'
import type { CodeStudioEditorMode } from '@/components/code-studio/codeStudioEditorModes'
import type { CodeStudioSignature } from '@/components/code-studio/codeStudioChangeSignature'
import { create } from 'zustand'
import { nextLanguageServerProgress } from '@/lib/code-studio/lspProgress'
import { isStaleLinterError } from '@/lib/code-studio/staleLinter'
import { safeSetItem } from '@/lib/safeLocalStorage'
import type { CancellablePromise } from '@wailsio/runtime'
import { ideLanguage } from '@/components/ide/languages'
import { GO_LANGUAGE_ID } from '@/lib/code-studio/goLanguage'
import { projectHasGo } from '@/lib/code-studio/goProject'
import { subscribeGoIDEEvents, type GoIDEEvent, type GoIDEExecution } from '@/lib/code-studio-api'
import {
  detectGopls,
  detectLinter,
  installGopls,
  installLinter,
  requestLint,
  restartLanguageServer,
  startLanguageServer,
  stopLanguageServer,
  getLanguageServerStatus,
  type GoIDEDiagnosticsReport,
  type GoIDEEditorLocation,
  type GoIDEGoplsInfo,
  type GoIDELanguageServerProgress,
  type GoIDELanguageServerSettings,
  type GoIDELanguageServerStatus,
  type GoIDESearchResult,
  type GoIDEWorkspaceChange,
  type GoIDELinterInfo,
  type GoIDELinterKind,
  type GoIDELintResult,
  type GoIDESymbolNode,
  type GoIDEQuickDefinition,
  type GoIDEHierarchyItem,
} from '@/lib/code-studio-lsp-api'
import { autoSaveDelayValue } from '@/lib/code-studio/codeStudioAutoSave'
import { useCodeStudioStore } from './codeStudio'

const SETTINGS_KEY = 'adomnia.codestudio.lsp.v1'

export type GoIDEToolWindow = 'run' | 'problems' | 'references' | 'find' | 'terminal' | 'tests' | 'debug' | 'todo' | 'context' | 'profile' | 'trace' | 'sonar' | 'vulns' | 'fuzz' | 'errors' | 'architecture' | 'interfaces' | 'goroutines' | 'docs' | 'config' | 'impact' | 'git' | 'go' | 'preview' | 'ports' | 'routes' | 'fakerun'

export interface GoIDEHierarchyView {
  sessionId: string
  kind: 'call' | 'type'
  root: GoIDEHierarchyItem
  anchor?: { x: number; y: number }
}

export interface GoIDEEditorPreferences {
  formatOnSave: boolean
  organizeImportsOnSave: boolean
  lintOnSave: boolean
  /** Colori di gopls sopra la sintassi (parametri, variabili, tipi…). */
  semanticHighlighting: boolean
  /** Nomi dei parametri per literal e nil, type parameter dedotti. */
  inlayHints: boolean
  /** Tipi dedotti di := e range, tipi dei composite literal, valori delle costanti (richiede inlayHints). */
  typeHints: boolean
  /** Code Vision sopra le dichiarazioni: numero di usi e ultimo autore Git. */
  codeVision: boolean
  /** Scheda accanto alla funzione al cursore: cosa fa, chi la chiama. */
  explainCard: boolean
  /** Il sangue sull'IDE mentre gira un programma Blood. */
  bloodEffect: boolean
  /** Intestazioni di funzioni e blocchi fissate in alto mentre si scorre. */
  stickyScroll: boolean
  inlineDiagnostics: boolean
  inlineDiagnosticWarnings: boolean
  inlineDiagnosticInfo: boolean
  fontLigatures: boolean
  /** Dimensione del font dell'editor (Zoom In/Out/Reset). */
  fontSize: number
  /** Salva i file modificati quando l'editor perde il focus o la finestra passa in secondo piano. */
  autoSave: boolean
  /** Auto save a tempo (ms) dopo una pausa nella digitazione; 0 lo disattiva. */
  autoSaveDelayMs: number
  /** Rimuove gli spazi in coda alle righe al salvataggio (i file Go li sistema già gofmt). */
  trimTrailingWhitespace: boolean
  /** Un clic nel Project apre una tab di anteprima; doppio clic o una modifica la rendono permanente. */
  previewTab: boolean
  /** Tab dell'editor su più righe (fino a due), con altezza limitata; comune a tutti i linguaggi e allo split. */
  multilineTabs: boolean
  /** Modalità a basso consumo: normal, low (sempre) o auto (solo a batteria). */
  resourceMode: CodeStudioResourceMode
  /** Emulazione della tastiera nell'editor: normale, Vim o Emacs. */
  editorMode: CodeStudioEditorMode
}

export const EDITOR_FONT_SIZE = { min: 9, max: 28, default: 14 } as const

/** Quanto documento mostra l'hover di gopls: synopsis è il default perché full carica il
 *  doc comment del simbolo e delle dipendenze a ogni hover (il caso "entrare nei metodi"). */
export const HOVER_KINDS = ['synopsis', 'full', 'none'] as const
export type GoIDEHoverKind = (typeof HOVER_KINDS)[number]

export function isHoverKind(value: unknown): value is GoIDEHoverKind {
  return typeof value === 'string' && (HOVER_KINDS as readonly string[]).includes(value)
}

/** Tipo su cui generare i metodi di un'interfaccia scelta dall'utente. */
export interface GoIDEImplementRequest {
  sessionId: string
  documentId: string
  typeName: string
  /** Ultima riga della dichiarazione del tipo: l'asserzione va subito dopo. */
  declarationEndLine: number
  /** Cartella del file relativa al progetto, per capire se l'interfaccia è nello stesso package. */
  directory: string
}

/** Popup ancorato al cursore: Quick Definition e Show Usages non fanno lasciare il file corrente. */
export type GoIDECaretPopup =
  | { kind: 'definition'; anchor: { x: number; y: number }; result: GoIDEQuickDefinition }
  | { kind: 'usages'; anchor: { x: number; y: number }; sessionId: string; title: string; locations: GoIDEEditorLocation[]; groupLabel?: string }

export interface GoIDELintState {
  running: boolean
  result: GoIDELintResult | null
  error: string | null
  /** Vista unica per Problems e status bar: diagnostica del linter più errori dell'ultima build. */
  reports: Record<string, GoIDEDiagnosticsReport>
  linterReports?: Record<string, GoIDEDiagnosticsReport>
  /** Diagnostici dell'ultima build/run del linguaggio (es. cargo): si sostituiscono a ogni esecuzione. */
  buildReports?: Record<string, GoIDEDiagnosticsReport>
  /** Findings of the project linters, by language: each run replaces only those of its language. */
  languageReports?: Record<string, Record<string, GoIDEDiagnosticsReport>>
}

export interface GoIDEReferencesView {
  title: string
  locations: GoIDEEditorLocation[]
}

/** Operazione lunga visibile all'utente (avvio/riavvio di gopls, crash, installazione). */
export interface GoIDEActivity {
  label: string
  detail?: string
  startedAt: number
  /** true quando l'utente può forzare il riavvio di gopls da qui. */
  forceReload?: boolean
  /** true quando l'operazione è terminata con errore. */
  error?: boolean
}

interface GoIDELspState {
  settings: GoIDELanguageServerSettings
  preferences: GoIDEEditorPreferences
  /** Il portatile va a batteria (Battery Status API); pesa solo con resourceMode 'auto'. */
  onBattery: boolean
  status: Record<string, GoIDELanguageServerStatus>
  progress: Record<string, GoIDELanguageServerProgress | null>
  /** Operazione in corso o errore da mostrare all'utente, per sessione. */
  activity: Record<string, GoIDEActivity | null>
  gopls: Record<string, GoIDEGoplsInfo | null>
  linter: Record<string, GoIDELinterInfo | null>
  lint: Record<string, GoIDELintState>
  symbols: Record<string, GoIDESymbolNode[]>
  diagnostics: Record<string, Record<string, GoIDEDiagnosticsReport>>
  userStopped: Record<string, boolean>
  toolWindow: GoIDEToolWindow
  references: Record<string, GoIDEReferencesView | null>
  search: Record<string, GoIDESearchResult | null>
  message: string | null
  pendingChange: GoIDEWorkspaceChange | null
  /** Eseguita se l'anteprima viene chiusa senza applicare (es. per annullare un'inserzione preparatoria). */
  pendingChangeOnCancel: (() => void) | null
  /** For a change that is written whole to the saved files instead of through the editor. Ignored for any other change. */
  pendingChangeApply: { change: GoIDEWorkspaceChange; apply: () => Promise<void>; notes: readonly string[] } | null
  caretPopup: GoIDECaretPopup | null
  /** Call Hierarchy / Type Hierarchy aperta (una alla volta). */
  hierarchy: GoIDEHierarchyView | null
  /** Menu Code → Generate… aperto accanto al cursore. */
  generateMenu: { x: number; y: number } | null
  implementRequest: GoIDEImplementRequest | null
  /** Change Signature aperto sulla firma letta dal cursore. */
  changeSignatureRequest: { sessionId: string; documentId: string; signature: CodeStudioSignature } | null
  renameRequest: { sessionId: string; documentId: string; line: number; column: number } | null
  findRequest: { token: number; query: string; include?: string; focus?: 'find' | 'replace' } | null
  /** Apre Find in Files; include limita la ricerca, es. "internal/api/**" per Find in Folder. focus porta il cursore sul campo Replace. */
  requestFind: (query: string, include?: string, focus?: 'find' | 'replace') => void
  /** Nuovo terminale nella cartella indicata (relativa al progetto), da Open In → Terminal dell'albero. */
  terminalRequest: { token: number; workingDirectory: string } | null
  requestTerminal: (workingDirectory: string) => void
  detectGopls: (sessionId: string) => Promise<GoIDEGoplsInfo | null>
  ensureStarted: (sessionId: string) => Promise<void>
  start: (sessionId: string, userInitiated?: boolean) => Promise<void>
  stop: (sessionId: string) => Promise<void>
  restart: (sessionId: string, userInitiated?: boolean) => Promise<void>
  refreshAfterToolchainChange: (sessionId: string) => Promise<void>
  install: (sessionId: string) => Promise<GoIDEExecution | null>
  detectLinter: (sessionId: string) => Promise<GoIDELinterInfo | null>
  installLinter: (sessionId: string, kind: GoIDELinterKind) => Promise<GoIDEExecution | null>
  runLint: (sessionId: string, changedOnly?: boolean) => Promise<void>
  cancelLint: (sessionId: string) => void
  setLanguageLintReports: (sessionId: string, language: string, reports: readonly GoIDEDiagnosticsReport[]) => void
  /** Dimentica lo stato (diagnostica, lint, build) di una sessione chiusa. */
  clearSession: (sessionId: string) => void
  updateSettings: (sessionId: string | null, patch: Partial<GoIDELanguageServerSettings>) => Promise<void>
  updatePreferences: (patch: Partial<GoIDEEditorPreferences>) => void
  showToolWindow: (view: GoIDEToolWindow) => void
  toggleBottomPane: () => void
  showReferences: (sessionId: string, view: GoIDEReferencesView) => void
  setSearchResult: (sessionId: string, result: GoIDESearchResult | null) => void
  handleEvent: (event: GoIDEEvent) => void
  dismissActivity: (sessionId: string) => void
  clearMessage: () => void
  showCaretPopup: (popup: GoIDECaretPopup | null) => void
}

interface PersistedSettings {
  settings: GoIDELanguageServerSettings
  preferences: GoIDEEditorPreferences
  /** Versione delle preferenze salvate, per le migrazioni una tantum. */
  version?: number
}

/** v3: minimappa rimossa; la chiave salvata dalle versioni precedenti viene scartata.
 *  v4: aggiunto autoSaveDelayMs (auto save a tempo); i valori assenti restano al default. */
const PREFERENCES_VERSION = 4

const DEFAULT_SETTINGS: GoIDELanguageServerSettings = { gofumpt: false, staticcheck: false, placeholders: true, semanticLinks: false, vulncheck: false, hoverKind: 'synopsis' }
const DEFAULT_PREFERENCES: GoIDEEditorPreferences = {
  formatOnSave: true, organizeImportsOnSave: true, lintOnSave: false, semanticHighlighting: true, inlayHints: true,
  inlineDiagnostics: true, inlineDiagnosticWarnings: true, inlineDiagnosticInfo: true,
  typeHints: false, codeVision: true, explainCard: true, bloodEffect: true, stickyScroll: true, fontLigatures: false, fontSize: EDITOR_FONT_SIZE.default,
  autoSave: false, autoSaveDelayMs: 0, trimTrailingWhitespace: false, previewTab: false, multilineTabs: false, resourceMode: 'normal', editorMode: 'default',
}
const EMPTY_LINT: GoIDELintState = { running: false, result: null, error: null, reports: {} }

type LintSources = Pick<GoIDELintState, 'linterReports' | 'buildReports' | 'languageReports'>

/** Replaces one source of findings and merges them all again into the single view. */
function withReports(current: LintSources | undefined, patch: LintSources): LintSources & Pick<GoIDELintState, 'reports'> {
  const sources = { linterReports: current?.linterReports, buildReports: current?.buildReports, languageReports: current?.languageReports, ...patch }
  const reports = [sources.buildReports, ...Object.values(sources.languageReports ?? {})].reduce<GoIDELintState['reports']>((merged, next) => mergedReports(merged, next), sources.linterReports ?? {})
  return { ...sources, reports }
}
const runningLints = new Map<string, CancellablePromise<GoIDELintResult>>()

function loadPersisted(): PersistedSettings {
  try {
    const raw = localStorage.getItem(SETTINGS_KEY)
    if (!raw) return { settings: DEFAULT_SETTINGS, preferences: DEFAULT_PREFERENCES }
    const parsed = JSON.parse(raw) as Partial<PersistedSettings>
    const { minimap: _removed, ...preferences } = (parsed.preferences ?? {}) as Partial<GoIDEEditorPreferences> & { minimap?: unknown }
    return {
      // Un hoverKind salvato da una versione futura o corrotto non deve restare: si riparte dal default.
      settings: { ...DEFAULT_SETTINGS, ...parsed.settings, semanticLinks: false, hoverKind: isHoverKind(parsed.settings?.hoverKind) ? parsed.settings.hoverKind : DEFAULT_SETTINGS.hoverKind },
      // autoSaveDelayMs viene da un file locale: valori corrotti o fuori scala disattivano l'auto save invece di salvarlo.
      preferences: { ...DEFAULT_PREFERENCES, ...preferences, autoSaveDelayMs: autoSaveDelayValue(preferences.autoSaveDelayMs) },
    }
  } catch {
    return { settings: DEFAULT_SETTINGS, preferences: DEFAULT_PREFERENCES }
  }
}

function errorMessage(error: unknown): string {
  return error instanceof Error ? error.message : String(error)
}

export function isGoplsInstall(execution: Pick<GoIDEExecution, 'kind' | 'command'>): boolean {
  return execution.kind === 'install' && execution.command.includes('golang.org/x/tools/gopls@')
}

function isTrusted(sessionId: string): boolean {
  const session = useCodeStudioStore.getState().sessions.find((item) => item.id === sessionId)
  return session?.project.authorization === 'tooling-permitted'
}

const persisted = loadPersisted()
let unsubscribe: (() => void) | null = null

/** Due report della stessa risorsa con diagnostiche identiche (la versione del documento non conta). */
export function sameDiagnostics(previous: GoIDEDiagnosticsReport | undefined, next: GoIDEDiagnosticsReport): boolean {
  if (!previous) return next.diagnostics.length === 0
  return previous.diagnostics.length === next.diagnostics.length && JSON.stringify(previous.diagnostics) === JSON.stringify(next.diagnostics)
}

export const useCodeStudioLspStore = create<GoIDELspState>((set, get) => ({
  settings: persisted.settings,
  preferences: persisted.preferences,
  onBattery: false,
  status: {},
  progress: {},
  gopls: {},
  linter: {},
  lint: {},
  symbols: {},
  diagnostics: {},
  userStopped: {},
  toolWindow: 'run',
  activity: {},
  references: {},
  search: {},
  message: null,
  pendingChange: null,
  pendingChangeOnCancel: null,
  pendingChangeApply: null,
  caretPopup: null,
  hierarchy: null,
  generateMenu: null,
  implementRequest: null,
  changeSignatureRequest: null,
  renameRequest: null,
  findRequest: null,
  terminalRequest: null,

  requestFind: (query, include, focus) => {
    set((state) => ({ findRequest: { token: (state.findRequest?.token ?? 0) + 1, query, include, focus } }))
    get().showToolWindow('find')
  },

  requestTerminal: (workingDirectory) => {
    set((state) => ({ terminalRequest: { token: (state.terminalRequest?.token ?? 0) + 1, workingDirectory } }))
    get().showToolWindow('terminal')
  },

  detectGopls: async (sessionId) => {
    try {
      const info = await detectGopls(sessionId)
      set((state) => ({ gopls: { ...state.gopls, [sessionId]: info } }))
      return info
    } catch (error) {
      set({ message: errorMessage(error) })
      return null
    }
  },

  // Avvio automatico solo per progetti già autorizzati, con gopls presente e mai fermato dall'utente.
  ensureStarted: async (sessionId) => {
    if (!unsubscribe) unsubscribe = subscribeGoIDEEvents(diagnosticEventBatch((events) => {
      if (events[0]?.type !== 'lsp.diagnostics') {
        for (const event of events) get().handleEvent(event)
        return
      }
      set((state) => {
        const diagnostics = { ...state.diagnostics }
        const changed = new Set<string>()
        for (const event of events) {
          if (!event.sessionId) continue
          const report = event.payload as GoIDEDiagnosticsReport
          const eventSession = event.sessionId
          if (sameDiagnostics(diagnostics[eventSession]?.[report.uri], report)) continue
          if (!changed.has(eventSession)) diagnostics[eventSession] = { ...(diagnostics[eventSession] ?? {}) }
          changed.add(eventSession)
          if (report.diagnostics.length === 0) delete diagnostics[eventSession][report.uri]
          else diagnostics[eventSession][report.uri] = report
        }
        return changed.size ? { diagnostics } : state
      })
    }))
    if (!isTrusted(sessionId)) return
    // A Python, Java or plain folder never pays for gopls (≈125 MB and a second of CPU at startup).
    // Units arrive after the session opens: CodeStudioPanel calls this again when they include Go.
    const session = useCodeStudioStore.getState().sessions.find((item) => item.id === sessionId)
    if (session && !projectHasGo(session.project)) return
    if (get().linter[sessionId] === undefined) void get().detectLinter(sessionId)
    if (get().userStopped[sessionId]) return
    try {
      const status = await getLanguageServerStatus(sessionId)
      set((state) => ({ status: { ...state.status, [sessionId]: status } }))
      if (status.state === 'ready' || status.state === 'starting') return
    } catch {
      return
    }
    // WSL detection is blocked before trust, and tools may be installed directly in Linux.
    const cached = get().gopls[sessionId]
    const info = !cached || (cached.source === 'wsl' && !cached.available)
      ? await get().detectGopls(sessionId)
      : cached
    if (info?.available) await get().start(sessionId, false)
  },

  start: async (sessionId, userInitiated = true) => {
    set((state) => ({
      userStopped: { ...state.userStopped, [sessionId]: false },
      message: null,
      activity: { ...state.activity, [sessionId]: { label: 'Starting gopls…', startedAt: Date.now(), forceReload: true } },
    }))
    try {
      const status = await startLanguageServer(sessionId, get().settings, userInitiated)
      set((state) => ({ status: { ...state.status, [sessionId]: status }, activity: { ...state.activity, [sessionId]: status.state === 'ready' ? null : state.activity[sessionId] } }))
    } catch (error) {
      const detail = errorMessage(error)
      set((state) => ({ message: detail, activity: { ...state.activity, [sessionId]: { label: 'gopls did not start', detail, startedAt: Date.now(), forceReload: true, error: true } } }))
    }
  },

  stop: async (sessionId) => {
    set((state) => ({ userStopped: { ...state.userStopped, [sessionId]: true }, activity: { ...state.activity, [sessionId]: null } }))
    try { await stopLanguageServer(sessionId) } catch (error) { set({ message: errorMessage(error) }) }
  },

  restart: async (sessionId, userInitiated = true) => {
    set((state) => ({
      userStopped: { ...state.userStopped, [sessionId]: false },
      message: null,
      activity: { ...state.activity, [sessionId]: { label: 'Restarting gopls…', startedAt: Date.now(), forceReload: true } },
    }))
    try {
      const status = await restartLanguageServer(sessionId, get().settings, userInitiated)
      set((state) => ({ status: { ...state.status, [sessionId]: status }, activity: { ...state.activity, [sessionId]: status.state === 'ready' ? null : state.activity[sessionId] } }))
    } catch (error) {
      const detail = errorMessage(error)
      set((state) => ({ message: detail, activity: { ...state.activity, [sessionId]: { label: 'gopls did not restart', detail, startedAt: Date.now(), forceReload: true, error: true } } }))
    }
  },

  refreshAfterToolchainChange: async (sessionId) => {
    const info = await get().detectGopls(sessionId)
    if (!info?.available || !isTrusted(sessionId)) return
    const state = get().status[sessionId]?.state
    if (state === 'ready' || state === 'starting') await get().restart(sessionId, false)
    else if (!get().userStopped[sessionId]) await get().start(sessionId, false)
  },

  install: async (sessionId) => {
    set((state) => ({ activity: { ...state.activity, [sessionId]: { label: 'Installing gopls…', startedAt: Date.now() } } }))
    try {
      return await installGopls(sessionId)
    } catch (error) {
      const detail = errorMessage(error)
      set((state) => ({ message: detail, activity: { ...state.activity, [sessionId]: { label: 'gopls installation failed', detail, startedAt: Date.now(), error: true } } }))
      return null
    }
  },

  detectLinter: async (sessionId) => {
    if (isRemoteSessionId(sessionId)) return null // linters do not run on a Remote SSH server yet
    try {
      const info = await detectLinter(sessionId)
      set((state) => ({ linter: { ...state.linter, [sessionId]: info } }))
      return info
    } catch (error) {
      set({ message: errorMessage(error) })
      return null
    }
  },

  installLinter: async (sessionId, kind) => {
    try {
      return await installLinter(sessionId, kind)
    } catch (error) {
      set({ message: errorMessage(error) })
      return null
    }
  },

  // Una sola esecuzione per sessione: una nuova richiesta annulla quella in corso.
  runLint: async (sessionId, changedOnly = false) => {
    get().cancelLint(sessionId)
    const request = requestLint(sessionId, changedOnly)
    runningLints.set(sessionId, request)
    const update = (patch: Partial<GoIDELintState>) => set((state) => ({ lint: { ...state.lint, [sessionId]: { ...(state.lint[sessionId] ?? EMPTY_LINT), ...patch } } }))
    update({ running: true, error: null })
    try {
      const result = await request
      if (runningLints.get(sessionId) !== request) return
      const reports = Object.fromEntries(result.reports.map((report) => [report.uri, report as unknown as GoIDEDiagnosticsReport]))
      update({ running: false, result, ...withReports(get().lint[sessionId], { linterReports: reports }) })
    } catch (error) {
      if (runningLints.get(sessionId) !== request) return
      const message = errorMessage(error)
      update({ running: false, error: message })
      // golangci-lint compilato con un Go più vecchio: lo si ricompila (con consenso) e il lint riparte da solo.
      if (isStaleLinterError(message)) void import('@/components/code-studio/codeStudioLinterRebuild').then((module) => module.rebuildStaleLinter(sessionId, changedOnly))
    } finally {
      if (runningLints.get(sessionId) === request) runningLints.delete(sessionId)
    }
  },

  cancelLint: (sessionId) => {
    const running = runningLints.get(sessionId)
    if (!running) return
    runningLints.delete(sessionId)
    void running.cancel()
    set((state) => ({ lint: { ...state.lint, [sessionId]: { ...(state.lint[sessionId] ?? EMPTY_LINT), running: false } } }))
  },

  setLanguageLintReports: (sessionId, language, reports) => set((state) => {
    const current = state.lint[sessionId] ?? EMPTY_LINT
    const own = Object.fromEntries(reports.map((report) => [report.uri, report]))
    const patch = ideLanguage(language)?.lintsLikeBuild ? { buildReports: own } : { languageReports: { ...current.languageReports, [language]: own } }
    return { lint: { ...state.lint, [sessionId]: { ...current, ...withReports(current, patch) } } }
  }),

  updateSettings: async (sessionId, patch) => {
    const settings = { ...get().settings, ...patch }
    set({ settings })
    safeSetItem(SETTINGS_KEY, JSON.stringify({ settings, preferences: get().preferences, version: PREFERENCES_VERSION }))
    if (sessionId && get().status[sessionId]?.state === 'ready') await get().restart(sessionId, false)
  },

  updatePreferences: (patch) => {
    const preferences = { ...get().preferences, ...patch }
    set({ preferences })
    safeSetItem(SETTINGS_KEY, JSON.stringify({ settings: get().settings, preferences, version: PREFERENCES_VERSION }))
  },

  toggleBottomPane: () => {
    const { layout, updateLayout } = useCodeStudioStore.getState()
    // Search project è un modale, non una tool window del pannello in basso: riaprendo il pannello si torna a Run.
    if (!layout.bottomOpen && get().toolWindow === 'find') set({ toolWindow: 'run' })
    updateLayout({ bottomOpen: !layout.bottomOpen })
  },

  showToolWindow: (toolWindow) => {
    useStudioTools.setState({ maximized: null })
    const sessionId = useCodeStudioStore.getState().activeSessionId
    if (sessionId) patchToolView(toolKey(sessionId, 'logs'), 'open', false)
    set({ toolWindow })
    if (!useCodeStudioStore.getState().layout.bottomOpen) useCodeStudioStore.getState().updateLayout({ bottomOpen: true })
  },

  showReferences: (sessionId, view) => {
    set((state) => ({ references: { ...state.references, [sessionId]: view } }))
    get().showToolWindow('references')
  },

  setSearchResult: (sessionId, result) => set((state) => ({ search: { ...state.search, [sessionId]: result } })),

  handleEvent: (event) => {
    const sessionId = event.sessionId
    if (!sessionId) return
    if (event.type === 'lsp.status') {
      const status = event.payload as GoIDELanguageServerStatus
      // Questo store segue gopls: lo stato degli altri language server della sessione non lo sovrascrive.
      if (status.language && status.language !== GO_LANGUAGE_ID) return
      set((state) => {
        const cleared = status.state === 'stopped' || status.state === 'crashed'
        const activity = status.state === 'ready' || status.state === 'stopped'
          ? null
          : status.state === 'crashed'
            ? (state.activity[sessionId]?.error ? state.activity[sessionId] : { label: 'gopls crashed', detail: status.error, startedAt: Date.now(), forceReload: true, error: true })
            : state.activity[sessionId]
        return {
          status: { ...state.status, [sessionId]: status },
          activity: { ...state.activity, [sessionId]: activity },
          progress: cleared ? { ...state.progress, [sessionId]: null } : state.progress,
          diagnostics: cleared ? { ...state.diagnostics, [sessionId]: {} } : state.diagnostics,
        }
      })
      return
    }
    if (event.type === 'build.diagnostics') {
      // Gli errori dell'ultima build sostituiscono i precedenti: una build pulita li azzera.
      const payload = event.payload as { reports?: GoIDEDiagnosticsReport[] } | undefined
      const buildReports = Object.fromEntries((payload?.reports ?? []).map((report) => [report.uri, report]))
      set((state) => {
        const current = state.lint[sessionId] ?? EMPTY_LINT
        return { lint: { ...state.lint, [sessionId]: { ...current, ...withReports(current, { buildReports }) } } }
      })
      return
    }
    if (event.type === 'lsp.diagnostics') {
      const report = event.payload as GoIDEDiagnosticsReport
      set((state) => {
        const previous = state.diagnostics[sessionId]?.[report.uri]
        // Il server ripubblica spesso lo stesso elenco: stesso contenuto, nessun re-render di editor e pannelli.
        if (sameDiagnostics(previous, report)) return state
        const current = { ...(state.diagnostics[sessionId] ?? {}) }
        if (report.diagnostics.length === 0) delete current[report.uri]
        else current[report.uri] = report
        return { diagnostics: { ...state.diagnostics, [sessionId]: current } }
      })
      return
    }
    if (event.type === 'lsp.progress') {
      const progress = event.payload as GoIDELanguageServerProgress
      set((state) => ({ progress: { ...state.progress, [sessionId]: nextLanguageServerProgress(state.progress[sessionId] ?? null, progress) } }))
      return
    }
    if (event.type === 'lsp.message') {
      set({ message: (event.payload as { message?: string })?.message ?? null })
      return
    }
    if (event.type === 'run.finished') {
      const execution = event.payload as GoIDEExecution
      if (execution?.kind !== 'install') return
      void get().detectLinter(sessionId)
      if (!isGoplsInstall(execution)) return
      if (execution.status === 'exited') void get().refreshAfterToolchainChange(sessionId)
      else set((state) => ({ activity: { ...state.activity, [sessionId]: { label: 'gopls installation failed', detail: execution.error || 'Check the Run console for details.', startedAt: Date.now(), error: true } } }))
    }
  },

  dismissActivity: (sessionId) => set((state) => ({ activity: { ...state.activity, [sessionId]: null } })),

  clearMessage: () => set({ message: null }),
  showCaretPopup: (popup) => set({ caretPopup: popup }),

  clearSession: (sessionId) =>
    set((state) => {
      // Alla chiusura della sessione non devono restare i report dell'ultima build: riaprendo lo
      // stesso progetto riaffiorerebbero finché non parte un'esecuzione nuova.
      const lint = { ...state.lint }
      const diagnostics = { ...state.diagnostics }
      const progress = { ...state.progress }
      delete lint[sessionId]
      delete diagnostics[sessionId]
      delete progress[sessionId]
      return { lint, diagnostics, progress }
    }),
}))

/** Unisce diagnostica gopls e risultati del linter per file, mantenendo la sorgente di ogni voce. */
export function mergedReports(gopls: Record<string, GoIDEDiagnosticsReport> | undefined, lint: Record<string, GoIDEDiagnosticsReport> | undefined): Record<string, GoIDEDiagnosticsReport> {
  const merged: Record<string, GoIDEDiagnosticsReport> = { ...(gopls ?? {}) }
  for (const [uri, report] of Object.entries(lint ?? {})) {
    const existing = merged[uri]
    merged[uri] = existing ? { ...existing, diagnostics: [...existing.diagnostics, ...report.diagnostics] } : report
  }
  return merged
}

/** Conta errori e warning della sessione per status bar e Problems. */
export function diagnosticCounts(reports: Record<string, GoIDEDiagnosticsReport> | undefined): { errors: number; warnings: number } {
  let errors = 0
  let warnings = 0
  for (const report of Object.values(reports ?? {})) {
    for (const diagnostic of report.diagnostics) {
      if (diagnostic.severity === 1) errors += 1
      else if (diagnostic.severity === 2) warnings += 1
    }
  }
  return { errors, warnings }
}

/** Sezione Code Studio di adomnia-settings.json: solo preferenze globali, mai stato dei progetti. */
export interface CodeStudioSettingsExport {
  settings: GoIDELanguageServerSettings
  preferences: GoIDEEditorPreferences
}

export function exportCodeStudioSettings(): CodeStudioSettingsExport {
  const { settings, preferences } = useCodeStudioLspStore.getState()
  return { settings: { ...settings }, preferences: { ...preferences } }
}

/** Tiene solo le chiavi note del tipo atteso (booleano, numero o stringa): un file importato non può introdurre valori arbitrari. */
function knownValues<T extends object>(defaults: T, value: unknown): Partial<T> {
  if (!value || typeof value !== 'object') return {}
  const source = value as Record<string, unknown>
  return Object.fromEntries(Object.keys(defaults).filter((key) => {
    const expected = typeof (defaults as Record<string, unknown>)[key]
    return (expected === 'boolean' || expected === 'number' || expected === 'string') && typeof source[key] === expected
  }).map((key) => [key, source[key]])) as Partial<T>
}

/** Applica la sezione Code Studio importata; restituisce false se il file non ne contiene una valida. */
export function importCodeStudioSettings(value: unknown, activeSessionId: string | null): boolean {
  if (!value || typeof value !== 'object') return false
  const section = value as Partial<Record<keyof CodeStudioSettingsExport, unknown>>
  const preferences = knownValues(DEFAULT_PREFERENCES, section.preferences)
  const settings = knownValues(DEFAULT_SETTINGS, section.settings)
  delete settings.semanticLinks
  // Anche una stringa del tipo giusto può essere un valore che gopls non conosce: vale l'elenco chiuso.
  if (!isHoverKind(settings.hoverKind)) delete settings.hoverKind
  if (Object.keys(preferences).length === 0 && Object.keys(settings).length === 0) return false
  const store = useCodeStudioLspStore.getState()
  store.updatePreferences(preferences)
  void store.updateSettings(activeSessionId, settings)
  return true
}
