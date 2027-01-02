import { isGoModPath, syncLocalReplaces } from '@/lib/goModLocalReplaces'
import { isRemoteSessionId, sessionStorageKey } from '@/lib/code-studio/remoteSession'
import { fuzzTargetOfCommand, parseFuzzSession, recordFuzzSession } from '@/lib/code-studio/codeStudioFuzzSessions'
import { recordRunHistory } from '@/lib/code-studio/codeStudioRunHistory'
import { caretsFor, restoreCarets } from '@/lib/code-studio/codeStudioCaretMemory'
import { create } from 'zustand'
import { startSharedEnvironmentSync } from '@/lib/code-studio/sharedEnvironment'
import { safeSetItem } from '@/lib/safeLocalStorage'
import { markStartup, recordStudioSwitch } from '@/lib/startupPerformance'
import { rememberedStudioSession, studioSessionMemoryKey } from '@/lib/code-studio/studioSessionMemory'
import { logDiskChanges } from '@/stores/codeStudioDiskLog'
import { createOutputBatcher, type OutputBatcher } from '@/lib/code-studio/outputBatcher'
import {
  checkGoIDEDocument,
  chooseGoIDEProjectFolder,
  closeGoIDEDocument,
  closeGoIDESession,
  configureGoIDEToolchain,
  createGoIDEProject,
  openGoIDEDemoProject,
  detectGoIDEToolchain,
  getGoIDECapabilities,
  hasActiveGoIDERuns,
  listGoIDEDirectory,
  listGoIDERuns,
  startGoIDEDirectoryStream,
  type GoIDEDirectoryStreamChunk,
  listRecentGoIDEProjects,
  openGoIDEDocument,
  openGoIDEProject,
  quickOpenGoIDEFiles,
  removeRecentGoIDEProject,
  restartGoIDERun,
  forgetGoIDERun,
  saveGoIDEDocument,
  setGoIDEToolAuthorization,
  startGoIDERun,
  stopGoIDERun,
  subscribeGoIDEEvents,
  writeGoIDERunInput,
  getGoIDESessionView,
  saveGoIDESessionView,
  listGoIDERecoveredBuffers,
  pruneMissingGoIDESessions,
  findGoIDESessionsForPath,
  listGoIDERunConfigurations,
  saveGoIDERunConfiguration,
  duplicateGoIDERunConfiguration,
  renameGoIDERunConfiguration,
  reorderGoIDERunConfigurations,
  deleteGoIDERunConfiguration,
  startGoIDEConfiguredRun,
  startGoIDEConfiguredBuild,
  type GoIDEExecution,
  type GoIDEFileEntry,
  type GoIDEOpenDocument,
  type GoIDESession,
  type GoIDEToolchainInfo,
  type GoIDEToolchainInstallation,
} from '@/lib/code-studio-api'
import { openExternalDocument } from '@/lib/code-studio-lsp-api'
import { DEFAULT_STUDIO_WORKSPACE_ID, listGoIDEStudioWorkspaces } from '@/lib/code-studio-workspaces-api'
import { codeStudioWindowContext } from '@/lib/code-studio-window-api'
import { confirm } from '@/lib/confirmDialog'
import { studioToast } from './codeStudioToast'
import { useCodeStudioLspStore } from './codeStudioLsp'
import { cancelBufferRecovery, scheduleBufferRecovery } from '@/lib/code-studio/codeStudioRecovery'
import { scheduleAutoSave } from '@/lib/code-studio/codeStudioAutoSave'
import { flushBufferSync } from '@/lib/code-studio/codeStudioBufferSync'
import { applyDiskState, SAVE_UNCONFIRMED } from '@/lib/code-studio/codeStudioSaveReconcile'
import { directoriesToRefresh, documentsToCheck, forgetReplacedDirectories, mergeBatches, wasDeleted, type GoIDEFilesChanged } from '@/lib/code-studio/codeStudioDiskChanges'
import { recordRecentFile } from '@/lib/recentFiles'
import { useWorkspaceHistory } from './codeStudioWorkspaceHistory'
import { loadLayout, LAYOUT_KEY } from './codeStudioLayoutState'
import { removeFromSplit, splitFromView, splitViewFor } from './codeStudioSplit'
import { replaceSession, sessionsInWorkspace } from './codeStudioSelectors'
import type { ClosedDocument, GoIDEConsoleChunk, GoIDEEditorDocument, GoIDELayout, GoIDESessionViewExtension, GoIDEState } from './codeStudioTypes'

export type { GoIDEQuickRunKind, GoIDESplitOrientation, GoIDESplit, GoIDELayout, GoIDEEditorDocument, GoIDEConsoleChunk, GoIDEState, GoIDESessionViewExtension } from './codeStudioTypes'
export { removeFromSplit } from './codeStudioSplit'
export { activeGoIDEDocument, activeGoIDERelativePath, dirtyGoIDEDocuments, goIDEDirtyDocuments, goIDEDirtyKey, replaceSession, sessionGoIDEDocument, sessionsInWorkspace } from './codeStudioSelectors'

const MAX_CLOSED_HISTORY = 20

/**
 * One scan per session+folder: expanding, collapsing and refreshing the same folder must not read
 * the disk twice, and an obsolete scan never overwrites the answer of a newer one (the same
 * cancellation rule Yazi applies to its directory loader).
 */
type DirectoryScan = { generation: number; promise: Promise<void> }
const directoryScans = new Map<string, DirectoryScan>()
let directoryScanGeneration = 0
/** Stream id of the listing being completed for a session+folder, once its first page arrived. */
const directoryStreams = new Map<string, string>()
/** Chunks that arrived before their StartDirectoryStream response: applied when the first page does. */
const pendingDirectoryChunks = new Map<string, GoIDEDirectoryStreamChunk>()

/** Test hook: a failed test must not leave an in-flight scan that blocks the next one. */
export function resetDirectoryScanState(): void {
  directoryScans.clear()
  directoryStreams.clear()
  pendingDirectoryChunks.clear()
  diskBatches.clear()
}

/** Lotti del watcher arrivati mentre il precedente è in corso, uniti in uno solo per sessione. */
const diskBatches = new Map<string, { waiting: GoIDEFilesChanged | null; done: Promise<void> }>()

function queueDiskBatch(sessionId: string, batch: GoIDEFilesChanged, apply: (batch: GoIDEFilesChanged) => Promise<void>): Promise<void> {
  const running = diskBatches.get(sessionId)
  if (running) {
    running.waiting = running.waiting ? mergeBatches(running.waiting, batch) : batch
    return running.done
  }
  const queue: { waiting: GoIDEFilesChanged | null; done: Promise<void> } = { waiting: batch, done: Promise.resolve() }
  diskBatches.set(sessionId, queue)
  queue.done = (async () => {
    try {
      while (queue.waiting) {
        const next = queue.waiting
        queue.waiting = null
        // oxlint-disable-next-line eslint/no-await-in-loop -- un lotto alla volta: risposte vecchie non coprono le nuove
        await apply(next)
      }
    } finally {
      diskBatches.delete(sessionId)
    }
  })()
  return queue.done
}

/** Prepara l'elenco file del progetto mostrato: il primo Ctrl+P non aspetta la scansione. */
async function warmQuickOpen(sessionId: string): Promise<void> {
  try {
    await quickOpenGoIDEFiles(sessionId, '', 1)
  } catch {
    // La ricerca vera ripete la scansione e mostra l'errore.
  }
}

/** Comandi go lanciabili direttamente da menu, CodeLens e gutter. */


const MAX_CONSOLE_BYTES = 4 * 1024 * 1024




/** L'errore di un avvio insieme a come riprovarlo: chi installa il tool mancante fa ripartire proprio quel Play. */
function failedRun(error: unknown, retry: () => Promise<void>): Pick<GoIDEState, 'error' | 'failedRun'> {
  const message = errorMessage(error)
  return { error: message, failedRun: { message, retry } }
}

function errorMessage(error: unknown): string {
  return error instanceof Error ? error.message : String(error)
}


/** Un'esecuzione di una configurazione salvata entra nella cronologia locale del progetto. */
function recordConfiguredRun(state: Pick<GoIDEState, 'configByRun' | 'sessions' | 'runConfigsBySession'>, execution: GoIDEExecution): void {
  const configId = state.configByRun[execution.id]
  if (!configId) return
  const session = state.sessions.find((item) => item.id === execution.sessionId)
  const config = state.runConfigsBySession[execution.sessionId]?.find((item) => item.id === configId)
  if (!session) return
  recordRunHistory(sessionStorageKey(session), {
    configId, configName: config?.name ?? configId, status: execution.status, exitCode: execution.exitCode ?? null,
    startedAt: execution.startedAt, durationMillis: execution.durationMillis, command: execution.command,
  })
}

/** Archivia statistiche e crash di una sessione `go test -fuzz` terminata, per il Fuzzing Studio. */
function recordFuzzRun(state: Pick<GoIDEState, 'sessions' | 'consoleByRun'>, execution: GoIDEExecution): void {
  if (execution.kind !== 'test' || !fuzzTargetOfCommand(execution.command)) return
  const session = state.sessions.find((item) => item.id === execution.sessionId)
  if (!session) return
  const output = (state.consoleByRun[execution.id] ?? []).map((chunk) => chunk.text).join('')
  const parsed = parseFuzzSession({ id: execution.id, command: execution.command, status: execution.status, startedAt: execution.startedAt, durationMillis: execution.durationMillis }, output)
  if (parsed) recordFuzzSession(sessionStorageKey(session), parsed)
}

function replaceExecution(executions: GoIDEExecution[], next: GoIDEExecution): GoIDEExecution[] {
  const known = executions.find((execution) => execution.id === next.id)
  if (!known) return [...executions, next]
  // A short run can end before the answer to its start arrives (over SSH it often does): that answer still
  // says "running" and must not bring the run back. A restart has a new id.
  if (next.status === 'running' && known.status !== 'running') return executions
  return executions.map((execution) => execution.id === next.id ? next : execution)
}

export function toEditorDocument(opened: GoIDEOpenDocument): GoIDEEditorDocument {
  return {
    ...opened,
    buffer: opened.content,
    savedContent: opened.content,
    dirty: false,
    saving: false,
    saveError: null,
    externalState: null,
  }
}

function appendConsole(chunks: GoIDEConsoleChunk[], next: GoIDEConsoleChunk): GoIDEConsoleChunk[] {
  const result = [...chunks, next]
  let bytes = result.reduce((total, chunk) => total + chunk.text.length, 0)
  while (bytes > MAX_CONSOLE_BYTES && result.length > 1) {
    bytes -= result[0].text.length
    result.shift()
  }
  return result
}

/** Massimo otto aggiornamenti della console al secondo: oltre non si legge e li paga l'editor. */
const CONSOLE_FLUSH_MS = 120

type ConsoleSetter = (partial: (state: { consoleByRun: Record<string, GoIDEConsoleChunk[]> }) => { consoleByRun: Record<string, GoIDEConsoleChunk[]> }) => void
let consoleBatcher: OutputBatcher<{ runId: string; chunk: GoIDEConsoleChunk }> | null = null

function consoleOutput(set: ConsoleSetter): OutputBatcher<{ runId: string; chunk: GoIDEConsoleChunk }> {
  consoleBatcher ??= createOutputBatcher((items) => set((state) => {
    const consoleByRun = { ...state.consoleByRun }
    for (const { runId, chunk } of items) consoleByRun[runId] = appendConsole(consoleByRun[runId] ?? [], chunk)
    return { consoleByRun }
  }), CONSOLE_FLUSH_MS)
  return consoleBatcher
}

function findSessionDocument(documents: GoIDEEditorDocument[], sessionId: string, path: string): GoIDEEditorDocument | undefined {
  return documents.find((item) => item.document.sessionId === sessionId && (item.document.relativePath === path || item.document.path === path))
}

function isExecution(value: unknown): value is GoIDEExecution {
  return !!value && typeof value === 'object' && typeof (value as GoIDEExecution).id === 'string'
}

let eventUnsubscribe: (() => void) | null = null

/**
 * Indica se questa finestra possiede la sessione. Con più finestre solo la proprietaria salva la
 * vista: una finestra che ha ceduto il progetto non deve cancellare i tab che l'altra ripristina.
 * Registrata dallo store delle finestre, così questo store non ne dipende.
 */
let ownsSession: (sessionId: string) => boolean = () => true

export function registerSessionOwnershipGuard(guard: (sessionId: string) => boolean): void {
  ownsSession = guard
}

/**
 * Estensioni della vista salvata: altri store (es. navigazione e bookmark) aggiungono i propri campi
 * senza che questo store li importi, così non nascono dipendenze circolari.
 */

const sessionViewExtensions: GoIDESessionViewExtension[] = []

export function registerSessionViewExtension(extension: GoIDESessionViewExtension): void {
  sessionViewExtensions.push(extension)
}

/** Lets the Hub offer "Continue coding" and the recent files list, which reopen folders of this computer. */
function rememberRecentFile(sessions: GoIDESession[], document: { sessionId: string; name: string; relativePath: string }) {
  if (isRemoteSessionId(document.sessionId)) return
  const project = sessions.find((session) => session.id === document.sessionId)?.project
  if (project) recordRecentFile({ name: document.name, relativePath: document.relativePath, projectName: project.name, projectRoot: project.rootPath })
}

export const useCodeStudioStore = create<GoIDEState>((set, get) => ({
  sessions: [],
  recentProjects: [],
  activeSessionId: null,
  studioWorkspaces: [],
  activeWorkspaceId: DEFAULT_STUDIO_WORKSPACE_ID,
  capabilities: null,
  loading: false,
  initialized: false,
  error: null,
  failedRun: null,
  layout: loadLayout(),
  directoryEntries: {},
  directoryLoading: {},
  directoryFailed: {},
  showIgnoredBySession: {},
  documents: [],
  activeDocumentBySession: {},
  pinnedDocuments: {},
  previewDocumentBySession: {},
  closedDocuments: {},
  splitBySession: {},
  toolchains: {},
  toolchainInstallations: {},
  executions: [],
  activeRunBySession: {},
  consoleByRun: {},
  quickOpen: { open: false, query: '', loading: false, results: [], request: 0 },
  revealLocation: null,
  htmlPreviewRequest: null,
  recoveredBySession: {},
  runConfigsBySession: {},
  configByRun: {},
  activeConfigBySession: {},
  restoredSessions: {},
  pathConflicts: {},

  initialize: async () => {
    if (get().initialized || get().loading) return
    set({ loading: true, error: null })
    startSharedEnvironmentSync()
    try {
      // Le cartelle sparite vanno rimosse prima di mostrare le sessioni, senza
      // perdere le altre e senza toccare i progetti recenti.
      const [capabilities, sessions, recentProjects, workspaces] = await Promise.all([
        getGoIDECapabilities(), pruneMissingGoIDESessions(), listRecentGoIDEProjects(), listGoIDEStudioWorkspaces(),
      ])
      if (!eventUnsubscribe) eventUnsubscribe = subscribeGoIDEEvents((event) => get().handleEvent(event))
      const visible = sessionsInWorkspace(sessions, workspaces.activeId)
      // Una finestra separata apre sempre il proprio progetto, anche se appartiene a un altro workspace.
      const pinned = codeStudioWindowContext().pinnedSessionId
      const activeSessionId = pinned
        ? sessions.some((session) => session.id === pinned) ? pinned : null
        : visible.some((session) => session.id === get().activeSessionId)
          ? get().activeSessionId
          : rememberedStudioSession(visible, workspaces.activeId)
      set({ capabilities, sessions, recentProjects, activeSessionId, studioWorkspaces: workspaces.workspaces, activeWorkspaceId: workspaces.activeId, initialized: true, loading: false })
      if (activeSessionId) await get().selectSession(activeSessionId)
    } catch (error) {
      set({ loading: false, initialized: true, error: errorMessage(error) })
    }
  },

  openProject: async (providedPath) => {
    set({ loading: true, error: null })
    try {
      const path = providedPath ?? await chooseGoIDEProjectFolder()
      if (!path) return set({ loading: false })
      const session = await openGoIDEProject(path)
      const recentProjects = await listRecentGoIDEProjects()
      set((state) => ({ sessions: replaceSession(state.sessions, session), recentProjects, activeSessionId: session.id, loading: false }))
      await get().selectSession(session.id)
    } catch (error) {
      set({ loading: false, error: errorMessage(error) })
    }
  },

  createProject: async (parentPath, name, modulePath, template) => {
    set({ loading: true, error: null })
    try {
      const { session, warning } = await createGoIDEProject({ parentPath, name, modulePath, template, confirmed: true })
      const recentProjects = await listRecentGoIDEProjects()
      set((state) => ({ sessions: replaceSession(state.sessions, session), recentProjects, activeSessionId: session.id, loading: false }))
      await get().selectSession(session.id)
      if (warning) set({ error: warning })
      return true
    } catch (error) {
      set({ loading: false, error: errorMessage(error) })
      return false
    }
  },

  openDemoProject: async () => {
    set({ loading: true, error: null })
    try {
      const { session, warning } = await openGoIDEDemoProject()
      const recentProjects = await listRecentGoIDEProjects()
      set((state) => ({ sessions: replaceSession(state.sessions, session), recentProjects, activeSessionId: session.id, loading: false }))
      await get().selectSession(session.id)
      if (warning) set({ error: warning })
      return true
    } catch (error) {
      set({ loading: false, error: errorMessage(error) })
      return false
    }
  },

  removeRecentProject: async (path) => {
    try {
      await removeRecentGoIDEProject(path)
      set((state) => ({ recentProjects: state.recentProjects.filter((project) => project.realPath !== path && project.rootPath !== path) }))
    } catch (error) {
      set({ error: errorMessage(error) })
    }
  },

  selectSession: async (activeSessionId) => {
    markStartup('startup:studio-session-requested')
    const switchStartedAt = typeof performance !== 'undefined' ? performance.now() : 0
    set({ activeSessionId, error: null })
    if (!codeStudioWindowContext().pinnedSessionId) {
      const session = get().sessions.find((item) => item.id === activeSessionId)
      if (session) safeSetItem(studioSessionMemoryKey(session.workspaceId || DEFAULT_STUDIO_WORKSPACE_ID), activeSessionId)
    }
    try {
      await Promise.all([
        // Condivisa con l'albero, che chiede la stessa cartella quando compare.
        get().loadDirectory('').then(() => markStartup('startup:studio-first-tree')),
        listGoIDERuns(activeSessionId).then((executions) => {
          const running = executions.find((execution) => execution.status === 'running')?.id ?? null
          set((state) => ({
            executions: [...state.executions.filter((execution) => execution.sessionId !== activeSessionId), ...executions],
            activeRunBySession: { ...state.activeRunBySession, [activeSessionId]: running ?? state.activeRunBySession[activeSessionId] ?? executions[executions.length - 1]?.id ?? null },
          }))
        }),
        get().restoreSessionView(activeSessionId),
      ])
      if (get().activeSessionId === activeSessionId) void warmQuickOpen(activeSessionId)
    } catch (error) {
      set({ error: errorMessage(error) })
    } finally {
      // Every switch is measured, not only the first session restore.
      if (typeof performance !== 'undefined') recordStudioSwitch(performance.now() - switchStartedAt)
    }
  },

  restoreSessionView: async (sessionId) => {
    if (get().restoredSessions[sessionId]) return
    set((state) => ({ restoredSessions: { ...state.restoredSessions, [sessionId]: true } }))
    try {
      const [view, recovered] = await Promise.all([
        getGoIDESessionView(sessionId), listGoIDERecoveredBuffers(sessionId),
        get().loadRunConfigurations(sessionId),
      ])
      if (view.activeConfigId) {
        set((state) => ({ activeConfigBySession: { ...state.activeConfigBySession, [sessionId]: view.activeConfigId ?? null } }))
      }
      set((state) => ({ recoveredBySession: { ...state.recoveredBySession, [sessionId]: recovered } }))
      restoreCarets(sessionId, view.cursors)
      // Capture the session explicitly: switching workspaces while IPC is pending
      // must never open the old session's paths in the newly selected project.
      const restoredDocuments = await Promise.all((view.openPaths ?? []).map(async (path) => {
        if (findSessionDocument(get().documents, sessionId, path)) return null
        try { return toEditorDocument(await openGoIDEDocument(sessionId, path)) }
        catch { return null } // A removed file does not prevent restoring other tabs.
      }))
      set((state) => ({ documents: [...state.documents, ...restoredDocuments.filter(
        (item): item is GoIDEEditorDocument => item !== null && !findSessionDocument(state.documents, sessionId, item.document.relativePath),
      )] }))
      const split = splitFromView(view.split, get().documents.filter((item) => item.document.sessionId === sessionId))
      if (split) set((state) => ({ splitBySession: { ...state.splitBySession, [sessionId]: split } }))
      if (view.activePath) {
        const restored = get().documents.find(
          (item) => item.document.sessionId === sessionId && item.document.relativePath === view.activePath,
        )
        if (restored) get().selectDocument(restored.document.id)
      }
      for (const extension of sessionViewExtensions) extension.restore(sessionId, view)
      if (view.showIgnoredEntries) {
        set((state) => ({ showIgnoredBySession: { ...state.showIgnoredBySession, [sessionId]: true } }))
      }
      markStartup('startup:studio-tabs-restored')
    } catch (error) {
      set((state) => ({ restoredSessions: { ...state.restoredSessions, [sessionId]: false } }))
      set({ error: errorMessage(error) })
    }
  },

  loadRunConfigurations: async (sessionId) => {
    try {
      const configs = await listGoIDERunConfigurations(sessionId)
      set((state) => ({
        runConfigsBySession: { ...state.runConfigsBySession, [sessionId]: configs },
        activeConfigBySession: {
          ...state.activeConfigBySession,
          [sessionId]: configs.some((config) => config.id === state.activeConfigBySession[sessionId])
            ? state.activeConfigBySession[sessionId]
            : configs[0]?.id ?? null,
        },
      }))
    } catch (error) {
      set({ error: errorMessage(error) })
    }
  },

  saveRunConfiguration: async (config) => {
    const sessionId = get().activeSessionId
    if (!sessionId) return null
    try {
      const saved = await saveGoIDERunConfiguration(sessionId, config)
      await get().loadRunConfigurations(sessionId)
      set((state) => ({ activeConfigBySession: { ...state.activeConfigBySession, [sessionId]: saved.id } }))
      return saved
    } catch (error) {
      set({ error: errorMessage(error) })
      return null
    }
  },

  duplicateRunConfiguration: async (configId) => {
    const sessionId = get().activeSessionId
    if (!sessionId) return
    try {
      const copied = await duplicateGoIDERunConfiguration(sessionId, configId)
      await get().loadRunConfigurations(sessionId)
      set((state) => ({ activeConfigBySession: { ...state.activeConfigBySession, [sessionId]: copied.id } }))
    } catch (error) {
      set({ error: errorMessage(error) })
    }
  },

  renameRunConfiguration: async (configId, name) => {
    const sessionId = get().activeSessionId
    if (!sessionId) return
    try {
      await renameGoIDERunConfiguration(sessionId, configId, name)
      await get().loadRunConfigurations(sessionId)
    } catch (error) {
      set({ error: errorMessage(error) })
    }
  },

  reorderRunConfigurations: async (configIds) => {
    const sessionId = get().activeSessionId
    if (!sessionId) return
    try {
      const ordered = await reorderGoIDERunConfigurations(sessionId, configIds)
      set((state) => ({ runConfigsBySession: { ...state.runConfigsBySession, [sessionId]: ordered } }))
    } catch (error) {
      set({ error: errorMessage(error) })
    }
  },

  deleteRunConfiguration: async (configId) => {
    const sessionId = get().activeSessionId
    if (!sessionId) return
    try {
      await deleteGoIDERunConfiguration(sessionId, configId)
      await get().loadRunConfigurations(sessionId)
    } catch (error) {
      set({ error: errorMessage(error) })
    }
  },

  selectRunConfiguration: (configId) => {
    const sessionId = get().activeSessionId
    if (!sessionId) return
    set((state) => ({ activeConfigBySession: { ...state.activeConfigBySession, [sessionId]: configId } }))
  },

  startConfiguredBuild: async (configId) => {
    const sessionId = get().activeSessionId
    if (!sessionId) return
    set({ error: null })
    try {
      await saveBeforeRemoteRun(sessionId)
      const execution = await startGoIDEConfiguredBuild(sessionId, configId)
      set((state) => ({
        executions: replaceExecution(state.executions, execution),
        activeRunBySession: { ...state.activeRunBySession, [sessionId]: execution.id },
      }))
    } catch (error) {
      set(failedRun(error, () => get().startConfiguredBuild(configId)))
    }
  },

  startConfiguredRun: async (configId, secrets) => {
    const sessionId = get().activeSessionId
    if (!sessionId) return
    set({ error: null })
    try {
      await saveBeforeRemoteRun(sessionId)
      const execution = await startGoIDEConfiguredRun(sessionId, configId, secrets)
      set((state) => ({
        executions: replaceExecution(state.executions, execution),
        activeRunBySession: { ...state.activeRunBySession, [sessionId]: execution.id },
        configByRun: { ...state.configByRun, [execution.id]: configId },
      }))
      // Already over: its end arrived before the configuration was known here, so it is recorded now.
      const stored = get().executions.find((item) => item.id === execution.id)
      if (stored && stored.status !== 'running') recordConfiguredRun(get(), stored)
    } catch (error) {
      set(failedRun(error, () => get().startConfiguredRun(configId, secrets)))
    }
  },

  checkPathConflicts: async (sessionId, relativePath) => {
    try {
      const others = await findGoIDESessionsForPath(sessionId, relativePath)
      const open = others.filter((other) => get().documents.some(
        (item) => item.document.sessionId === other.id && item.document.relativePath === relativePath,
      ))
      set((state) => {
        const next = { ...state.pathConflicts }
        if (open.length === 0) delete next[relativePath]
        else next[relativePath] = open.map((other) => other.project.name)
        return { pathConflicts: next }
      })
    } catch {
      // Il rilevamento conflitti è informativo: non deve bloccare l'apertura.
    }
  },

  persistSessionView: async (sessionId) => {
    if (!ownsSession(sessionId)) return
    const state = get()
    const documents = state.documents.filter((item) => item.document.sessionId === sessionId)
    const activeId = state.activeDocumentBySession[sessionId] ?? null
    const active = documents.find((item) => item.document.id === activeId)
    try {
      await saveGoIDESessionView(sessionId, {
        // I sorgenti SDK in sola lettura non fanno parte del progetto: non si ripristinano.
        openPaths: documents.filter((item) => !item.document.external).map((item) => item.document.relativePath),
        activePath: active && !active.document.external ? active.document.relativePath : '',
        activeConfigId: state.activeConfigBySession[sessionId] ?? '',
        structureOpen: state.layout.structureOpen,
        bottomOpen: state.layout.bottomOpen,
        terminalPanelOpen: false,
        showIgnoredEntries: !!state.showIgnoredBySession[sessionId],
        cursors: caretsFor(sessionId, documents.filter((item) => !item.document.external).map((item) => item.document.relativePath)),
        split: splitViewFor(state.splitBySession[sessionId], documents),
        ...Object.assign({}, ...sessionViewExtensions.map((extension) => extension.save(sessionId))),
      })
    } catch {
      // Il layout è una comodità: non deve mai far fallire un'azione dell'utente.
    }
  },

  recoverBuffer: async (sessionId, relativePath, options = {}) => {
    const recovered = (get().recoveredBySession[sessionId] ?? []).find((item) => item.relativePath === relativePath)
    if (!recovered) return
    // Il dialog di ripristino dopo crash ha già mostrato il conflitto: lì "Use Recovered" è la conferma.
    if (recovered.diskChanged && options.confirmConflict !== false) {
      const approved = await confirm({
        title: 'File changed on disk',
        message: `${relativePath} changed on disk after this buffer was saved.\n\nRestoring puts the recovered text in the editor as unsaved changes. The file on disk is not touched until you save.`,
        confirmLabel: 'Restore anyway',
      })
      if (!approved) return
    }
    const documentId = await get().openDocument(relativePath)
    if (documentId) get().updateDocument(documentId, recovered.content)
    await get().discardRecoveredBuffer(sessionId, relativePath)
  },

  discardRecoveredBuffer: async (sessionId, relativePath) => {
    cancelBufferRecovery(sessionId, relativePath)
    set((state) => ({
      recoveredBySession: {
        ...state.recoveredBySession,
        [sessionId]: (state.recoveredBySession[sessionId] ?? []).filter((item) => item.relativePath !== relativePath),
      },
    }))
  },

  setToolAuthorization: async (allowed) => {
    const sessionId = get().activeSessionId
    if (!sessionId) return
    set({ loading: true, error: null })
    try {
      const session = await setGoIDEToolAuthorization(sessionId, allowed)
      set((state) => ({ sessions: replaceSession(state.sessions, session), loading: false }))
    } catch (error) {
      set({ loading: false, error: errorMessage(error) })
    }
  },

  closeActiveSession: async (discardDocuments = false) => {
    const sessionId = get().activeSessionId
    if (!sessionId) return true
    const dirty = get().documents.filter((item) => item.document.sessionId === sessionId && item.dirty)
    if (dirty.length > 0 && !discardDocuments) return false
    try {
      if (await hasActiveGoIDERuns(sessionId)) {
        set({ error: 'Stop active runs before closing this project.' })
        return false
      }
      await closeGoIDESession(sessionId)
      useWorkspaceHistory.getState().clear(sessionId)
      // La diagnostica (LSP, lint, build) della sessione chiusa non deve riaffiorare alla riapertura.
      useCodeStudioLspStore.getState().clearSession(sessionId)
      set((state) => {
        const sessions = state.sessions.filter((session) => session.id !== sessionId)
        return {
          sessions,
          documents: state.documents.filter((item) => item.document.sessionId !== sessionId),
          activeSessionId: sessionsInWorkspace(sessions, state.activeWorkspaceId)[0]?.id ?? null,
        }
      })
      return true
    } catch (error) {
      set({ error: errorMessage(error) })
      return false
    }
  },

  loadDirectory: async (relativePath = '', options = {}) => {
    const sessionId = get().activeSessionId
    if (!sessionId) return
    const key = `${sessionId}:${relativePath}`
    const running = directoryScans.get(key)
    if (running && !options.force) return running.promise
    const generation = ++directoryScanGeneration
    const promise = (async () => {
      set((state) => ({ directoryLoading: { ...state.directoryLoading, [key]: true }, directoryFailed: { ...state.directoryFailed, [key]: false } }))
      try {
        const includeIgnored = get().showIgnoredBySession[sessionId] ?? false
        let entries = [] as GoIDEFileEntry[]
        let done = true
        try {
          // First page now, the complete listing as a `directory.entries` event (Yazi's model:
          // show what is ready, finish the scan in the background). Older runtimes fall back below.
          const start = await startGoIDEDirectoryStream(sessionId, relativePath, includeIgnored)
          entries = start.entries
          done = start.done
          if (!start.done) {
            directoryStreams.set(key, start.streamId)
            const pending = pendingDirectoryChunks.get(start.streamId)
            if (pending) {
              pendingDirectoryChunks.delete(start.streamId)
              directoryStreams.delete(key)
              entries = pending.entries
              done = true
            }
          }
        } catch {
          entries = await listGoIDEDirectory(sessionId, relativePath, includeIgnored)
        }
        // A newer scan (refresh, ignored toggle) started meanwhile: this answer is obsolete.
        if (directoryScans.get(key)?.generation !== generation) return
        set((state) => ({
          directoryEntries: { ...state.directoryEntries, [sessionId]: { ...(state.directoryEntries[sessionId] ?? {}), [relativePath]: entries } },
          directoryLoading: { ...state.directoryLoading, [key]: !done },
        }))
      } catch (error) {
        if (directoryScans.get(key)?.generation !== generation) return
        set((state) => ({ error: errorMessage(error), directoryLoading: { ...state.directoryLoading, [key]: false }, directoryFailed: { ...state.directoryFailed, [key]: true } }))
      } finally {
        if (directoryScans.get(key)?.generation === generation) directoryScans.delete(key)
        if (directoryScans.size === 0) pendingDirectoryChunks.clear() // resti di letture superate
      }
    })()
    directoryScans.set(key, { generation, promise })
    return promise
  },

  toggleShowIgnored: async () => {
    const sessionId = get().activeSessionId
    if (!sessionId) return
    set((state) => ({
      showIgnoredBySession: { ...state.showIgnoredBySession, [sessionId]: !(state.showIgnoredBySession[sessionId] ?? false) },
      directoryEntries: { ...state.directoryEntries, [sessionId]: {} },
    }))
    await get().loadDirectory('', { force: true })
  },

  openDocument: async (path, options = {}) => {
    const sessionId = get().activeSessionId
    if (!sessionId) return null
    if (/\.pdf$/i.test(path)) {
      try {
        const [{ ReadProjectPDF }, { base64ToBytes }, { useAppStore }] = await Promise.all([
          import('../../bindings/github.com/Andrea-Cavallo/adOmnia/goide'), import('@/lib/pdf/pdfProjects'), import('@/stores/app'),
        ])
        const bytes = base64ToBytes(await ReadProjectPDF(sessionId, path))
        useAppStore.getState().queueFileImport({ kind: 'pdf', name: path.split(/[\\/]/).pop() ?? path, bytes })
        useAppStore.getState().setActiveRail('pdfeditor')
      } catch (error) { set({ error: errorMessage(error) }) }
      return null
    }
    const previousPreview = get().previewDocumentBySession[sessionId] ?? null
    const setPreview = (documentId: string | null) => set((state) => ({ previewDocumentBySession: { ...state.previewDocumentBySession, [sessionId]: documentId } }))
    const activate = (documentId: string, created: boolean) => {
      set((state) => ({ activeDocumentBySession: { ...state.activeDocumentBySession, [sessionId]: documentId } }))
      if (!options.preview) {
        // Aperto in modo permanente (doppio clic, navigazione, ricerca): l'anteprima diventa una tab normale.
        if (previousPreview === documentId) setPreview(null)
        return
      }
      if (!created) return
      setPreview(documentId)
      const old = previousPreview ? get().documents.find((item) => item.document.id === previousPreview) : undefined
      if (old && !old.dirty && !get().pinnedDocuments[old.document.id]) void get().closeDocument(old.document.id)
    }
    const existing = findSessionDocument(get().documents, sessionId, path)
    if (existing) {
      rememberRecentFile(get().sessions, existing.document)
      activate(existing.document.id, false)
      return existing.document.id
    }
    set({ loading: true, error: null })
    try {
      const opened = await openGoIDEDocument(sessionId, path)
      // Percorsi diversi (relativo, "./", assoluto) possono indicare lo stesso file: l'id stabile lo deduplica.
      if (get().documents.some((item) => item.document.id === opened.document.id)) {
        set({ loading: false })
        activate(opened.document.id, false)
        return opened.document.id
      }
      set((state) => ({ documents: [...state.documents, toEditorDocument(opened)], loading: false }))
      rememberRecentFile(get().sessions, opened.document)
      activate(opened.document.id, true)
      void get().checkPathConflicts(sessionId, opened.document.relativePath)
      void get().persistSessionView(sessionId)
      return opened.document.id
    } catch (error) {
      set({ loading: false, error: errorMessage(error) })
      return null
    }
  },

  openLocation: async (path, line, column = 1) => {
    const documentId = await get().openDocument(path)
    if (documentId) set({ revealLocation: { documentId, line: Math.max(1, line), column: Math.max(1, column) } })
  },

  openExternalLocation: async (path, line, column = 1) => {
    const sessionId = get().activeSessionId
    if (!sessionId) return
    set({ error: null })
    try {
      const existing = findSessionDocument(get().documents, sessionId, path)
      const documentId = existing?.document.id ?? await (async () => {
        const opened = await openExternalDocument(sessionId, path)
        if (!get().documents.some((item) => item.document.id === opened.document.id)) {
          set((state) => ({ documents: [...state.documents, toEditorDocument(opened)] }))
        }
        return opened.document.id
      })()
      set((state) => ({
        activeDocumentBySession: { ...state.activeDocumentBySession, [sessionId]: documentId },
        revealLocation: { documentId, line: Math.max(1, line), column: Math.max(1, column) },
      }))
    } catch (error) {
      set({ error: errorMessage(error) })
    }
  },

  // Carica un documento senza renderlo attivo: serve ad applicare modifiche su più file.
  ensureDocumentLoaded: async (relativePath) => {
    const sessionId = get().activeSessionId
    if (!sessionId) return null
    const existing = findSessionDocument(get().documents, sessionId, relativePath)
    if (existing) return existing
    const opened = await openGoIDEDocument(sessionId, relativePath)
    const loaded = get().documents.find((item) => item.document.id === opened.document.id)
    if (loaded) return loaded
    const document = toEditorDocument(opened)
    set((state) => ({ documents: [...state.documents, document] }))
    return document
  },

  selectDocument: (documentId) => {
    const document = get().documents.find((item) => item.document.id === documentId)
    if (!document) return
    if (!document.generated) rememberRecentFile(get().sessions, document.document)
    set((state) => ({ activeDocumentBySession: { ...state.activeDocumentBySession, [document.document.sessionId]: documentId } }))
  },

  updateDocument: (documentId, buffer) => {
    const current = get().documents.find((item) => item.document.id === documentId)
    if (current) {
      const dirty = buffer !== current.savedContent
      if (dirty) {
        scheduleBufferRecovery(current.document.sessionId, current.document.relativePath, buffer, current.diskToken)
        scheduleAutoSave()
      } else cancelBufferRecovery(current.document.sessionId, current.document.relativePath)
    }
    set((state) => {
      const sessionId = current?.document.sessionId
      // Modificare l'anteprima la rende una tab permanente.
      const promote = sessionId && state.previewDocumentBySession[sessionId] === documentId && current && buffer !== current.savedContent
      return {
        documents: state.documents.map((item) => item.document.id === documentId
          ? { ...item, buffer, dirty: buffer !== item.savedContent, saveError: null }
          : item),
        ...(promote ? { previewDocumentBySession: { ...state.previewDocumentBySession, [sessionId]: null } } : {}),
      }
    })
  },

  markDocumentDirty: (documentId) => {
    set((state) => {
      const item = state.documents.find((entry) => entry.document.id === documentId)
      if (!item || item.dirty) return state
      const sessionId = item.document.sessionId
      // Modificare l'anteprima la rende una tab permanente.
      const promote = state.previewDocumentBySession[sessionId] === documentId
      return {
        documents: state.documents.map((entry) => entry.document.id === documentId
          ? { ...entry, dirty: true, saveError: null }
          : entry),
        ...(promote ? { previewDocumentBySession: { ...state.previewDocumentBySession, [sessionId]: null } } : {}),
      }
    })
  },

  saveDocument: async (providedId, force = false) => {
    const sessionId = get().activeSessionId
    const documentId = providedId ?? (sessionId ? get().activeDocumentBySession[sessionId] : null)
    if (!documentId) return true
    // Applica l'eventuale snapshot in coda: il buffer dello store è un cache del modello Monaco.
    flushBufferSync(documentId)
    const current = get().documents.find((item) => item.document.id === documentId)
    if (!current) return true
    if (current.saving) return false
    if (!current.dirty) return true
    if (current.unconfirmedSave !== undefined) {
      try {
        const settled = await checkOnDisk(current.document.sessionId, current.document.id)
        // Already on disk, or a conflict to resolve first: nothing to send now.
        if (!settled?.dirty) return true
        if (settled.externalState) return false
      } catch (error) {
        set({ error: errorMessage(error) })
        return false
      }
      return get().saveDocument(current.document.id, force)
    }
    // go.mod: un replace locale spegne quello "vero" dello stesso modulo, toglierlo lo riattiva.
    const buffer = isGoModPath(current.document.relativePath) ? syncLocalReplaces(current.buffer) : current.buffer
    set((state) => ({ documents: state.documents.map((item) => item.document.id === current.document.id ? { ...item, saving: true, saveError: null } : item) }))
    try {
      const saved = await saveGoIDEDocument(current.document.sessionId, current.document.id, buffer, current.diskToken, force)
      cancelBufferRecovery(current.document.sessionId, current.document.relativePath)
      set((state) => ({ documents: state.documents.map((item) => {
        if (item.document.id !== current.document.id) return item
        const next = toEditorDocument(saved)
        // Saving acknowledges file bytes; the editor language may have changed while it was pending.
        next.document = { ...next.document, language: item.document.language }
        // The disk acknowledges the submitted snapshot, not subsequent typing.
        if (item.buffer !== current.buffer) return { ...next, buffer: item.buffer, dirty: item.buffer !== next.savedContent }
        return next
      }) }))
      const latest = get().documents.find((item) => item.document.id === current.document.id)
      if (latest?.dirty) scheduleBufferRecovery(latest.document.sessionId, latest.document.relativePath, latest.buffer, latest.diskToken)
      void get().persistSessionView(current.document.sessionId)
      return true
    } catch (error) {
      const message = errorMessage(error)
      set((state) => ({
        error: message,
        documents: state.documents.map((item) => item.document.id === current.document.id ? { ...item, saving: false, saveError: message, unconfirmedSave: buffer } : item),
      }))
      try {
        const settled = await checkOnDisk(current.document.sessionId, current.document.id, true)
        if (!settled || settled.saveError || settled.externalState) return false
        // The answer was lost but the text is on disk.
        if (!settled.dirty) cancelBufferRecovery(current.document.sessionId, current.document.relativePath)
        set({ error: null })
        return true
      } catch {
        // The disk cannot be read now (connection lost): settled by the next check.
        set((state) => ({ documents: state.documents.map((item) => item.document.id === current.document.id ? { ...item, saveError: SAVE_UNCONFIRMED } : item) }))
        return false
      }
    }
  },

  saveAllDocuments: async (sessionId) => {
    const dirtyIds = get().documents.filter((item) => item.document.sessionId === sessionId && item.dirty).map((item) => item.document.id)
    for (const documentId of dirtyIds) {
      // oxlint-disable-next-line eslint/no-await-in-loop -- saves run one by one and stop at the first failure
      if (!await get().saveDocument(documentId)) return false
    }
    return true
  },

  checkActiveDocument: async () => {
    const sessionId = get().activeSessionId
    const documentId = sessionId ? get().activeDocumentBySession[sessionId] : null
    const current = get().documents.find((item) => item.document.id === documentId)
    if (!current || current.generated) return
    try {
      const externalState = await checkGoIDEDocument(current.document.sessionId, current.document.id, current.diskToken)
      if (externalState.changed) {
        set((state) => ({ documents: state.documents.map((item) => item.document.id === current.document.id ? { ...item, externalState } : item) }))
      }
    } catch (error) {
      set({ error: errorMessage(error) })
    }
  },

  reloadDocumentFromDisk: async (relativePath) => {
    const sessionId = get().activeSessionId
    if (!sessionId) return
    const current = findSessionDocument(get().documents, sessionId, relativePath)
    // Il file non è ancora in un tab: OpenDocument è già una lettura dal disco.
    if (!current) {
      await get().openDocument(relativePath)
      return
    }
    if (current.dirty) {
      const approved = await confirm({
        title: 'Reload from disk?',
        message: `${current.document.relativePath} has unsaved editor changes. Reloading replaces them with the version currently on disk.`,
        details: [{ label: 'File', value: current.document.relativePath, mono: true }],
        confirmLabel: 'Reload and discard my changes',
        variant: 'danger',
      })
      if (!approved) return
    }
    try {
      // Un token volutamente nuovo impone una lettura completa: CheckDocument restituisce anche il contenuto.
      const externalState = await checkGoIDEDocument(sessionId, current.document.id, `force-reload:${Date.now()}`)
      if (!externalState.changed || externalState.content === undefined) {
        set({ error: `Could not reload ${current.document.relativePath} from disk.` })
        return
      }
      set((state) => ({ documents: state.documents.map((item) => item.document.id === current.document.id ? { ...item, externalState } : item) }))
      get().resolveExternalChange(current.document.id, 'reload')
    } catch (error) {
      set({ error: errorMessage(error) })
    }
  },

  refreshProject: async (relativePath = '') => {
    const sessionId = get().activeSessionId
    if (!sessionId) return
    const prefix = relativePath ? `${relativePath}/` : ''
    const documents = get().documents.filter((item) =>
      item.document.sessionId === sessionId && !item.document.external &&
      (!relativePath || item.document.relativePath === relativePath || item.document.relativePath.startsWith(prefix)),
    )
    // I tab puliti adottano il disco; quelli modificati ricevono Reload / Keep / Compare.
    await refreshFromDisk(sessionId, documents.map((item) => item.document.id))
    const cachedDirectories = Object.keys(get().directoryEntries[sessionId] ?? {})
    const directories = new Set([relativePath, ...cachedDirectories.filter((directory) =>
      !relativePath || directory === relativePath || directory.startsWith(prefix),
    )])
    await Promise.all([...directories].map((directory) => get().loadDirectory(directory, { force: true })))
  },

  refreshModuleFiles: async (sessionId) => {
    const moduleFiles = get().documents.filter((item) => item.document.sessionId === sessionId && !item.document.external && isModuleFile(item.document.relativePath))
    await refreshFromDisk(sessionId, moduleFiles.map((item) => item.document.id))
  },

  handleFilesChanged: (sessionId, incoming) => queueDiskBatch(sessionId, incoming, async (batch) => {
    const open = get().documents.filter((item) => item.document.sessionId === sessionId && !item.document.external && !item.document.readOnly)
    const affected = documentsToCheck(open.map((item) => ({ id: item.document.id, relativePath: item.document.relativePath, dirty: item.dirty })), batch)
    const deleted = affected.filter((item) => wasDeleted(item.relativePath, batch))
    for (const item of deleted) {
      if (item.dirty) set({ error: `${item.relativePath} was deleted on disk. Your unsaved changes are still in the editor.` })
      // oxlint-disable-next-line eslint/no-await-in-loop -- closes mutate the shared document list, keep them ordered
      else await get().closeDocument(item.id).catch((error: unknown) => set({ error: errorMessage(error) }))
    }
    await refreshFromDisk(sessionId, affected.filter((item) => !deleted.includes(item)).map((item) => item.id))
    const cached = get().directoryEntries[sessionId] ?? {}
    const kept = forgetReplacedDirectories(cached, batch)
    if (kept !== cached) set((state) => ({ directoryEntries: { ...state.directoryEntries, [sessionId]: kept } }))
    // Una cartella illeggibile che è cambiata su disco merita un altro tentativo.
    const retry = batch.changes.map((change) => `${sessionId}:${change.relativePath}`).filter((key) => get().directoryFailed[key])
    if (retry.length > 0) set((state) => ({ directoryFailed: { ...state.directoryFailed, ...Object.fromEntries(retry.map((key) => [key, false])) } }))
    const includeIgnored = get().showIgnoredBySession[sessionId] ?? false
    await Promise.all(directoriesToRefresh(Object.keys(kept), batch).map(async (directory) => {
      try {
        const entries = await listGoIDEDirectory(sessionId, directory, includeIgnored)
        if ((get().showIgnoredBySession[sessionId] ?? false) !== includeIgnored) return // l'elenco è già ripartito da zero
        set((state) => ({ directoryEntries: { ...state.directoryEntries, [sessionId]: { ...(state.directoryEntries[sessionId] ?? {}), [directory]: entries } } }))
      } catch {
        // Una cartella eliminata sparisce con il ricaricamento del genitore.
      }
    }))
  }),

  resolveExternalChange: (documentId, action) => set((state) => ({
    documents: state.documents.map((item) => {
      if (item.document.id !== documentId || !item.externalState) return item
      if (action === 'reload') {
        const content = item.externalState.content ?? ''
        return { ...item, content, buffer: content, savedContent: content, dirty: false, diskToken: item.externalState.diskToken, externalState: null, saveError: null }
      }
      return { ...item, diskToken: item.externalState.diskToken, externalState: null }
    }),
  })),

  closeDocument: async (documentId) => {
    const current = get().documents.find((item) => item.document.id === documentId)
    if (!current) return
    if (!current.generated) await closeGoIDEDocument(current.document.sessionId, current.document.id)
    const sessionId = current.document.sessionId
    cancelBufferRecovery(current.document.sessionId, current.document.relativePath)
    set((state) => {
      const documents = state.documents.filter((item) => item.document.id !== documentId)
      const sessionDocuments = documents.filter((item) => item.document.sessionId === sessionId)
      const wasActive = state.activeDocumentBySession[sessionId] === documentId
      const replacement = wasActive ? sessionDocuments[sessionDocuments.length - 1]?.document.id ?? null : state.activeDocumentBySession[sessionId] ?? null
      const closed: ClosedDocument = { path: current.document.external ? current.document.path : current.document.relativePath, external: !!current.document.external }
      const history = current.generated ? state.closedDocuments[sessionId] ?? [] : [closed, ...(state.closedDocuments[sessionId] ?? []).filter((item) => item.path !== closed.path)].slice(0, MAX_CLOSED_HISTORY)
      const { [documentId]: _pinned, ...pinnedDocuments } = state.pinnedDocuments
      const split = state.splitBySession[sessionId]
      return {
        documents,
        pinnedDocuments,
        activeDocumentBySession: { ...state.activeDocumentBySession, [sessionId]: replacement },
        closedDocuments: { ...state.closedDocuments, [sessionId]: history },
        splitBySession: { ...state.splitBySession, [sessionId]: removeFromSplit(split, documentId) },
      }
    })
    void get().persistSessionView(current.document.sessionId)
  },

  togglePinned: (documentId) => set((state) => {
    // Una tab pinnata non è mai un'anteprima.
    const previews = Object.fromEntries(Object.entries(state.previewDocumentBySession).map(([session, id]) => [session, id === documentId ? null : id]))
    return { pinnedDocuments: { ...state.pinnedDocuments, [documentId]: !state.pinnedDocuments[documentId] }, previewDocumentBySession: previews }
  }),

  reopenClosedDocument: async () => {
    const sessionId = get().activeSessionId
    if (!sessionId) return
    const [last, ...rest] = get().closedDocuments[sessionId] ?? []
    if (!last) return
    set((state) => ({ closedDocuments: { ...state.closedDocuments, [sessionId]: rest } }))
    if (last.external) await get().openExternalLocation(last.path, 1, 1)
    else await get().openDocument(last.path)
  },

  setSplit: (orientation) => {
    const sessionId = get().activeSessionId
    if (!sessionId) return
    const documentId = get().activeDocumentBySession[sessionId]
    set((state) => {
      const current = state.splitBySession[sessionId]
      if (!orientation || !documentId) return { splitBySession: { ...state.splitBySession, [sessionId]: null } }
      // Cambiare orientamento conserva il gruppo di tab dello split.
      const split = current ? { ...current, orientation } : { orientation, documentId, tabs: [documentId] }
      return { splitBySession: { ...state.splitBySession, [sessionId]: split } }
    })
  },

  closeSplitTab: (documentId) => {
    const sessionId = get().activeSessionId
    if (!sessionId) return
    set((state) => ({ splitBySession: { ...state.splitBySession, [sessionId]: removeFromSplit(state.splitBySession[sessionId], documentId) } }))
  },

  setSplitDocument: (documentId) => {
    const sessionId = get().activeSessionId
    const split = sessionId ? get().splitBySession[sessionId] : null
    if (!sessionId || !split) return
    const tabs = split.tabs.includes(documentId) ? split.tabs : [...split.tabs, documentId]
    set((state) => ({ splitBySession: { ...state.splitBySession, [sessionId]: { ...split, documentId, tabs } } }))
  },

  setQuickOpen: (open) => set((state) => ({ quickOpen: { ...state.quickOpen, open, query: open ? state.quickOpen.query : '', results: open ? state.quickOpen.results : [] } })),

  searchQuickOpen: async (query) => {
    const sessionId = get().activeSessionId
    if (!sessionId) return
    const request = get().quickOpen.request + 1
    set((state) => ({ quickOpen: { ...state.quickOpen, query, loading: true, request } }))
    // Un progetto cambiato o chiuso nel frattempo non riceve i file del precedente.
    const current = () => get().quickOpen.request === request && get().activeSessionId === sessionId
    try {
      const results = await quickOpenGoIDEFiles(sessionId, query, 100)
      if (current()) set((state) => ({ quickOpen: { ...state.quickOpen, loading: false, results } }))
    } catch (error) {
      if (current()) set((state) => ({ error: errorMessage(error), quickOpen: { ...state.quickOpen, loading: false } }))
    }
  },

  detectToolchain: async () => {
    const sessionId = get().activeSessionId
    // Remote SSH: la rileva useRemoteToolsStore.detect; il risultato arriva con l'evento toolchain.detected.
    if (!sessionId || isRemoteSessionId(sessionId)) return
    set({ loading: true, error: null })
    try {
      const info = await detectGoIDEToolchain(sessionId)
      set((state) => ({ toolchains: { ...state.toolchains, [sessionId]: info }, loading: false, error: info.available ? null : info.error ?? 'Go toolchain is unavailable.' }))
    } catch (error) {
      set({ loading: false, error: errorMessage(error) })
    }
  },

  configureToolchain: async (goBinary, environment) => {
    const sessionId = get().activeSessionId
    if (!sessionId) return false
    set({ loading: true, error: null })
    try {
      await configureGoIDEToolchain(sessionId, { goBinary, environment })
      const info = await detectGoIDEToolchain(sessionId)
      set((state) => ({ toolchains: { ...state.toolchains, [sessionId]: info }, loading: false }))
      return info.available
    } catch (error) {
      set({ loading: false, error: errorMessage(error) })
      return false
    }
  },

  startRun: async (kind, partial = {}) => {
    const sessionId = get().activeSessionId
    if (!sessionId) return
    set({ error: null })
    try {
      await saveBeforeRemoteRun(sessionId)
      const execution = await startGoIDERun({
        language: partial.language,
        sessionId,
        kind,
        target: partial.target ?? '.',
        workingDirectory: partial.workingDirectory ?? '',
        goArguments: partial.goArguments ?? [],
        programArguments: partial.programArguments ?? [],
        buildTags: partial.buildTags ?? [],
        environment: partial.environment ?? {},
        docker: partial.docker ?? {},
        secrets: partial.secrets ?? [],
        languageOptions: partial.languageOptions,
      })
      set((state) => ({
        executions: replaceExecution(state.executions, execution),
        activeRunBySession: { ...state.activeRunBySession, [sessionId]: execution.id },
        layout: { ...state.layout, bottomOpen: true },
        consoleByRun: withConsoleHeader(state.consoleByRun, execution),
      }))
    } catch (error) {
      set(failedRun(error, () => get().startRun(kind, partial)))
    }
  },

  stopRun: async (providedId) => {
    const sessionId = get().activeSessionId
    const runId = providedId ?? (sessionId ? get().activeRunBySession[sessionId] : null)
    if (!runId) return
    try { await stopGoIDERun(runId) } catch (error) { set({ error: errorMessage(error) }) }
  },

  closeRun: async (runId) => {
    try {
      await forgetGoIDERun(runId)
    } catch (error) {
      set({ error: errorMessage(error) })
      return
    }
    set((state) => {
      const closed = state.executions.find((execution) => execution.id === runId)
      const executions = state.executions.filter((execution) => execution.id !== runId)
      const { [runId]: _console, ...consoleByRun } = state.consoleByRun
      if (!closed) return { executions, consoleByRun }
      const remaining = executions.filter((execution) => execution.sessionId === closed.sessionId)
      const active = state.activeRunBySession[closed.sessionId]
      return {
        executions,
        consoleByRun,
        activeRunBySession: active === runId ? { ...state.activeRunBySession, [closed.sessionId]: remaining[remaining.length - 1]?.id ?? null } : state.activeRunBySession,
      }
    })
  },

  restartRun: async (providedId) => {
    const sessionId = get().activeSessionId
    const runId = providedId ?? (sessionId ? get().activeRunBySession[sessionId] : null)
    if (!runId || !sessionId) return
    try {
      await saveBeforeRemoteRun(sessionId)
      const execution = await restartGoIDERun(runId)
      set((state) => ({
        executions: replaceExecution(state.executions, execution),
        activeRunBySession: { ...state.activeRunBySession, [sessionId]: execution.id },
        // Il riavvio resta della stessa configurazione.
        configByRun: state.configByRun[runId] ? { ...state.configByRun, [execution.id]: state.configByRun[runId] } : state.configByRun,
      }))
    } catch (error) {
      set(failedRun(error, () => get().restartRun(runId)))
    }
  },

  sendRunInput: async (runId, text) => {
    try {
      await writeGoIDERunInput(runId, text)
      return true
    } catch (error) {
      set({ error: errorMessage(error) })
      return false
    }
  },

  hasActiveRuns: async (sessionId) => hasActiveGoIDERuns(sessionId),

  handleEvent: (event) => {
    // Moduli o go.work cambiati (es. Go Workspace): la sessione arriva già aggiornata dal backend.
    if (event.type === 'session.updated' && event.payload && typeof event.payload === 'object' && 'project' in event.payload) {
      set((state) => ({ sessions: replaceSession(state.sessions, event.payload as GoIDESession) }))
      return
    }
    // go env finisce in background dopo il rilevamento veloce: aggiorna i valori senza toccare loading.
    if (event.type === 'toolchain.detected' && event.sessionId && event.payload && typeof event.payload === 'object' && 'available' in event.payload) {
      const info = event.payload as GoIDEToolchainInfo
      set((state) => ({ toolchains: { ...state.toolchains, [event.sessionId!]: info } }))
      return
    }
    if (event.type === 'toolchain.install.progress') {
      const installation = event.payload as GoIDEToolchainInstallation | undefined
      if (!installation?.id || installation.sessionId !== event.sessionId) return
      set((state) => ({ toolchainInstallations: { ...state.toolchainInstallations, [installation.id]: installation } }))
      if (installation.status === 'installed' && installation.sessionId === get().activeSessionId) void get().detectToolchain()
      return
    }
    if (event.type === 'run.output') {
      const payload = event.payload as { runId?: string; stream?: string; text?: string } | undefined
      const runId = payload?.runId ?? event.resourceId
      if (!runId || !event.sessionId || !payload?.text) return
      const known = get().executions.some((execution) => execution.id === runId && execution.sessionId === event.sessionId)
      if (!known) return
      const stream = payload.stream === 'stderr' ? 'stderr' : 'stdout'
      consoleOutput(set).add({ runId, chunk: { sequence: event.sequence, stream, text: payload.text } })
      return
    }
    if (event.type === 'files.changed' && event.sessionId) {
      logDiskChanges(event.sessionId, event.payload as GoIDEFilesChanged)
      void get().handleFilesChanged(event.sessionId, event.payload as GoIDEFilesChanged)
      return
    }
    if (event.type === 'directory.entries' && event.sessionId) {
      const chunk = event.payload as GoIDEDirectoryStreamChunk | undefined
      if (!chunk?.streamId) return
      const key = `${event.sessionId}:${chunk.relativePath}`
      if (directoryStreams.get(key) !== chunk.streamId) {
        // The event can overtake the response of StartDirectoryStream: keep it until the first
        // page registers the stream (and ignore it when a newer scan replaced that stream).
        if (directoryScans.has(key)) pendingDirectoryChunks.set(chunk.streamId, chunk)
        return
      }
      directoryStreams.delete(key)
      set((state) => ({
        directoryEntries: { ...state.directoryEntries, [event.sessionId!]: { ...(state.directoryEntries[event.sessionId!] ?? {}), [chunk.relativePath]: chunk.entries } },
        directoryLoading: { ...state.directoryLoading, [key]: false },
      }))
      return
    }
    if ((event.type === 'run.started' || event.type === 'run.finished') && isExecution(event.payload)) {
      const execution = event.payload
      consoleOutput(set).flush() // l'esito in fondo alla console deve seguire l'ultimo output
      // Ogni esecuzione (anche Go Tools e dipendenze) mostra il comando in testa e l'esito in fondo.
      set((state) => ({
        executions: replaceExecution(state.executions, execution),
        // Solo l'avvio sposta il focus: la fine di una docker build arriva dopo l'avvio del suo container.
        activeRunBySession: event.type === 'run.started' || !state.activeRunBySession[execution.sessionId] ? { ...state.activeRunBySession, [execution.sessionId]: execution.id } : state.activeRunBySession,
        consoleByRun: event.type === 'run.started' ? withConsoleHeader(state.consoleByRun, execution) : withConsoleFooter(state.consoleByRun, execution, event.sequence),
      }))
      if (event.type === 'run.finished' && MODULE_CHANGING_KINDS.has(execution.kind)) void get().refreshModuleFiles(execution.sessionId)
      if (event.type === 'run.finished') {
        recordConfiguredRun(get(), execution)
        recordFuzzRun(get(), execution)
        if (execution.status === 'exited' && !execution.error && !execution.exitCode) studioToast(`Finished: ${execution.command}`)
      }
      if (event.type === 'run.started') studioToast(`Started: ${execution.command}`, 'info')
    }
  },

  clearRevealLocation: () => set({ revealLocation: null }),

  requestHtmlPreview: (mode) => set((state) => ({ htmlPreviewRequest: { token: (state.htmlPreviewRequest?.token ?? 0) + 1, mode } })),

  updateLayout: (patch) => set((state) => {
    const layout = { ...state.layout, ...patch }
    safeSetItem(LAYOUT_KEY, JSON.stringify(layout))
    return { layout }
  }),

  toggleEditorMaximized: () => {
    const { layout, updateLayout } = get()
    const open = { projectOpen: layout.projectOpen, structureOpen: layout.structureOpen, bottomOpen: layout.bottomOpen }
    if (open.projectOpen || open.structureOpen || open.bottomOpen) {
      toolWindowsBeforeMaximize = open
      return updateLayout({ projectOpen: false, structureOpen: false, bottomOpen: false })
    }
    // Nessun pannello aperto: torna alla disposizione precedente, o a quella di default.
    updateLayout(toolWindowsBeforeMaximize ?? { projectOpen: true, structureOpen: true, bottomOpen: true })
    toolWindowsBeforeMaximize = null
  },

  clearError: () => set({ error: null, failedRun: null }),
}))

/**
 * Remote SSH: the server builds what is on its own disk, so unsaved edits are saved before a run or a test.
 * A refused save (conflict, connection lost) throws: the task must not start on the old text.
 */
export async function saveBeforeRemoteRun(sessionId: string): Promise<void> {
  if (!isRemoteSessionId(sessionId) || await useCodeStudioStore.getState().saveAllDocuments(sessionId)) return
  const { documents, error } = useCodeStudioStore.getState()
  const failed = documents.find((item) => item.document.sessionId === sessionId && item.dirty)
  throw new Error(`Not started: ${failed?.document.relativePath ?? 'a file'} could not be saved on the server.${error ? ` ${error}` : ''}`)
}

// ponytail: in memoria, non persistito; dopo un riavvio "ripristina" riapre tutti i pannelli.
let toolWindowsBeforeMaximize: Pick<GoIDELayout, 'projectOpen' | 'structureOpen' | 'bottomOpen'> | null = null

/** Compares one open document with the disk and records the outcome; throws when the disk cannot be read. */
async function checkOnDisk(sessionId: string, documentId: string, keepError = false): Promise<GoIDEEditorDocument | undefined> {
  const find = () => useCodeStudioStore.getState().documents.find((item) => item.document.id === documentId)
  const token = find()?.diskToken
  if (token === undefined) return undefined
  const disk = await checkGoIDEDocument(sessionId, documentId, token)
  useCodeStudioStore.setState((state) => ({ documents: state.documents.map((item) => item.document.id === documentId ? applyDiskState(item, token, disk, keepError) : item) }))
  return find()
}

/**
 * Ricontrolla i documenti su disco: un buffer pulito si ricarica in silenzio, uno modificato riceve
 * l'avviso Reload/Keep/Compare. Nessuna modifica dell'utente viene mai scartata.
 */
async function refreshFromDisk(sessionId: string, documentIds: string[]): Promise<void> {
  const store = useCodeStudioStore.getState()
  for (const documentId of documentIds) {
    const current = useCodeStudioStore.getState().documents.find((item) => item.document.id === documentId)
    if (!current) continue
    try {
      // oxlint-disable-next-line eslint/no-await-in-loop -- documents are re-checked in order; each step reads the latest store state
      const latest = await checkOnDisk(sessionId, documentId)
      if (latest?.externalState && !latest.dirty) store.resolveExternalChange(documentId, 'reload')
    } catch (error) {
      useCodeStudioStore.setState({ error: errorMessage(error) })
    }
  }
}

const MODULE_CHANGING_KINDS = new Set(['dependency', 'tidy'])

type ConsoleByRun = Record<string, GoIDEConsoleChunk[]>

/** Riga "$ comando" all'inizio della console, una sola volta per esecuzione. */
function withConsoleHeader(consoleByRun: ConsoleByRun, execution: GoIDEExecution): ConsoleByRun {
  const current = consoleByRun[execution.id] ?? []
  if (current.some((chunk) => chunk.stream === 'system' && chunk.sequence === 0)) return consoleByRun
  const header = { sequence: 0, stream: 'system' as const, text: `$ ${execution.command}\n${execution.workingDirectory}\n\n` }
  return { ...consoleByRun, [execution.id]: [header, ...current] }
}

/** Esito in fondo alla console: anche un comando senza output mostra che è finito. */
// Sequence 0 is the header, which the console hides: a run ended by a lost connection arrives with 0.
function withConsoleFooter(consoleByRun: ConsoleByRun, execution: GoIDEExecution, sequence: number): ConsoleByRun {
  if (execution.status === 'running') return consoleByRun
  const outcome = execution.status === 'stopped' ? 'Process stopped' : execution.error || `Process finished with exit code ${execution.exitCode ?? '?'}`
  return { ...consoleByRun, [execution.id]: appendConsole(consoleByRun[execution.id] ?? [], { sequence: Math.max(sequence, 1), stream: 'system', text: `\n${outcome}\n` }) }
}
const MODULE_FILE_NAMES = new Set(['go.mod', 'go.sum', 'go.work', 'go.work.sum'])

function isModuleFile(relativePath: string): boolean {
  return MODULE_FILE_NAMES.has(relativePath.split('/').pop() ?? '')
}

