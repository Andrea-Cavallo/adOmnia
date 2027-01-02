import type { GoIDECapabilities, GoIDEDocumentDiskState, GoIDEEvent, GoIDEFileEntry, GoIDEOpenDocument, GoIDEQuickOpenResult, GoIDERecentProject, GoIDERunConfiguration, GoIDERunRequest, GoIDESession, GoIDESessionView, GoIDEToolchainInfo, GoIDERecoveredBuffer, GoIDEToolchainInstallation, GoIDEExecution } from '@/lib/code-studio-api'
import type { GoIDEStudioWorkspace } from '@/lib/code-studio-workspaces-api'
import type { GoIDEFilesChanged } from '@/lib/code-studio/codeStudioDiskChanges'

export type GoIDEQuickRunKind = 'maven' | 'build' | 'run' | 'test' | 'tidy' | 'vet' | 'generate' | 'install' | 'make' | 'docker-build' | 'docker-run' | 'docker-compose' | 'command' | 'script' | 'bin' | 'example' | 'build-run'

export type GoIDESplitOrientation = 'right' | 'down'

export interface GoIDESplit {
  orientation: GoIDESplitOrientation
  /** File visibile nello split. */
  documentId: string
  /** Gruppo di tab proprio dello split, indipendente da quello principale. */
  tabs: string[]
}

export interface ClosedDocument {
  path: string
  external: boolean
}

export interface GoIDELayout {
  projectWidth: number
  structureWidth: number
  bottomHeight: number
  projectOpen: boolean
  structureOpen: boolean
  bottomOpen: boolean
}

export interface GoIDEEditorDocument extends GoIDEOpenDocument {
  buffer: string
  savedContent: string
  dirty: boolean
  saving: boolean
  saveError: string | null
  externalState: GoIDEDocumentDiskState | null
  /** Text of a save that failed without a verified outcome: compared with the disk before any resend. */
  unconfirmedSave?: string
  /** A text with no file behind it (openGeneratedText): neither the backend nor the language server knows it. */
  generated?: boolean
}

export interface GoIDEConsoleChunk {
  sequence: number
  stream: 'stdout' | 'stderr' | 'system'
  text: string
}

export interface GoIDEState {
  /** Tutte le sessioni aperte, di ogni workspace Code Studio: l'interfaccia mostra solo quelle del workspace attivo. */
  sessions: GoIDESession[]
  recentProjects: GoIDERecentProject[]
  activeSessionId: string | null
  /** Workspace Code Studio, indipendenti dai workspace API di adOmnia. */
  studioWorkspaces: GoIDEStudioWorkspace[]
  activeWorkspaceId: string
  capabilities: GoIDECapabilities | null
  loading: boolean
  initialized: boolean
  error: string | null
  layout: GoIDELayout
  directoryEntries: Record<string, Record<string, GoIDEFileEntry[]>>
  directoryLoading: Record<string, boolean>
  /** Cartelle la cui ultima lettura è fallita: l'albero non le richiede da solo. */
  directoryFailed: Record<string, boolean>
  showIgnoredBySession: Record<string, boolean>
  documents: GoIDEEditorDocument[]
  activeDocumentBySession: Record<string, string | null>
  pinnedDocuments: Record<string, boolean>
  closedDocuments: Record<string, ClosedDocument[]>
  splitBySession: Record<string, GoIDESplit | null>
  toolchains: Record<string, GoIDEToolchainInfo | null>
  toolchainInstallations: Record<string, GoIDEToolchainInstallation>
  executions: GoIDEExecution[]
  activeRunBySession: Record<string, string | null>
  consoleByRun: Record<string, GoIDEConsoleChunk[]>
  quickOpen: { open: boolean; query: string; loading: boolean; results: GoIDEQuickOpenResult[]; request: number }
  revealLocation: { documentId: string; line: number; column: number } | null
  /** Richiesta di mostrare un file HTML in una modalità di preview precisa (Open In → Browser). */
  htmlPreviewRequest: { token: number; mode: 'editor' | 'split' | 'preview' } | null
  recoveredBySession: Record<string, GoIDERecoveredBuffer[]>
  runConfigsBySession: Record<string, GoIDERunConfiguration[]>
  /** Esecuzione → configurazione che l'ha avviata: serve alla cronologia e al riavvio al salvataggio. */
  configByRun: Record<string, string>
  activeConfigBySession: Record<string, string | null>
  restoredSessions: Record<string, boolean>
  pathConflicts: Record<string, string[]>
  initialize: () => Promise<void>
  openProject: (path?: string) => Promise<void>
  createProject: (parentPath: string, name: string, modulePath: string, template?: string) => Promise<boolean>
  /** The Hub's "Try the demo": a small Go API in ~/adOmnia-demo, created on first use. */
  openDemoProject: () => Promise<boolean>
  removeRecentProject: (path: string) => Promise<void>
  selectSession: (sessionId: string) => Promise<void>
  setToolAuthorization: (allowed: boolean) => Promise<void>
  closeActiveSession: (discardDocuments?: boolean) => Promise<boolean>
  loadDirectory: (relativePath?: string, options?: { force?: boolean }) => Promise<void>
  toggleShowIgnored: () => Promise<void>
  /** preview: tab di anteprima, sostituita dalla prossima anteprima finché non la si modifica o la si rende permanente. */
  openDocument: (relativePath: string, options?: { preview?: boolean }) => Promise<string | null>
  /** Tab di anteprima (una per sessione), mostrata in corsivo. */
  previewDocumentBySession: Record<string, string | null>
  openLocation: (relativePath: string, line: number, column?: number) => Promise<void>
  openExternalLocation: (path: string, line: number, column?: number) => Promise<void>
  ensureDocumentLoaded: (relativePath: string) => Promise<GoIDEEditorDocument | null>
  selectDocument: (documentId: string) => void
  updateDocument: (documentId: string, buffer: string) => void
  /** Marca subito il documento come modificato senza copiare il buffer: il sync del testo arriva col debounce. */
  markDocumentDirty: (documentId: string) => void
  saveDocument: (documentId?: string, force?: boolean) => Promise<boolean>
  saveAllDocuments: (sessionId: string) => Promise<boolean>
  checkActiveDocument: () => Promise<void>
  /** Rilegge deliberatamente un file dal disco; conferma prima di scartare un buffer non salvato. */
  reloadDocumentFromDisk: (relativePath: string) => Promise<void>
  /** Aggiorna l'albero già aperto e i buffer del ramo scelto senza perdere modifiche non salvate. */
  refreshProject: (relativePath?: string) => Promise<void>
  resolveExternalChange: (documentId: string, action: 'reload' | 'keep') => void
  closeDocument: (documentId: string) => Promise<void>
  togglePinned: (documentId: string) => void
  reopenClosedDocument: () => Promise<void>
  setSplit: (orientation: GoIDESplitOrientation | null) => void
  setSplitDocument: (documentId: string) => void
  closeSplitTab: (documentId: string) => void
  setQuickOpen: (open: boolean) => void
  searchQuickOpen: (query: string) => Promise<void>
  detectToolchain: () => Promise<void>
  configureToolchain: (goBinary: string, environment: Record<string, string>) => Promise<boolean>
  startRun: (kind: GoIDEQuickRunKind, partial?: Partial<GoIDERunRequest>) => Promise<void>
  /** Ricarica go.mod/go.sum aperti dopo un comando che li modifica; i buffer sporchi ricevono solo l'avviso. */
  refreshModuleFiles: (sessionId: string) => Promise<void>
  /** Modifiche su disco segnalate dal watcher: ricarica i buffer puliti, avvisa sui modificati, aggiorna l'albero. */
  handleFilesChanged: (sessionId: string, batch: GoIDEFilesChanged) => Promise<void>
  stopRun: (runId?: string) => Promise<void>
  closeRun: (runId: string) => Promise<void>
  restartRun: (runId?: string) => Promise<void>
  sendRunInput: (runId: string, text: string) => Promise<boolean>
  hasActiveRuns: (sessionId: string) => Promise<boolean>
  loadRunConfigurations: (sessionId: string) => Promise<void>
  saveRunConfiguration: (config: GoIDERunConfiguration) => Promise<GoIDERunConfiguration | null>
  duplicateRunConfiguration: (configId: string) => Promise<void>
  renameRunConfiguration: (configId: string, name: string) => Promise<void>
  reorderRunConfigurations: (configIds: string[]) => Promise<void>
  deleteRunConfiguration: (configId: string) => Promise<void>
  selectRunConfiguration: (configId: string | null) => void
  startConfiguredRun: (configId: string, secrets: Record<string, string>) => Promise<void>
  startConfiguredBuild: (configId: string) => Promise<void>
  restoreSessionView: (sessionId: string) => Promise<void>
  checkPathConflicts: (sessionId: string, relativePath: string) => Promise<void>
  persistSessionView: (sessionId: string) => Promise<void>
  recoverBuffer: (sessionId: string, relativePath: string, options?: { confirmConflict?: boolean }) => Promise<void>
  discardRecoveredBuffer: (sessionId: string, relativePath: string) => Promise<void>
  handleEvent: (event: GoIDEEvent) => void
  clearRevealLocation: () => void
  requestHtmlPreview: (mode: 'editor' | 'split' | 'preview') => void
  updateLayout: (patch: Partial<GoIDELayout>) => void
  /** Hide All Tool Windows: chiude Project, Structure e il pannello in basso; di nuovo li ripristina com'erano. */
  toggleEditorMaximized: () => void
  clearError: () => void
  /** Ultimo avvio fallito prima di partire; vale finché `message` è ancora l'errore mostrato. */
  failedRun: { message: string; retry: () => Promise<void> } | null
}

export interface GoIDESessionViewExtension {
  save: (sessionId: string) => Partial<GoIDESessionView>
  restore: (sessionId: string, view: GoIDESessionView) => void
}
