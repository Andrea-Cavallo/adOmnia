import { projectHasGo } from '@/lib/code-studio/goProject'
import { templateFor } from '@/lib/code-studio/runFormSchema'
import { configurationTestTarget, needsGoToolchain } from '@/lib/code-studio/runToolbarActions'
import { useActivityScope } from '@/hooks/useActivity'
import { CODE_STUDIO_USED_KEY } from './CodeStudioWarmup'
import { heavyFeatureEnabled } from './codeStudioResourceMode'
import { startStudioToolOwner } from './studioToolBridge'
import { restartRunsOnSave } from './codeStudioRunOnSave'
import { pinnedFirst } from '@/lib/code-studio/codeStudioRunHistory'
import { selectDocumentSummary } from './codeStudioDocumentSummary'
import { devServerPreviewRequest, hasWebAppToPreview } from '@/lib/code-studio/runPreview'
import { requestRemoteDisconnect } from './requestRemoteDisconnect'
import { projectProfile } from '@/lib/code-studio/projectProfile'
import { useLivePreviewStore } from '@/stores/livePreview'
import { authorizeProjectTools, trustFolderQuestion } from './codeStudioAuthorize'
import { Suspense, lazy, useCallback, useEffect, useMemo, useRef, useState, useSyncExternalStore, type KeyboardEvent as ReactKeyboardEvent, type MouseEvent as ReactMouseEvent } from 'react'
import { CodeStudioEmptyState } from './CodeStudioEmptyState'
import { CreateProjectDialog, UnsavedChangesDialog } from './CodeStudioDialogs'
import { CodeStudioWindowControls, useCodeStudioTitlebar } from './CodeStudioTitlebar'
import { DEFAULT_RUN_DRAFT, runRequest } from './codeStudioRunDraft'
import { ToolchainDialog } from './CodeStudioToolchains'
import { CodeStudioDependencies } from './CodeStudioDependencies'
import { CodeStudioDependencyGraph } from './CodeStudioDependencyGraph'
import { CodeStudioInstaller } from './CodeStudioInstaller'
import { CodeStudioADRLinks } from './CodeStudioADRLinks'
import { CodeStudioRuntimeEnrichment } from './CodeStudioRuntimeEnrichment'
import { ConflictResolverDialog } from '@/components/workspace/git/ConflictResolverDialog'
import { CodeStudioQuickOpen } from './CodeStudioQuickOpen'
import { CodeStudioFilePicker } from './CodeStudioFilePicker'
import { restoreWorkspaceChange } from './codeStudioWorkspaceEdits'
import { useWorkspaceHistory } from '@/stores/codeStudioWorkspaceHistory'
import { exportLiveTemplates, importLiveTemplates } from './codeStudioLiveTemplates'
import { CodeStudioRecoveryBanner } from './CodeStudioRecoveryBanner'
import { CodeStudioCrashRecoveryDialog } from './CodeStudioCrashRecoveryDialog'
import { CodeStudioSettingsDialog } from './CodeStudioSettingsDialog'
import { CodeStudioRunConfigurations } from './CodeStudioRunConfigurations'
import { CodeStudioSecretsPrompt } from './CodeStudioSecretsPrompt'
import { CodeStudioHierarchyDialog } from './CodeStudioHierarchyDialog'
import { CodeStudioGoWorkDialog } from './CodeStudioGoWorkDialog'
import { CodeStudioCloneDialog } from './CodeStudioCloneDialog'
import { connectionOfSession, useRemoteSSHStore } from '@/stores/codeStudioRemoteSSH'
import { useRemoteToolsStore } from '@/stores/codeStudioRemoteTools'
import { isRemoteSessionId, localSessions } from '@/lib/code-studio/remoteSession'
import { CodeStudioGenerateMenu } from './CodeStudioGenerateMenu'
import { useAppStore } from '@/stores/app'
import { CodeStudioToolbar } from './CodeStudioToolbar'
import { CodeStudioElsewhere } from './CodeStudioElsewhere'
import { useCodeStudioWindowsStore } from '@/stores/codeStudioWindows'
import { closeGoIDESessionWindow } from '@/lib/code-studio-window-api'
import { CodeStudioWorkspace } from './CodeStudioWorkspace'
import { CodeStudioMenuBar, type CodeStudioCommandState } from './CodeStudioMenuBar'
import { ideLanguageForEditor } from '@/components/ide/languages'
import { CodeStudioWorkspaceSwitcher } from './CodeStudioWorkspaceSwitcher'
import { currentActiveDocument, currentSessionDocuments, selectPanelState } from './codeStudioPanelState'
import { scheduleLintOnSave, withRaceDetector } from './codeStudioPanelRun'
import { ZenExit } from './CodeStudioBanners'

// Font sans della UI di Code Studio, locale via @fontsource: il codice resta sul font mono dell'utente.
import '@fontsource/inter/400.css'
import '@fontsource/inter/500.css'
import '@fontsource/inter/600.css'
// Font mono di codice, console e terminale (primo in --font-mono): locale e caricato solo con Code Studio.
import '@fontsource/jetbrains-mono/400.css'
import '@fontsource/jetbrains-mono/600.css'
import './codeStudioChrome.css'
import './codeStudioHeader.css'
import './codeStudioMatte.css'
import { CodeStudioCopilotDialog } from './CodeStudioCopilotDialog'
import { CodeStudioMilkDialog } from './CodeStudioMilkDialog'
import { CodeStudioClaudeDialog } from './CodeStudioClaudeCode'
import { useCodeStudioCopilot } from './useCodeStudioCopilot'
import { useCopilotStore } from '@/stores/copilot'
import { useAgentReviewStore } from '@/stores/codeStudioAgentReview'
import { useCodeStudioAssistantStore } from '@/stores/codeStudioAssistant'
import { CodeStudioShortcutsDialog } from './CodeStudioShortcutsDialog'
import { commandAvailability, commandChecked, commandsForKey, isStaleEditorKey, THEME_LOOKS, type CodeStudioCommandContext, type CodeStudioCommandId } from './codeStudioCommands'
import { activeWhenContext } from '@/stores/codeStudioWhenContext'
import { useCodeStudioProjectSettings } from '@/stores/codeStudioProjectSettings'
import { activeCodeStudioEditor, hasCodeStudioEditor, subscribeCodeStudioEditor, isCodeStudioEditorCommand, runCodeStudioEditorCommand } from './codeStudioEditorRegistry'
import { CodeStudioStatusBar } from './CodeStudioStatusBar'
import { CodeStudioSymbolSearch } from './CodeStudioSymbolSearch'
import { CodeStudioChangePreviewDialog, CodeStudioRenameDialog } from './CodeStudioRefactorDialogs'
import { CodeStudioLanguageServerLog } from './CodeStudioLanguageServerLog'
import { CodeStudioActivityBar } from './CodeStudioActivityBar'
import { CodeStudioToolPathsDialog } from './CodeStudioToolPathsDialog'
import { runLanguageCommand } from './codeStudioLanguageCommands'
import { runPreviewCommand } from './codeStudioPreviewCommands'
import { runJavaCommand } from './codeStudioJavaCommands'
import { runPythonCommand } from './codeStudioPythonCommands'
import { isWebOnlyProject } from '@/lib/code-studio/livePreview'
import { runSaveActions } from './codeStudioSaveActions'
import { mouseNavigationCommand } from './codeStudioMouseNavigation'
import { contextRunTarget, runCommandFor, type CodeStudioGoRunTarget, type CodeStudioRunTarget } from './codeStudioRunTargets'
import { isToolTarget, toolConfigurationDraft, toolRunRequest } from './codeStudioToolTargets'
import { isJavaTarget, javaTestRequest } from './codeStudioJavaTargets'
import { startJavaMain } from '@/lib/code-studio-debug-api'
import { isPythonTarget } from './codeStudioPythonTargets'
import { isRustTarget, isRustTestTarget } from './codeStudioRustTargets'
import { bloodRunRequest, isBloodTarget } from './codeStudioBloodTargets'
import { CodeStudioBloodRun } from './CodeStudioBloodRun'
import { isNativeTarget } from './codeStudioNativeTargets'
import { listGoIDERunTargets, type GoIDERunConfiguration, type GoIDERunTarget } from '@/lib/code-studio-api'
import { useCodeStudioCloseFlow } from './useCodeStudioCloseFlow'
import { CodeStudioCaretPopup } from './CodeStudioCaretPopup'
import { CodeStudioInlineAssistantPopup } from './CodeStudioInlineAssistantPopup'
import { CodeStudioImplementInterfaceDialog } from './CodeStudioImplementInterfaceDialog'
import { CodeStudioChangeSignatureDialog } from './CodeStudioChangeSignatureDialog'
import { CodeStudioMoveSymbolDialog } from './CodeStudioMoveSymbolDialog'
import { CodeStudioSpringEndpoints } from './CodeStudioSpringEndpoints'
import { CodeStudioJavaJdk } from './CodeStudioJavaJdk'
import { CodeStudioPythonInterpreter } from './CodeStudioPythonInterpreter'
import { CodeStudioBloodToolchain } from './CodeStudioBloodToolchain'
import { CodeStudioRustToolchain } from './CodeStudioRustToolchain'
import { CodeStudioCargoDependencies } from './CodeStudioCargoDependencies'
import { CodeStudioRustTree } from './CodeStudioRustTree'
import { CodeStudioRustEnvironment } from './CodeStudioRustEnvironment'
import { CodeStudioJavaTree } from './CodeStudioJavaTree'
import { CodeStudioJavaOsgi } from './CodeStudioJavaOsgi'
import { CodeStudioFlowExplorer } from './CodeStudioFlowExplorer'
import { CodeStudioJavaJvm } from './CodeStudioJavaJvm'
import { CodeStudioSpringGraph } from './CodeStudioSpringGraph'
import { CodeStudioCamelRoutes } from './CodeStudioCamelRoutes'
import { CodeStudioCamelDebug } from './CodeStudioCamelDebug'
import { CodeStudioSearchEverywhere } from './CodeStudioSearchEverywhere'
import { createDoubleShiftDetector } from './codeStudioSearchRanking'
import { rememberCommand } from './codeStudioSearchExtras'
import { runCodeStudioBenchmarks, runCodeStudioChangedTests, runCodeStudioQuickCommand, runModuleDependencyAction, targetScope } from './codeStudioQuickActions'
import { flushBufferRecovery } from '@/lib/code-studio/codeStudioRecovery'
import { cancelAutoSave, scheduleAutoSave, setAutoSaveDelay, setAutoSaveHandler } from '@/lib/code-studio/codeStudioAutoSave'
import { useCodeStudioTestsStore } from '@/stores/codeStudioTests'
import { debugRequestForTarget, fuzzRunRequestForTarget, testRequestForTarget } from './codeStudioQuickActions'
import { runDebugCommand, selectDebugState } from './codeStudioDebugCommands'
import { CodeStudioRunTargetMenu, type CodeStudioRunTargetAction } from './CodeStudioRunTargetMenu'
import { useCodeStudioDebugStore } from '@/stores/codeStudioDebug'
import { bookmarksFor, historyFor, useCodeStudioNavigationStore } from '@/stores/codeStudioNavigation'
import { runNavigationCommand } from './codeStudioNavigationEditor'
import { CodeStudioBookmarksDialog } from './CodeStudioBookmarksDialog'
import { CodeStudioQualityDialog } from './CodeStudioQualityDialog'
import { CodeStudioBranchWidget } from './CodeStudioBranchWidget'
import { CodeStudioCommitDialog } from './CodeStudioCommitDialog'
import { CodeStudioProjectServicesDialog } from './CodeStudioProjectServicesDialog'
import { runIntegrationCommand } from './codeStudioIntegrationCommands'
import { CodeStudioHunkPopup } from './CodeStudioHunkPopup'
import { CodeStudioAgentReviewDialog } from './CodeStudioAgentReviewDialog'
import { CodeStudioBreakpointPopover } from './CodeStudioBreakpointPopover'
import { CodeStudioBreakpointsDialog } from './CodeStudioBreakpointsDialog'
import { runVcsCommand, type CodeStudioVcsDialog } from './codeStudioVcsCommands'
import { useCodeStudioVCSStore } from '@/stores/codeStudioVcs'
import { CodeStudioAttachDialog, type CodeStudioAttachMode } from './CodeStudioAttachDialog'
import { CodeStudioExtensionsDialog } from './CodeStudioExtensionsDialog'
import { useCodeStudioRemoteHandoff } from './useCodeStudioRemoteHandoff'
import { useCodeStudioRuntimeContextHandoff } from './useCodeStudioRuntimeContext'
import { CodeStudioGoToolDialog, type CodeStudioGoToolDialogState } from './CodeStudioGoToolDialog'
import { goToolDialogFor } from './codeStudioGoToolCommands'
import {
  activeWorkspaceRunIds,
  composeConfigurationForDetectedFile,
  composeConfigurationForFile,
  detectedComposeFiles,
  detectedGoServices,
  requiredSecretKeysForRun,
  serviceConfigurationForDetectedDirectory,
  serviceConfigurationForDirectory,
  workspaceStartConfiguration,
  workspaceStartDraft,
  declaredWorkspacePorts,
  workspacePortConflicts,
  detectedWorkspaceTasks,
  isRunnableTask,
  taskConfiguration,
  taskConfigurationForDetected,
} from './codeStudioWorkspaceStart'
import * as DevContextBindings from '../../../bindings/github.com/Andrea-Cavallo/adOmnia/devcontext'
import { ListLocalPorts } from '../../../bindings/github.com/Andrea-Cavallo/adOmnia/devsession'
import { CodeStudioWorkspaceBar } from './CodeStudioWorkspaceBar'
import { CodeStudioSnapshots, useSnapshotsDrawer } from './CodeStudioSnapshots'
import { CodeStudioStartupAnalyzer, useStartupDrawer } from './CodeStudioStartupAnalyzer'
import { openWorkspaceApi, openWorkspaceLogs } from '@/lib/devsession/workspaceFlow'
import { bottomHeightFor, clampPaneSize, DEFAULT_PANE_SIZES, type GoIDEPaneSizeKey, type PaneBounds } from '@/lib/codeStudioLayout'
import type { ResizeHandleInteraction } from '@/components/ui/ResizeHandle'
import type { GoIDEDebugRequest, GoIDEJavaDebugRequest, GoIDEPythonDebugRequest, GoIDERustDebugRequest, GoIDEWebDebugRequest } from '@/lib/code-studio-debug-api'
import { javaDebugTargetOf } from '@/lib/code-studio/javaDebug'
import { pythonDebugTargetOf } from '@/lib/code-studio/pythonDebug'
import { rustDebugTargetOf } from '@/lib/code-studio/rustDebug'
import { nativeDebugTargetOf } from '@/lib/code-studio/nativeDebug'
import { webDebugTargetOf } from '@/lib/code-studio/webDebug'
import { runBloodCommand } from './codeStudioBloodCommands'
import { runRustCommand } from './codeStudioRustCommands'
import { runDeclaredDebuggerCommand } from './codeStudioDeclaredDebuggerCommands'
import { runWebCommand } from './codeStudioWebCommands'
import { confirm } from '@/lib/confirmDialog'
import { errorActions, offerMissingTool } from './codeStudioErrorGuidance'
import { useErrorToast } from './codeStudioErrorToast'
import { useShallow } from 'zustand/react/shallow'
import { activeGoIDEDocument, dirtyGoIDEDocuments, sessionsInWorkspace, useCodeStudioStore, type GoIDEEditorDocument } from '@/stores/codeStudio'
import { useCodeStudioCursorStore } from './codeStudioCursor'
import { openSettingsSection } from '@/lib/moduleRouting'
import { serverEntry, serverLanguageForEditor, useIdeLanguageServersStore } from '@/stores/ideLanguageServers'
import { useQuickLook } from '@/components/themes/useQuickLook'
import { useCodeStudioLowResources } from '@/stores/codeStudioLowResources'
import { useCodeStudioLspStore } from '@/stores/codeStudioLsp'
import { useStudioToastStore } from '@/stores/codeStudioToast'
import { usePanelVisible, usePanelActiveRef } from '@/components/layout/PanelActivity'
import type { GoDebugStartDetail } from '@/lib/devsession/debugRequest'
import { CodeStudioRunTargetPicker } from './CodeStudioRunTargetPicker'
import { configurationForRunTarget, preferredRunTarget } from './codeStudioDiscoveredRunTargets'

// History dialogs use Monaco's diff editor: load them (and Monaco) on first open.
const CodeStudioGitHistoryDialog = lazy(() => import('./CodeStudioGitHistoryDialog').then((m) => ({ default: m.CodeStudioGitHistoryDialog })))
const CodeStudioLocalHistoryDialog = lazy(() => import('./CodeStudioLocalHistoryDialog').then((m) => ({ default: m.CodeStudioLocalHistoryDialog })))







export function CodeStudioPanel() {
  // Kept mounted while hidden: its shortcuts must not fire from other tools.
  const panelActive = usePanelActiveRef()
  const store = useCodeStudioStore(useShallow(selectPanelState))
  const workspaceHistory = useWorkspaceHistory(state => store.activeSessionId ? state.sessions[store.activeSessionId] : undefined)
  useActivityScope(store.activeSessionId ? `code-studio:${store.activeSessionId}` : null, usePanelVisible())
  const summary = useCodeStudioStore(useShallow(selectDocumentSummary))
  const setCursor = useCodeStudioCursorStore((state) => state.setCursor)
  const [createOpen, setCreateOpen] = useState(false)
  const [configureOpen, setConfigureOpen] = useState(false)
  const [cloneOpen, setCloneOpen] = useState(false)
  const [goWorkOpen, setGoWorkOpen] = useState(false)
  const codeStudioMaximized = useAppStore((state) => state.codeStudioMaximized)
  const titlebar = useCodeStudioTitlebar()
  const toggleCodeStudioMaximized = useAppStore((state) => state.toggleCodeStudioMaximized)
  const zen = useAppStore((state) => state.codeStudioZen)
  const { look, applyLook } = useQuickLook()
  const lowResources = useCodeStudioLowResources((state) => state.restore !== null)
  const setZen = useAppStore((state) => state.setCodeStudioZen)
  // Zen Mode: nasconde la chrome di Code Studio e chiude i pannelli; all'uscita li ripristina com'erano.
  const toggleZen = () => {
    const { projectOpen, structureOpen, bottomOpen } = store.layout
    const anyOpen = projectOpen || structureOpen || bottomOpen
    if (zen ? !anyOpen : anyOpen) store.toggleEditorMaximized()
    setZen(!zen)
  }
  const [configDraft, setConfigDraft] = useState<GoIDERunConfiguration | null>(null)
  const openConfigurations = (draft: GoIDERunConfiguration | null = null) => { setConfigDraft(draft); setConfigureOpen(true) }
  const [toolchainOpen, setToolchainOpen] = useState(false)
  const [dependenciesOpen, setDependenciesOpen] = useState<boolean | 'rename'>(false)
  const [extensionsOpen, setExtensionsOpen] = useState(false)
  const [dependencyGraphOpen, setDependencyGraphOpen] = useState(false)
  const [installerOpen, setInstallerOpen] = useState(false)
  const [adrLinksOpen, setADRLinksOpen] = useState(false)
  const [runtimeEnrichmentOpen, setRuntimeEnrichmentOpen] = useState(false)
  const [runDraft] = useState(DEFAULT_RUN_DRAFT)
  const [shortcutsOpen, setShortcutsOpen] = useState(false)
  const [settingsOpen, setSettingsOpen] = useState(false)
  const [symbolSearchOpen, setSymbolSearchOpen] = useState(false)
  const [searchEverywhereOpen, setSearchEverywhereOpen] = useState(false)
  const [lspLogOpen, setLspLogOpen] = useState(false)
  const [toolPathsOpen, setToolPathsOpen] = useState(false)
  const lsp = useCodeStudioLspStore(useShallow((state) => {
    const sessionId = store.activeSessionId ?? ''
    return {
      preferences: state.preferences, settings: state.settings, start: state.start,
      statusInfo: state.status[sessionId], goplsInfo: state.gopls[sessionId], linterInfo: state.linter[sessionId], linting: !!state.lint[sessionId]?.running,
    }
  }))
  const windows = useCodeStudioWindowsStore(useShallow((state) => ({ context: state.context, owners: state.owners, error: state.error, clearError: state.clearError })))
  const pinnedSessionId = windows.context.pinnedSessionId
  // Una finestra separata mostra soltanto il proprio progetto, di qualunque workspace sia.
  const workspaceSessions = useMemo(() => pinnedSessionId
    ? store.sessions.filter((session) => session.id === pinnedSessionId)
    : sessionsInWorkspace(store.sessions, store.activeWorkspaceId), [pinnedSessionId, store.activeWorkspaceId, store.sessions])
  const activeSession = useMemo(() => store.sessions.find((session) => session.id === store.activeSessionId) ?? null, [store.activeSessionId, store.sessions])
  // The AI tools work on folders of this computer: a remote path must not select a local one.
  const localRoot = activeSession && !isRemoteSessionId(activeSession.id) ? activeSession.project.realPath : null
  useCodeStudioCopilot(localRoot, localRoot ? summary.activeId : null)
  const closeFlow = useCodeStudioCloseFlow(activeSession)
  const sessionExecutions = store.executions.filter((execution) => execution.sessionId === store.activeSessionId)
  const activeRunId = store.activeSessionId ? store.activeRunBySession[store.activeSessionId] : null
  const activeExecution = sessionExecutions.find((execution) => execution.id === activeRunId) ?? sessionExecutions[sessionExecutions.length - 1] ?? null
  const editorMounted = useSyncExternalStore(subscribeCodeStudioEditor, hasCodeStudioEditor)
  const workspaceRunIds = activeSession ? activeWorkspaceRunIds(sessionExecutions, activeSession.id) : []
  const toolchain = store.activeSessionId ? store.toolchains[store.activeSessionId] ?? null : null
  const runConfigurations = pinnedFirst(store.activeSessionId ? store.runConfigsBySession[store.activeSessionId] ?? [] : [])
  const activeConfigId = store.activeSessionId ? store.activeConfigBySession[store.activeSessionId] ?? null : null
  const activeConfig = runConfigurations.find((config) => config.id === activeConfigId) ?? null
  const [pendingSecrets, setPendingSecrets] = useState<{ config: GoIDERunConfiguration; keys: string[] } | null>(null)
  const workspaceStartPending = useRef(false)
  const [runTargetMenu, setRunTargetMenu] = useState<{ target: CodeStudioRunTarget; x: number; y: number } | null>(null)
  const [runTargetChoice, setRunTargetChoice] = useState<{ targets: GoIDERunTarget[]; kind: 'build' | 'run' } | null>(null)
  const debugState = useCodeStudioDebugStore(selectDebugState(store.activeSessionId))
  const [bookmarksOpen, setBookmarksOpen] = useState(false)
  const [qualityOpen, setQualityOpen] = useState(false)
  const [locationsMode, setLocationsMode] = useState<'bookmarks' | 'recent'>('bookmarks')
  const [goTool, setGoTool] = useState<CodeStudioGoToolDialogState | null>(null)
  const [attachMode, setAttachMode] = useState<CodeStudioAttachMode | null>(null)
  const [localHistoryOpen, setLocalHistoryOpen] = useState(false)
  const [vcsDialog, setVcsDialog] = useState<CodeStudioVcsDialog>(null)
  const [servicesOpen, setServicesOpen] = useState(false)
  const vcs = useCodeStudioVCSStore(useShallow((state) => {
    const status = state.status[store.activeSessionId ?? '']
    return { vcsAvailable: !!status?.available, vcsChanges: status?.changes.length ?? 0, vcsConflicts: status?.changes.filter((change) => change.conflicted).length ?? 0, vcsRepoRoot: status?.repoRoot ?? '' }
  }))
  const navigation = useCodeStudioNavigationStore(useShallow((state) => {
    const history = historyFor(state, store.activeSessionId ?? '')
    return { canGoBack: history.index > 0, canGoForward: history.index < history.entries.length - 1, bookmarkCount: bookmarksFor(state, store.activeSessionId ?? '').length }
  }))

  useEffect(() => { void store.initialize() }, [store.initialize])
  useEffect(() => { startStudioToolOwner() }, [])
  useEffect(() => { if (store.error && store.activeSessionId) offerMissingTool(store.activeSessionId, store.error) }, [store.error, store.activeSessionId])
  useEffect(() => { try { localStorage.setItem(CODE_STUDIO_USED_KEY, '1') } catch { /* storage non disponibile: niente warm-up */ } }, [])
  useEffect(() => { void useCodeStudioWindowsStore.getState().load() }, [])

  // Progetti già autorizzati: rileva l'SDK e avvia gopls senza clic extra; quelli non autorizzati restano inerti.
  const activeSessionId = activeSession?.id ?? null
  const activeSessionTrusted = activeSession?.project.authorization === 'tooling-permitted'
  const activeSessionHasGo = activeSession ? projectHasGo(activeSession.project) : false
  useEffect(() => {
    if (!activeSessionId || !activeSessionTrusted) return
    const remote = isRemoteSessionId(activeSessionId)
    if (!remote && !activeSessionHasGo) return
    void (async () => {
      // Remote SSH: gli strumenti, gopls compreso, si cercano sul server.
      if (remote) await useRemoteToolsStore.getState().detect(activeSessionId)
      else if (!useCodeStudioStore.getState().toolchains[activeSessionId]) await useCodeStudioStore.getState().detectToolchain()
      await useCodeStudioLspStore.getState().ensureStarted(activeSessionId)
    })()
  }, [activeSessionId, activeSessionTrusted, activeSessionHasGo])

  // Le scorciatoie restano attive solo mentre il pannello è montato e hanno la precedenza su quelle globali.
  const runCommandRef = useRef<(id: CodeStudioCommandId) => void>(() => undefined)
  // Stabile per i figli memoizzati (albero del progetto): chiama sempre la versione corrente di runCommand.
  const runCommandStable = useCallback((id: CodeStudioCommandId) => runCommandRef.current(id), [])
  const availabilityRef = useRef<(id: CodeStudioCommandId) => true | string>(() => true)
  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if (!panelActive.current) return
      // Il dialog Scorciatoie sta registrando un tasto: va a lui, non ai comandi.
      if ((event.target as HTMLElement | null)?.closest?.('[data-keymap-recorder]')) return
      if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === 'f' && !event.altKey && !event.shiftKey
        && !(event.target as HTMLElement | null)?.closest?.('[role="dialog"], .xterm, .monaco-editor')) {
        event.preventDefault()
        event.stopPropagation()
        useCodeStudioLspStore.getState().requestFind('')
        return
      }
      // Più comandi possono condividere un tasto (es. F5): vince il primo disponibile.
      // Il contesto `when` (editor, input, vim.normal…) filtra i binding condizionati della keymap.
      const when = activeWhenContext(event.target as HTMLElement | null)
      const candidates = commandsForKey(event, when)
      const command = candidates.find((item) => availabilityRef.current(item.id) === true) ?? candidates[0]
      if (!command) {
        // Tasto predefinito di un'azione dell'editor rimappata altrove: non deve più eseguirla.
        if (isStaleEditorKey(event, when)) { event.preventDefault(); event.stopPropagation() }
        return
      }
      if (command.passThroughWhenUnavailable && availabilityRef.current(command.id) !== true) return
      event.preventDefault()
      // The key is ours: Monaco must not also run its own default (Ctrl+Shift+K would delete the line).
      event.stopPropagation()
      if (event.repeat && command.id.startsWith('debug.')) return
      runCommandRef.current(command.id)
    }
    window.addEventListener('keydown', onKeyDown, true)
    return () => window.removeEventListener('keydown', onKeyDown, true)
  }, [])

  // Tasti laterali del mouse: Back/Forward della cronologia di posizioni, come Alt+Sinistra/Destra.
  // Anche `auxclick` va fermato, altrimenti la WebView naviga la sua cronologia di pagine.
  useEffect(() => {
    const onMouse = (event: MouseEvent) => {
      const command = mouseNavigationCommand(event.button)
      if (!command || !panelActive.current) return
      event.preventDefault()
      event.stopPropagation()
      if (event.type === 'mouseup' && availabilityRef.current(command) === true) runCommandRef.current(command)
    }
    window.addEventListener('mouseup', onMouse, true)
    window.addEventListener('auxclick', onMouse, true)
    return () => { window.removeEventListener('mouseup', onMouse, true); window.removeEventListener('auxclick', onMouse, true) }
  }, [])

  // Impostazioni di progetto (`.adomnia/settings.json`): caricate per la sessione attiva; il
  // file si modifica nell'editor e il buffer aperto viene ricaricato da `useProjectSettings`.
  useEffect(() => {
    if (activeSessionId) void useCodeStudioProjectSettings.getState().refresh(activeSessionId)
  }, [activeSessionId])

  // Comandi chiesti da fuori del pannello (es. il rilancio dopo un crash): passano dallo stesso flusso dei menu.
  useEffect(() => {
    const onCommand = (event: Event) => runCommandRef.current((event as CustomEvent<CodeStudioCommandId>).detail)
    document.addEventListener('adomnia:code-studio-command', onCommand)
    return () => document.removeEventListener('adomnia:code-studio-command', onCommand)
  }, [])

  // Pod e servizi remoti (Kubernetes Studio): debug, profilo e trace attraverso un port forward.
  useCodeStudioRemoteHandoff()
  useCodeStudioRuntimeContextHandoff()

  // Debug Request dall'API Workspace: avvia la configurazione Debug attiva del progetto indicato.
  useEffect(() => {
    const onDebugStart = (event: Event) => {
      const detail = (event as CustomEvent<GoDebugStartDetail>).detail
      detail.handled = true
      void (async () => {
        try {
          const studioStore = useCodeStudioStore.getState()
          if (!studioStore.sessions.some((session) => session.id === detail.goSessionId)) return detail.done?.('The project is no longer open in Code Studio.')
          if (studioStore.activeSessionId !== detail.goSessionId) await studioStore.selectSession(detail.goSessionId)
          await new Promise((resolve) => setTimeout(resolve, 60)) // i comandi leggono la sessione appena selezionata
          const command = detail.command ?? 'debug.debug'
          const availability = availabilityRef.current(command)
          if (availability !== true) return detail.done?.(availability)
          runCommandRef.current(command)
          detail.done?.()
        } catch (error) {
          detail.done?.(error instanceof Error ? error.message : String(error))
        }
      })()
    }
    document.addEventListener('adomnia:go-debug-start', onDebugStart)
    return () => document.removeEventListener('adomnia:go-debug-start', onDebugStart)
  }, [])

  // Build e Run partono dalla configurazione salvata attiva; senza configurazioni
  // resta la bozza locale, così il pannello è usabile anche prima di salvarne una.
  const configuredRequest = useCallback(() => {
    // Build compila il package della configurazione; per file, binari e test si usa la radice del progetto.
    if (!activeConfig || (activeConfig.kind !== 'package' && activeConfig.kind !== 'build')) return runRequest(runDraft)
    const environment: Record<string, string> = {}
    for (const entry of activeConfig.environment ?? []) {
      if (!entry.secret) environment[entry.key] = entry.value ?? ''
    }
    return {
      target: activeConfig.target || '.',
      workingDirectory: activeConfig.workingDirectory,
      goArguments: activeConfig.goArguments ?? [],
      programArguments: activeConfig.programArguments ?? [],
      buildTags: activeConfig.buildTags ?? [],
      environment,
    }
  }, [activeConfig, runDraft])

  const startDiscoveredTarget = useCallback(async (target: GoIDERunTarget, kind: 'build' | 'run') => {
    if (!activeSession) return
    const config = configurationForRunTarget(activeSession, target)
    if (!config) {
      useCodeStudioStore.setState({ error: 'The selected main package is outside the project.' })
      return
    }
    const saved = await store.saveRunConfiguration(config)
    if (!saved) return
    if (kind === 'build') await store.startConfiguredBuild(saved.id)
    else await store.startConfiguredRun(saved.id, {})
  }, [activeSession, store.saveRunConfiguration, store.startConfiguredBuild, store.startConfiguredRun])

  // ▶ senza configurazione in un progetto solo web: Live Preview se c'è un'app da mostrare, altrimenti il gestore Run.
  const goLiveOrConfigure = useCallback(async (sessionId: string) => {
    const report = await useLivePreviewStore.getState().load(sessionId)
    if (hasWebAppToPreview(report)) runPreviewCommand('preview.goLive', sessionId)
    else setConfigureOpen(true)
  }, [])

  const startConfigured = useCallback(async (kind: 'build' | 'run') => {
    // Variabili d'ambiente e build arg segreti: stesso nome, stesso valore richiesto una sola volta.
    const secretKeys = requiredSecretKeysForRun(activeConfig, runConfigurations)
    if (kind === 'run' && activeConfig && secretKeys.length > 0) {
      setPendingSecrets({ config: activeConfig, keys: secretKeys })
      return
    }
    if (kind === 'run' && activeConfig) {
      // Lo script dev di un'app Node vive nella Live Preview (URL, prontezza, proxy): niente secondo processo.
      const previews = useLivePreviewStore.getState()
      const sessionId = activeSession?.id
      const report = sessionId ? await previews.load(sessionId) : null
      const previewRequest = sessionId ? devServerPreviewRequest(activeConfig, report, sessionId) : null
      if (sessionId && previewRequest) {
        previews.show(sessionId)
        await previews.goLive(sessionId, previewRequest)
        return
      }
      void store.startConfiguredRun(activeConfig.id, {})
      return
    }
    // La build di una configurazione salvata passa dal backend: GOOS/GOARCH, env file, race e tag inclusi.
    if (kind === 'build' && activeConfig && (activeConfig.kind === 'package' || activeConfig.kind === 'build')) {
      await store.startConfiguredBuild(activeConfig.id)
      return
    }
    // Progetto Java senza Go: Build è la compilazione Maven/Gradle (wrapper incluso), mai `go build`.
    if (kind === 'build' && activeSession && (activeConfig
      ? templateFor(activeConfig).language === 'java'
      : !projectProfile(activeSession.project).hasGo && (activeSession.project.units ?? []).some(unit => unit.language === 'java'))) {
      runJavaCommand('java.mvnCompile', activeSession.id, activeGoIDEDocument(useCodeStudioStore.getState()) ?? null, 1, () => undefined)
      return
    }
    // Senza moduli Go non c'è un "main package" da cercare: si apre il gestore, dove compaiono le proposte rilevate.
    if (!activeConfig && activeSession && !projectProfile(activeSession.project).hasGo) {
      setConfigureOpen(true)
      return
    }
    if (!activeConfig && activeSession) {
      try {
        const targets = await listGoIDERunTargets(activeSession.id)
        if (targets.length === 0) {
          useCodeStudioStore.setState({ error: `No main package found under ${activeSession.project.rootPath}` })
          return
        }
        const active = activeGoIDEDocument(useCodeStudioStore.getState())
        const preferred = preferredRunTarget(activeSession, targets, active?.document.relativePath ?? null)
        if (preferred) await startDiscoveredTarget(preferred, kind)
        else setRunTargetChoice({ targets, kind })
      } catch (error) {
        useCodeStudioStore.setState({ error: error instanceof Error ? error.message : String(error) })
      }
      return
    }
    await store.startRun(kind, configuredRequest())
  }, [activeConfig, activeSession, configuredRequest, runConfigurations, startDiscoveredTarget, store.startConfiguredRun, store.startConfiguredBuild, store.startRun])

  // Detect ports: before starting, a port the workspace binds that another process already holds.
  const portsAreFree = useCallback(async (workspace: GoIDERunConfiguration, configs: readonly GoIDERunConfiguration[], entities?: Parameters<typeof declaredWorkspacePorts>[0]) => {
    try {
      const ids = new Set(workspace.compound ?? [])
      const members = configs.filter((config) => ids.has(config.id))
      const known = entities ?? (await DevContextBindings.GetContext(workspace.sessionId)).entities
      const conflicts = workspacePortConflicts(declaredWorkspacePorts(known, members), (await ListLocalPorts()) ?? [])
      if (conflicts.length === 0) return true
      const start = await confirm({
        title: conflicts.length === 1 ? `Port ${conflicts[0].port} is already in use` : `${conflicts.length} ports are already in use`,
        message: 'Another process holds ports this workspace binds: the services that need them will fail to start.',
        details: conflicts.map((conflict) => ({ label: `:${conflict.port}`, value: `${conflict.declaredBy} ← ${conflict.process || 'unknown process'}${conflict.pid ? ` (PID ${conflict.pid})` : ''}` })),
        confirmLabel: 'Start anyway',
      })
      if (!start) useCodeStudioLspStore.setState({ message: `Start workspace cancelled: free port ${conflicts.map((conflict) => conflict.port).join(', ')} first.` })
      return start
    } catch {
      return true // ponytail: port listing unavailable (netstat/ss missing) must not block the start
    }
  }, [])

  const startWorkspace = useCallback(async () => {
    if (!activeSession || workspaceStartPending.current) return
    const workspaceConfig = workspaceStartConfiguration(runConfigurations)
    if (workspaceConfig) {
      if (!await portsAreFree(workspaceConfig, runConfigurations)) return
      const secretKeys = requiredSecretKeysForRun(workspaceConfig, runConfigurations)
      if (secretKeys.length > 0) {
        setPendingSecrets({ config: workspaceConfig, keys: secretKeys })
        return
      }
      void store.startConfiguredRun(workspaceConfig.id, {})
      return
    }

    workspaceStartPending.current = true
    useCodeStudioLspStore.setState({ message: 'Detecting local containers from Compose files…' })
    try {
      const snapshot = await DevContextBindings.GetContext(activeSession.id)
      const files = detectedComposeFiles(snapshot.entities)
      const services = detectedGoServices(snapshot.entities)
      const detectedTasks = detectedWorkspaceTasks(snapshot.entities)
      const runnableTasks = detectedTasks.filter(isRunnableTask)
      const manualTasks = detectedTasks.filter((task) => !isRunnableTask(task))
      if (files.length === 0 && services.length === 0) {
        openConfigurations(workspaceStartDraft(activeSession.id))
        useCodeStudioLspStore.setState({ message: 'No Compose stack or Go service detected. Add containers, services or migrations to the Start workspace compound, then run it again.' })
        return
      }

      const members: GoIDERunConfiguration[] = []
      for (const file of files) {
        const existing = composeConfigurationForDetectedFile(runConfigurations, file)
        const config = existing ?? await useCodeStudioStore.getState().saveRunConfiguration(composeConfigurationForFile(activeSession.id, file))
        if (!config) throw new Error(`Could not save the Compose configuration for ${file}`)
        members.push(config)
      }
      for (const service of services) {
        const existing = serviceConfigurationForDetectedDirectory(runConfigurations, service.directory, activeSession)
        const config = existing ?? await useCodeStudioStore.getState().saveRunConfiguration(serviceConfigurationForDirectory(activeSession.id, service, activeSession))
        if (!config) throw new Error(`Could not save the service configuration for ${service.name}`)
        members.push(config)
      }
      // Migrations and seed data run after the containers are ready and before the services.
      const tasks: GoIDERunConfiguration[] = []
      for (const task of runnableTasks) {
        const existing = taskConfigurationForDetected(runConfigurations, task)
        const config = existing ?? await useCodeStudioStore.getState().saveRunConfiguration(taskConfiguration(activeSession.id, task))
        if (!config) throw new Error(`Could not save the ${task.role} task ${task.name}`)
        tasks.push(config)
      }
      const savedWorkspace = await useCodeStudioStore.getState().saveRunConfiguration(workspaceStartDraft(activeSession.id, members.map((config) => config.id), tasks.map((config) => config.id)))
      if (!savedWorkspace) throw new Error('Could not save the Start workspace configuration')
      if (manualTasks.length > 0) {
        useCodeStudioLspStore.setState({ message: `SQL migrations found in ${manualTasks.map((task) => `${task.path} (${task.runner})`).join(', ')}: add a Command task with your tool and DSN to Start workspace.` })
      }
      if (!await portsAreFree(savedWorkspace, members, snapshot.entities)) return
      const secretKeys = requiredSecretKeysForRun(savedWorkspace, [...runConfigurations, ...members, ...tasks, savedWorkspace])
      if (secretKeys.length > 0) {
        setPendingSecrets({ config: savedWorkspace, keys: secretKeys })
        useCodeStudioLspStore.setState({ message: `Detected ${files.length} Compose ${files.length === 1 ? 'stack' : 'stacks'} and ${services.length} Go ${services.length === 1 ? 'service' : 'services'}. Provide runtime secrets to start.` })
        return
      }
      useCodeStudioLspStore.setState({ message: `Starting ${files.length} Compose ${files.length === 1 ? 'stack' : 'stacks'} and ${services.length} Go ${services.length === 1 ? 'service' : 'services'}…` })
      void useCodeStudioStore.getState().startConfiguredRun(savedWorkspace.id, {})
    } catch (error) {
      openConfigurations(workspaceStartDraft(activeSession.id))
      useCodeStudioLspStore.setState({ message: `Compose detection failed: ${error instanceof Error ? error.message : String(error)}. Configure Start workspace manually.` })
    } finally {
      workspaceStartPending.current = false
    }
  }, [activeSession, runConfigurations, store.startConfiguredRun, portsAreFree])

  // Clean workspace: ferma i run del workspace e smonta i container Compose; i volumi solo se confermato.
  const cleanWorkspace = useCallback(async () => {
    if (!activeSession) return
    const sessionId = activeSession.id
    let files: string[]
    try {
      files = detectedComposeFiles((await DevContextBindings.GetContext(sessionId)).entities)
    } catch (error) {
      useCodeStudioLspStore.setState({ message: `Compose detection failed: ${error instanceof Error ? error.message : String(error)}` })
      return
    }
    const ok = await confirm({
      title: 'Clean workspace',
      message: files.length > 0
        ? 'Stop every run of this project and remove its Compose containers and networks?'
        : 'Stop every run of this project? No Compose file was detected.',
      details: files.map((file) => ({ label: 'Compose', value: `docker compose -f ${file} down --remove-orphans`, mono: true })),
      confirmLabel: 'Clean',
      variant: 'danger',
    })
    if (!ok) return
    const volumes = files.length > 0 && await confirm({
      title: 'Delete volumes too?',
      message: 'Removing the Compose volumes deletes local database and broker data. Migrations and seeds recreate it at the next Start Workspace.',
      confirmLabel: 'Delete volumes',
      cancelLabel: 'Keep data',
      variant: 'danger',
    })
    await Promise.all(workspaceRunIds.map((runId) => store.stopRun(runId)))
    for (const file of files) {
      await store.startRun('docker-compose', { target: file, programArguments: ['down', '--remove-orphans', ...(volumes ? ['--volumes'] : [])] })
    }
    useCodeStudioLspStore.setState({ message: files.length > 0 ? `Cleaning ${files.length} Compose ${files.length === 1 ? 'stack' : 'stacks'}${volumes ? ' and volumes' : ''}: output in the Run console.` : 'Workspace runs stopped.' })
  }, [activeSession, workspaceRunIds, store.stopRun, store.startRun])

  const saveDocumentWithActions = async (documentId?: string) => {
    const sessionId = store.activeSessionId
    const id = documentId ?? (sessionId ? useCodeStudioStore.getState().activeDocumentBySession[sessionId] : null)
    if (!id) return false
    await runSaveActions(id)
    const saved = await useCodeStudioStore.getState().saveDocument(id)
    const lspState = useCodeStudioLspStore.getState()
    const savedDocument = useCodeStudioStore.getState().documents.find((item) => item.document.id === id)?.document
    const savedPath = savedDocument?.relativePath ?? ''
    if (saved && sessionId && savedDocument) restartRunsOnSave(sessionId, { relativePath: savedPath, editorLanguage: savedDocument.language })
    if (saved && sessionId && heavyFeatureEnabled(lspState, 'lintOnSave') && lspState.linter[sessionId]?.available) scheduleLintOnSave(sessionId)
    return saved
  }

  const saveAllWithActions = async () => {
    if (!activeSession) return
    const dirty = dirtyGoIDEDocuments(useCodeStudioStore.getState(), activeSession.id)
    for (const document of dirty) if (!await saveDocumentWithActions(document.document.id)) return
  }
  // Save Files on Focus Change: salva quando la finestra va in secondo piano
  // e quando si cambia file. Nessun salvataggio mentre si scrive.
  const autoSave = lsp.preferences.autoSave
  const autoSaveRef = useRef(saveAllWithActions)
  autoSaveRef.current = saveAllWithActions
  const activeDocumentId = useCodeStudioStore((state) => (activeSession ? state.activeDocumentBySession[activeSession.id] ?? null : null))
  useEffect(() => {
    if (!autoSave) return
    const onBlur = () => void autoSaveRef.current()
    window.addEventListener('blur', onBlur)
    return () => window.removeEventListener('blur', onBlur)
  }, [autoSave])
  const previousActiveRef = useRef<string | null>(null)
  useEffect(() => {
    const previous = previousActiveRef.current
    previousActiveRef.current = activeDocumentId
    if (!autoSave || !previous || previous === activeDocumentId) return
    const document = useCodeStudioStore.getState().documents.find((item) => item.document.id === previous)
    if (document?.dirty) void saveDocumentWithActions(previous)
  }, [activeDocumentId, autoSave]) // eslint-disable-line react-hooks/exhaustive-deps

  // Auto save a tempo: salva quando si smette
  // di scrivere per autoSaveDelayMs. Se un salvataggio è già in corso riprova al prossimo tick
  // invece di sovrapporsi, per non rischiare due scritture con lo stesso diskToken.
  const autoSaveDelayMs = lsp.preferences.autoSaveDelayMs
  useEffect(() => {
    setAutoSaveDelay(autoSaveDelayMs)
    if (!autoSaveDelayMs) return
    setAutoSaveHandler(() => {
      if (useCodeStudioStore.getState().documents.some((item) => item.saving)) {
        scheduleAutoSave()
        return
      }
      void autoSaveRef.current()
    })
    return () => { setAutoSaveHandler(null); cancelAutoSave() }
  }, [autoSaveDelayMs])


  // Doppio Shift apre Search Everywhere solo quando c'è un progetto aperto.
  useEffect(() => {
    if (!activeSessionId) return
    const detect = createDoubleShiftDetector(() => { if (panelActive.current) setSearchEverywhereOpen(true) })
    window.addEventListener('keydown', detect, true)
    return () => window.removeEventListener('keydown', detect, true)
  }, [activeSessionId])

  useEffect(() => {
    const protectDirtyBuffers = (event: BeforeUnloadEvent) => {
      flushBufferRecovery()
      if (!useCodeStudioStore.getState().documents.some((document) => document.dirty)) return
      event.preventDefault()
      event.returnValue = ''
    }
    window.addEventListener('beforeunload', protectDirtyBuffers)
    return () => window.removeEventListener('beforeunload', protectDirtyBuffers)
  }, [])

  // Un solo splitter per i tre pannelli: mouse, frecce da tastiera e doppio click
  // (reset alla dimensione di default) condividono clamp e costanti di lib/codeStudioLayout,
  // le stesse usate dal caricamento del layout salvato.
  const beginResize = useCallback((key: GoIDEPaneSizeKey, direction = 1): ResizeHandleInteraction => {
    const boundsOf = (element: Element | null): PaneBounds => {
      const rect = element?.closest('.grid')?.getBoundingClientRect()
      return {
        width: rect?.width ?? window.innerWidth,
        height: rect?.height ?? window.innerHeight,
        otherWidth: key === 'structureWidth' && store.layout.projectOpen ? store.layout.projectWidth : key === 'projectWidth' && store.layout.structureOpen ? store.layout.structureWidth : 0,
      }
    }
    // Si parte dall'altezza che si vede, che per Fake Run può non essere quella salvata.
    const shownSize = () => key === 'bottomHeight' ? bottomHeightFor(useCodeStudioLspStore.getState().toolWindow, store.layout[key]) : store.layout[key]
    const onMouseDown = (event: ReactMouseEvent<HTMLDivElement>) => {
      event.preventDefault()
      const horizontal = key === 'bottomHeight'
      const start = horizontal ? event.clientY : event.clientX
      const initial = shownSize()
      const bounds = boundsOf(event.currentTarget)
      const onMove = (moveEvent: MouseEvent) => {
        const coordinate = horizontal ? moveEvent.clientY : moveEvent.clientX
        store.updateLayout({ [key]: clampPaneSize(key, initial + (coordinate - start) * direction, bounds) })
      }
      const onUp = () => { window.removeEventListener('mousemove', onMove); window.removeEventListener('mouseup', onUp) }
      window.addEventListener('mousemove', onMove)
      window.addEventListener('mouseup', onUp)
    }
    const onArrow = (delta: number, event: ReactKeyboardEvent<HTMLDivElement>) => {
      store.updateLayout({ [key]: clampPaneSize(key, shownSize() + delta * direction, boundsOf(event.currentTarget)) })
    }
    const onDoubleClick = (event: ReactMouseEvent<HTMLDivElement>) => {
      store.updateLayout({ [key]: clampPaneSize(key, DEFAULT_PANE_SIZES[key], boundsOf(event.currentTarget)) })
    }
    return { onMouseDown, onArrow, onDoubleClick }
  }, [store.updateLayout, store.layout])

  // Prima apertura di una cartella non fidata: un solo popup. Il "sì" è ricordato dal backend;
  // un "no" vale per la sessione, poi si autorizza da Go → Trust Project Tools.
  const trustAsked = useRef(new Set<string>())
  useEffect(() => {
    if (!activeSession || activeSessionTrusted || trustAsked.current.has(activeSession.id)) return
    trustAsked.current.add(activeSession.id)
    const connectionId = connectionOfSession(activeSession.id)
    const host = connectionId ? useRemoteSSHStore.getState().statuses[connectionId]?.label ?? connectionId : null
    void confirm(host ? {
      title: 'Trust this remote folder?',
      message: `Host: ${host}\nRemote root: ${activeSession.project.realPath}\n\nTrusting lets Code Studio run your login shell, find and run tools, build, run, test and debug the project, use Git with the credentials of the server, and open terminals on this server with your user's permissions. A terminal is not limited to this folder. You can still browse and edit files without trusting it.`,
      confirmLabel: 'Trust Folder',
      cancelLabel: 'Browse Only',
    } : trustFolderQuestion(activeSession.project.rootPath)).then((approved) => { if (approved) void authorizeProjectTools(true) })
  }, [activeSession?.id, activeSessionTrusted])

  const tidy = async () => {
    const approved = await confirm({ title: 'Run go mod tidy?', message: `Command: go mod tidy\nWorking directory: ${runDraft.workingDirectory || activeSession?.project.rootPath || ''}\n\nThis may access the network through your configured Go proxy.`, confirmLabel: 'Run tidy' })
    if (approved) await store.startRun('tidy', runRequest(runDraft))
  }

  const authorized = activeSessionTrusted
  const lspStatus = activeSession ? lsp.statusInfo : undefined
  const editorServer = summary.activeLanguage ? serverLanguageForEditor(summary.activeLanguage) : undefined
  const editorServerState = useIdeLanguageServersStore((state) => activeSession && editorServer ? serverEntry(state, activeSession.id, editorServer).state : undefined)
  const commandContext: CodeStudioCommandContext = {
    workspaceUndo: !!workspaceHistory?.undo.length,
    workspaceRedo: !!workspaceHistory?.redo.length,
    hasSession: !!activeSession,
    remoteSession: isRemoteSessionId(activeSession?.id),
    webOnly: !!activeSession && isWebOnlyProject(activeSession.project),
    // Solo con unità non-Go: una cartella libera (nessuna unità) può ancora ospitare sorgenti Go sparsi.
    hasGo: activeSession ? projectProfile(activeSession.project).hasGo || (activeSession.project.units ?? []).length === 0 : undefined,
    languages: store.capabilities?.languages,
    documentCount: summary.documentCount,
    hasClosedDocuments: !!activeSession && (store.closedDocuments[activeSession.id]?.length ?? 0) > 0,
    split: !!activeSession && !!store.splitBySession[activeSession.id],
    lspState: (lspStatus?.state || 'stopped') as CodeStudioCommandContext['lspState'],
    editorServerState,
    goplsAvailable: !!activeSession && !!lsp.goplsInfo?.available,
    formatOnSave: lsp.preferences.formatOnSave,
    importsOnSave: lsp.preferences.organizeImportsOnSave,
    gofumpt: lsp.settings.gofumpt,
    vulncheck: lsp.settings.vulncheck,
    staticcheck: lsp.settings.staticcheck,
    lintOnSave: lsp.preferences.lintOnSave,
    linterAvailable: !!activeSession && !!lsp.linterInfo?.available,
    linting: !!activeSession && lsp.linting,
    authorized,
    buildNeedsGo: needsGoToolchain(activeConfig, !!activeSession && projectProfile(activeSession.project).hasGo),
    toolchainReady: !!toolchain?.available,
    running: workspaceRunIds.length > 0,
    restartable: !!activeExecution && activeExecution.kind !== 'dependency',
    hasEditor: !!summary.activeId && editorMounted,
    activeDocumentDirty: summary.activeDirty,
    sessionDirty: !!activeSession && summary.sessionDirty,
    detached: !!pinnedSessionId,
    ownedElsewhere: !!activeSession && (windows.owners[activeSession.id] ?? 'main') !== windows.context.windowId,
    structureOpen: store.layout.structureOpen,
    bottomOpen: store.layout.bottomOpen,
    showIgnored: !!activeSession && (store.showIgnoredBySession[activeSession.id] ?? false),
    maximized: codeStudioMaximized,
    look,
    lowResources,
    zen,
    editorPrefs: {
      resourceMode: lsp.preferences.resourceMode, editorMode: lsp.preferences.editorMode, previewTab: lsp.preferences.previewTab, stickyScroll: lsp.preferences.stickyScroll, explainCard: lsp.preferences.explainCard, bloodEffect: lsp.preferences.bloodEffect, fontLigatures: lsp.preferences.fontLigatures,
      typeHints: lsp.preferences.typeHints, autoSave: lsp.preferences.autoSave, trimTrailingWhitespace: lsp.preferences.trimTrailingWhitespace,
    },
    projectOpen: store.layout.projectOpen,
    semanticHighlighting: lsp.preferences.semanticHighlighting,
    inlayHints: lsp.preferences.inlayHints,
    semanticTokensSupported: !!lspStatus?.features?.semanticTokens,
    inlayHintsSupported: !!lspStatus?.features?.inlayHints,
    debugState,
    ...navigation,
    ...vcs,
  }
  const commandState: CodeStudioCommandState = {
    availability: (id) => commandAvailability(id, commandContext),
    checked: (id) => commandChecked(id, commandContext),
  }

  availabilityRef.current = (id) => commandAvailability(id, commandContext)

  const runTarget = (target: CodeStudioRunTarget, action: CodeStudioRunTargetAction = 'run') => {
    if (isToolTarget(target)) {
      if (!activeSession) return
      if (action === 'save') return openConfigurations(toolConfigurationDraft(target, activeSession.id))
      if (!commandContext.authorized) return useCodeStudioStore.setState({ error: 'Trust this project to run its Makefile or Dockerfile' })
      const { kind, partial } = toolRunRequest(target, action === 'buildRun' || action === 'build' || action === 'down' ? action : 'run')
      return void store.startRun(kind, partial)
    }
    if (isPythonTarget(target)) {
      if (!activeSession) return
      if (!commandContext.authorized) return useCodeStudioStore.setState({ error: 'Trust this project to run its code' })
      if (action === 'debug') return void useCodeStudioDebugStore.getState().startPython({ sessionId: activeSession.id, kind: 'script', script: target.relativePath, workingDirectory: '' })
      return void store.startRun('script', { language: 'python', target: '.', workingDirectory: '', languageOptions: { script: target.relativePath } })
    }
    if (isRustTestTarget(target)) {
      if (!activeSession) return
      if (!commandContext.authorized) return useCodeStudioStore.setState({ error: 'Trust this project to run its tests' })
      // Debug del test (RS-5.5): cargo test --no-run → CodeLLDB sul filtro --exact del test.
      if (action === 'debug') return void useCodeStudioDebugStore.getState().startRust({ sessionId: activeSession.id, test: target.testPath, testFile: target.relativePath, workingDirectory: target.crateDirectory })
      return void useCodeStudioTestsStore.getState().start({ sessionId: activeSession.id, language: 'rust', workingDirectory: target.crateDirectory, packages: [], run: target.testPath })
    }
    if (isRustTarget(target)) {
      if (!activeSession) return
      if (!commandContext.authorized) return useCodeStudioStore.setState({ error: 'Trust this project to run its code' })
      const cargoTarget = target.source ? { source: target.source } : target.example ? { example: target.example } : target.bin ? { bin: target.bin } : {}
      if (action === 'debug') return void useCodeStudioDebugStore.getState().startRust({ sessionId: activeSession.id, ...cargoTarget, workingDirectory: target.crateDirectory })
      return void store.startRun(target.example ? 'example' : 'bin', { language: 'rust', target: '.', workingDirectory: target.crateDirectory, languageOptions: cargoTarget })
    }
    if (isBloodTarget(target)) {
      if (!activeSession) return
      if (!commandContext.authorized) return useCodeStudioStore.setState({ error: 'Trust this project to run its code' })
      return void store.startRun('command', bloodRunRequest(activeSession.project, target))
    }
    if (isNativeTarget(target)) {
      if (!activeSession) return
      if (!commandContext.authorized) return useCodeStudioStore.setState({ error: 'Trust this project to compile and run its code' })
      return void store.startRun('build-run', { language: 'cpp', target: '.', workingDirectory: target.directory, languageOptions: { source: target.file } })
    }
    if (isJavaTarget(target)) {
      if (!activeSession) return
      if (!commandContext.authorized) return useCodeStudioStore.setState({ error: 'Trust this project to run its code' })
      if (target.kind === 'java-test' && action === 'debug') return void useCodeStudioDebugStore.getState().startJava({ sessionId: activeSession.id, testFile: target.relativePath, testMethod: target.name, workingDirectory: '' })
      if (target.kind === 'java-test') return void useCodeStudioTestsStore.getState().start(javaTestRequest(activeSession.id, activeSession.project, target))
      if (action === 'debug') return void useCodeStudioDebugStore.getState().startJava({ sessionId: activeSession.id, mainClass: target.className, workingDirectory: '' })
      useCodeStudioLspStore.getState().showToolWindow('run')
      return void startJavaMain(activeSession.id, target.relativePath, target.className).catch((error: unknown) => useCodeStudioStore.setState({ error: error instanceof Error ? error.message : String(error) }))
    }
    const goTarget: CodeStudioGoRunTarget = target
    const availability = commandAvailability('run.run', commandContext)
    if (availability !== true) return useCodeStudioStore.setState({ error: availability })
    if (!activeSession) return
    if (action === 'debug') return void useCodeStudioDebugStore.getState().start(debugRequestForTarget(activeSession, goTarget))
    if (target.kind === 'fuzz' && action === 'fuzz') return void store.startRun('test', fuzzRunRequestForTarget(activeSession, goTarget))
    if (target.kind !== 'main') {
      void useCodeStudioTestsStore.getState().start(testRequestForTarget(activeSession, goTarget, action === 'coverage'))
      return
    }
    const command = runCommandFor(target)
    const scope = targetScope(activeSession, goTarget)
    void store.startRun(command.kind, { ...runRequest(runDraft), target: scope.packageTarget, workingDirectory: scope.moduleDirectory })
  }

  // Debug (Shift+F9) usa la configurazione Run attiva: stesso package, argomenti, tag e variabili.
  const configuredDebugRequest = (): GoIDEDebugRequest | null => {
    if (!activeSession) return null
    const request = configuredRequest()
    const debugConfig = activeConfig && (activeConfig.kind === 'package' || activeConfig.kind === 'build') ? activeConfig : null
    const environment = debugConfig?.port ? { ...request.environment, PORT: String(debugConfig.port) } : request.environment
    return { sessionId: activeSession.id, mode: 'debug', target: request.target, workingDirectory: request.workingDirectory, programArguments: request.programArguments, buildTags: request.buildTags, environment, envFile: debugConfig?.envFile ?? '', buildFlags: debugConfig?.debugFlags ?? [] }
  }

  // Debug di una configurazione Java: classe main, JVM remota oppure test/Spring Boot con la porta JDWP aperta.
  const configuredJavaDebugRequest = (): GoIDEJavaDebugRequest | null => {
    const target = activeSession && activeConfig ? javaDebugTargetOf(activeConfig) : null
    return target && activeSession ? { sessionId: activeSession.id, ...target } : null
  }

  // Debug di una configurazione Python: script o modulo con debugpy, senza Delve.
  const configuredPythonDebugRequest = (): GoIDEPythonDebugRequest | null => {
    const target = activeSession && activeConfig ? pythonDebugTargetOf(activeConfig) : null
    return target && activeSession ? { sessionId: activeSession.id, ...target } : null
  }

  // Debug di una configurazione Rust: bin o example Cargo con CodeLLDB, senza Delve.
  const configuredRustDebugRequest = (): GoIDERustDebugRequest | null => {
    const target = activeSession && activeConfig ? rustDebugTargetOf(activeConfig) : null
    return target && activeSession ? { sessionId: activeSession.id, ...target } : null
  }

  // Native executable (C/C++, Objective-C, Zig, Swift) with CodeLLDB, like Rust.
  const configuredNativeDebugRequest = () => {
    const target = activeSession && activeConfig ? nativeDebugTargetOf(activeConfig) : null
    return target && activeSession ? { sessionId: activeSession.id, ...target } : null
  }

  // Debug di una configurazione JS/TS: lo script del package manager (npm run dev) con js-debug.
  const configuredWebDebugRequest = (): GoIDEWebDebugRequest | null => {
    const target = activeSession && activeConfig ? webDebugTargetOf(activeConfig) : null
    return target && activeSession ? { sessionId: activeSession.id, ...target } : null
  }

  const openLanguageServerMenu = () => {
    if (!activeSession) return
    if (lspStatus?.state === 'ready' || lspStatus?.state === 'starting') return setLspLogOpen(true)
    if (commandAvailability('go.lspStart', commandContext) === true) return void lsp.start(activeSession.id)
    if (authorized && !lsp.goplsInfo?.available) return runCommand('go.lspInstall')
    setLspLogOpen(true)
  }

  const withActiveDocument = (action: (document: GoIDEEditorDocument) => void) => {
    const active = currentActiveDocument()
    if (active) action(active)
  }

  const runCommand = (id: CodeStudioCommandId) => {
    const availability = commandAvailability(id, commandContext)
    if (availability !== true) {
      if (/^(run|nav|code|debug)\./.test(id)) useCodeStudioLspStore.setState({ message: availability })
      return
    }
    // Uso recente per il ranking della palette e la sezione "Recent actions": vale per ogni via.
    rememberCommand(id)
    if (isCodeStudioEditorCommand(id)) { runCodeStudioEditorCommand(id); return }
    if (runLanguageCommand(id, activeSession?.id ?? null)) return
    if (runPreviewCommand(id, activeSession?.id ?? null)) return
    if (runJavaCommand(id, activeSession?.id ?? null, currentActiveDocument() ?? null, useCodeStudioCursorStore.getState().line, runTarget)) return
    if (runPythonCommand(id, activeSession?.id ?? null)) return
    if (id === 'rust.attach') return setAttachMode('attach-rust')
    const nextLook = THEME_LOOKS.get(id)
    if (nextLook) return applyLook(nextLook)
    if (runBloodCommand(id, activeSession?.id ?? null)) return
    if (runRustCommand(id, activeSession?.id ?? null)) return
    if (runDeclaredDebuggerCommand(id, activeSession?.id ?? null)) return
    if (runWebCommand(id, activeSession?.id ?? null)) return
    if (runDebugCommand(id, activeSession?.id ?? null, configuredDebugRequest, configuredJavaDebugRequest, configuredPythonDebugRequest, configuredRustDebugRequest, configuredWebDebugRequest, configuredNativeDebugRequest)) return
    if (id === 'file.localHistory') return setLocalHistoryOpen(true)
    if (runVcsCommand(id, activeSession?.id ?? null, currentActiveDocument(), setVcsDialog)) return
    if (runIntegrationCommand(id, currentActiveDocument(), activeCodeStudioEditor(), () => setServicesOpen(true))) return
    if (id === 'debug.attach' || id === 'debug.remote') return setAttachMode(id === 'debug.attach' ? 'attach' : 'remote')
    const toolDialog = goToolDialogFor(id, activeSession)
    if (toolDialog) return setGoTool(toolDialog)
    if (id === 'code.quality') return void setQualityOpen(true)
    if (runNavigationCommand(id, activeSession?.id ?? null, activeCodeStudioEditor(), (mode) => { setLocationsMode(mode); setBookmarksOpen(true) })) return
    switch (id) {
      case 'edit.undoWorkspace': return restoreWorkspaceChange()
      case 'edit.redoWorkspace': return restoreWorkspaceChange(true)
      case 'code.importLiveTemplates': return importLiveTemplates()
      case 'code.exportLiveTemplates': return void exportLiveTemplates()
      case 'file.openProject': return void store.openProject()
      case 'file.newProject': return setCreateOpen(true)
      case 'file.clone': return setCloneOpen(true)
      case 'remote.connect': return void useRemoteSSHStore.getState().show('connect')
      case 'remote.openFolder': return void useRemoteSSHStore.getState().show('browse')
      case 'remote.reconnect': { const id = connectionOfSession(activeSession?.id); return void (id && useRemoteSSHStore.getState().reconnect(id)) }
      case 'remote.disconnect': return void requestRemoteDisconnect(connectionOfSession(activeSession?.id))
      case 'remote.ports': return useCodeStudioLspStore.getState().showToolWindow('ports')
      case 'remote.logs': return void useRemoteSSHStore.getState().show('manage', connectionOfSession(activeSession?.id))
      case 'go.goWork': return setGoWorkOpen(true)
      case 'file.save': return void saveDocumentWithActions()
      case 'file.saveAll': return void saveAllWithActions()
      case 'file.closeEditor': return withActiveDocument((active) => closeFlow.requestCloseDocuments([active]))
      case 'file.closeOthers': return closeFlow.requestCloseDocuments(currentSessionDocuments(activeSession?.id).filter((item) => item.document.id !== summary.activeId && !useCodeStudioStore.getState().pinnedDocuments[item.document.id]))
      case 'file.closeAll': return closeFlow.requestCloseDocuments(currentSessionDocuments(activeSession?.id).filter((item) => !useCodeStudioStore.getState().pinnedDocuments[item.document.id]))
      case 'file.pinTab': return withActiveDocument((active) => store.togglePinned(active.document.id))
      case 'file.reopenClosed': return void store.reopenClosedDocument()
      case 'file.closeProject': return void closeFlow.requestCloseSession()
      case 'window.openInNewWindow': return activeSession ? void useCodeStudioWindowsStore.getState().moveToNewWindow(activeSession.id) : undefined
      case 'window.moveBack': return void closeGoIDESessionWindow(windows.context.windowId)
      case 'view.splitRight': return store.setSplit('right')
      case 'view.splitDown': return store.setSplit('down')
      case 'view.unsplit': return store.setSplit(null)
      case 'view.apiWorkspaceSplit': return void import('@/lib/api-code-link/actions').then((module) => module.restoreApiCodeSplit())
      case 'view.quickOpen': return store.setQuickOpen(true)
      case 'view.themeMore': return openSettingsSection('appearance')
      case 'view.maximize': return toggleCodeStudioMaximized()
      case 'view.maximizeEditor': return store.toggleEditorMaximized()
      case 'view.zenMode': return toggleZen()
      case 'view.toggleProject': return store.updateLayout({ projectOpen: !store.layout.projectOpen })
      case 'view.toggleStructure': return store.updateLayout({ structureOpen: !store.layout.structureOpen })
      case 'view.toggleBottom': return useCodeStudioLspStore.getState().toggleBottomPane()
      case 'view.toggleIgnored': return void store.toggleShowIgnored()
      case 'go.toolchains': return setToolchainOpen(true)
      case 'go.detect': return void store.detectToolchain()
      case 'go.renameModule': return setDependenciesOpen('rename')
      case 'go.dependencies': return setDependenciesOpen(true)
      case 'go.tidy': return void tidy()
      case 'go.trust': return void authorizeProjectTools(!authorized)
      case 'run.run': return activeSession && !activeConfig && !isRemoteSessionId(activeSession.id) && isWebOnlyProject(activeSession.project) ? void goLiveOrConfigure(activeSession.id) : startConfigured('run')
      case 'run.build': return startConfigured('build')
      case 'run.startWorkspace': return startWorkspace()
      case 'run.stopWorkspace': return void Promise.all(workspaceRunIds.map((runId) => store.stopRun(runId)))
      case 'run.cleanWorkspace': return void cleanWorkspace()
      case 'run.runtimeSnapshots': return useSnapshotsDrawer.getState().setOpen(true)
      case 'run.analyzeStartup': return useStartupDrawer.getState().setOpen(true)
      case 'run.openWorkspaceApi': return void (activeSession && openWorkspaceApi(activeSession.id).catch((error) => useCodeStudioLspStore.setState({ message: `Open API failed: ${error instanceof Error ? error.message : String(error)}` })))
      case 'run.openWorkspaceLogs': return void ((activeSession && openWorkspaceLogs(activeSession.id)) || useCodeStudioLspStore.setState({ message: 'No service of this project is running: Start Workspace or Run first.' }))
      case 'run.stop': return void store.stopRun()
      case 'run.restart': return void store.restartRun()
      case 'run.configure': return setConfigureOpen(true)
      case 'run.buildPackage': return void runCodeStudioQuickCommand('build', 'package')
      case 'run.context': {
        const active = useCodeStudioStore.getState().documents.find((item) => item.document.id === activeDocumentId)
        const target = active ? contextRunTarget(active.document.relativePath, active.buffer, useCodeStudioCursorStore.getState().line) : null
        return target ? runTarget(target) : void runCodeStudioQuickCommand('test', 'package')
      }
      case 'run.testPackage': return void runCodeStudioQuickCommand('test', 'package')
      case 'run.testChanged': return void runCodeStudioChangedTests()
      case 'run.benchPackage': return void runCodeStudioBenchmarks('package')
      case 'run.vetPackage': return void runCodeStudioQuickCommand('vet', 'package')
      case 'run.buildAll': return void runCodeStudioQuickCommand('build', 'module')
      case 'run.testAll': return void runCodeStudioQuickCommand('test', 'module')
      case 'run.vetAll': return void runCodeStudioQuickCommand('vet', 'module')
      case 'run.generateAll': return void runCodeStudioQuickCommand('generate', 'module')
      case 'run.install': return void runCodeStudioQuickCommand('install', 'package')
      case 'run.testCoverage': return void runCodeStudioQuickCommand('test', 'package', undefined, { coverage: true })
      case 'run.testRace': return void runCodeStudioQuickCommand('test', 'package', undefined, { race: true })
      case 'run.runRace': return void store.startRun('run', withRaceDetector(configuredRequest()))
      case 'run.rerunFailedTests': return activeSession ? void useCodeStudioTestsStore.getState().rerunFailed(activeSession.id) : undefined
      case 'go.updateAll': return void runModuleDependencyAction('updateall')
      case 'go.updatePatch': return void runModuleDependencyAction('updatepatch')
      case 'go.modDownload': return void runModuleDependencyAction('download')
      case 'go.modVerify': return void runModuleDependencyAction('verify')
      case 'help.shortcuts': return setShortcutsOpen(true)
      case 'file.settings': return setSettingsOpen(true)
      case 'nav.symbol': return setSymbolSearchOpen(true)
      case 'nav.searchEverywhere': return setSearchEverywhereOpen(true)
      case 'go.lspLog': return setLspLogOpen(true)
      case 'go.toolPaths': return setToolPathsOpen(true)
      case 'tools.copilot': return useCopilotStore.getState().setDialogOpen(true)
      case 'tools.extensions': return setExtensionsOpen(true)
      case 'tools.copilotChat':
      case 'tools.claudeChat':
      case 'tools.milkChat':
      case 'tools.aiHub': {
        // L'hub AI riapre l'ultimo provider scelto; i tre comandi restano alias espliciti.
        const pane = id === 'tools.copilotChat' ? 'copilot' : id === 'tools.claudeChat' ? 'claude' : id === 'tools.milkChat' ? 'milk' : useCodeStudioAssistantStore.getState().lastProvider
        useCodeStudioAssistantStore.getState().open(pane)
        return store.updateLayout({ structureOpen: true, structureWidth: Math.max(340, store.layout.structureWidth) })
      }
      case 'tools.reviewAgentChanges': return activeSession ? useAgentReviewStore.getState().open(activeSession.project.realPath) : undefined
      case 'tools.copilotCompletions': return void useCopilotStore.getState().toggleCompletions()
      case 'tools.dependencyGraph': return setDependencyGraphOpen(true)
      case 'tools.installer': return setInstallerOpen(true)
      case 'tools.adrLinks': return setADRLinksOpen(true)
      case 'tools.runtimeEnrichment': return setRuntimeEnrichmentOpen(true)
    }
  }
  // The switch returns whatever the handler returns; the ref only needs a void call.
  runCommandRef.current = (id) => { void runCommand(id) }

  const openRealPaths = new Set(localSessions(store.sessions).map((session) => session.project.realPath))
  const recentNotOpen = store.recentProjects.filter((project) => !openRealPaths.has(project.realPath))
  const mainMenu = <CodeStudioMenuBar state={commandState} languageContext={() => ({ activeLanguageId: summary.activeLanguage ? ideLanguageForEditor(summary.activeLanguage)?.id : undefined, units: workspaceSessions.flatMap((session) => session.project.units ?? []), registered: store.capabilities?.languages })} recentProjects={store.recentProjects} openProjectPaths={localSessions(workspaceSessions).map((session) => session.project.realPath)} onCommand={runCommand} onOpenRecent={(path) => void store.openProject(path)} />
  const menuBar = <div role="toolbar" aria-label="Code Studio toolbar" {...titlebar.props} className={`flex h-12 shrink-0 items-center gap-1 pl-2 ${titlebar.active ? 'code-studio-titlebar' : 'pr-2'}`}>{mainMenu}<span className="flex-1" /><CodeStudioWorkspaceSwitcher /><CodeStudioWindowControls /></div>
  const sharedDialogs = <><CreateProjectDialog open={createOpen} onClose={() => setCreateOpen(false)} /><CodeStudioCloneDialog open={cloneOpen} onClose={() => setCloneOpen(false)} /><CodeStudioShortcutsDialog open={shortcutsOpen} onClose={() => setShortcutsOpen(false)} /><CodeStudioSettingsDialog open={settingsOpen} sessionId={store.activeSessionId} onCommand={runCommandStable} onClose={() => setSettingsOpen(false)} /></>

  // Gli errori della finestra e dello store sono toast con la X, non barre rosse che spingono l'editor.
  useErrorToast(store.error, store.clearError, errorActions(store.error ?? '', store.activeSessionId))
  useErrorToast(windows.error, windows.clearError)
  // I messaggi informativi del Code Studio (lsp.message) diventano toast: il rendering è dell'host
  // condiviso montato nel root della webview (ToastStack), qui resta solo il forwarder.
  useEffect(() => {
    const forward = (message: string | null) => {
      if (!message) return
      useStudioToastStore.getState().push(message, 'info')
      useCodeStudioLspStore.getState().clearMessage()
    }
    forward(useCodeStudioLspStore.getState().message)
    return useCodeStudioLspStore.subscribe((state) => forward(state.message))
  }, [])
  if (!activeSession && pinnedSessionId && store.initialized) {
    return <div className="code-studio-root flex min-h-0 flex-1 flex-col">{menuBar}<CodeStudioElsewhere mode="closed" projectName="" onClose={() => void closeGoIDESessionWindow(windows.context.windowId)} /></div>
  }
  if (activeSession && (windows.owners[activeSession.id] ?? 'main') !== windows.context.windowId) {
    return (
      <div className="code-studio-root flex min-h-0 flex-1 flex-col text-text-1">
        <CodeStudioToolbar mainMenu={mainMenu} trailing={<CodeStudioWorkspaceSwitcher />} onSearchEverywhere={() => runCommand('nav.searchEverywhere')} onDebug={() => runCommand('debug.debug')} onTest={() => { const target = configurationTestTarget(activeSession.project, activeConfig); if (target) void useCodeStudioTestsStore.getState().start({ sessionId: activeSession.id, language: target.language, workingDirectory: target.workingDirectory, packages: target.packages }) }} recentProjects={recentNotOpen} onOpenRecent={(path) => void store.openProject(path)} runConfigurations={runConfigurations} activeConfigId={activeConfigId} onSelectConfiguration={(id) => store.selectRunConfiguration(id)} sessions={workspaceSessions} activeSession={activeSession} activeExecution={activeExecution} toolchain={toolchain} loading={store.loading} onSelect={(id) => void store.selectSession(id)} onOpenProject={() => void store.openProject()} onCreateProject={() => setCreateOpen(true)} onClone={() => setCloneOpen(true)} onDetectToolchain={() => void store.detectToolchain()} onToolchainSettings={() => setToolchainOpen(true)} onDependencies={() => setDependenciesOpen(true)} onConfigure={() => setConfigureOpen(true)} onBuild={() => runCommand('run.build')} onRun={() => runCommand('run.run')} onTidy={() => void tidy()} onStop={() => void store.stopRun()} onClose={() => void useCodeStudioWindowsStore.getState().bringBack(activeSession.id)} />
        <CodeStudioElsewhere mode="elsewhere" projectName={activeSession.project.name} onFocus={() => void useCodeStudioWindowsStore.getState().focusOwner(activeSession.id)} onBringBack={() => void useCodeStudioWindowsStore.getState().bringBack(activeSession.id)} />
        {sharedDialogs}
      </div>
    )
  }

  if (!activeSession) {
    return <div className="code-studio-root flex min-h-0 flex-1 flex-col">{menuBar}<CodeStudioEmptyState loading={store.loading} recentProjects={store.recentProjects} onOpenProject={() => void store.openProject()} onCreateProject={() => setCreateOpen(true)} onClone={() => setCloneOpen(true)} onOpenRecent={(path) => void store.openProject(path)} onRemoveRecent={(path) => void store.removeRecentProject(path)} />{sharedDialogs}</div>
  }

  return (
    <div className="code-studio-root flex min-h-0 flex-1 flex-col text-text-1">
      {!zen && <CodeStudioToolbar mainMenu={mainMenu} trailing={<CodeStudioWorkspaceSwitcher />} onSearchEverywhere={() => runCommand('nav.searchEverywhere')} onDebug={() => runCommand('debug.debug')} onTest={() => { const target = configurationTestTarget(activeSession.project, activeConfig); if (target) void useCodeStudioTestsStore.getState().start({ sessionId: activeSession.id, language: target.language, workingDirectory: target.workingDirectory, packages: target.packages }) }} activeLanguage={summary.activeLanguage ?? undefined} extra={<CodeStudioBranchWidget sessionId={activeSession.id} onCommit={() => setVcsDialog('commit')} />} maximized={codeStudioMaximized} onToggleMaximize={toggleCodeStudioMaximized} recentProjects={recentNotOpen} onOpenRecent={(path) => void store.openProject(path)} runConfigurations={runConfigurations} activeConfigId={activeConfigId} onSelectConfiguration={(id) => store.selectRunConfiguration(id)} sessions={workspaceSessions} activeSession={activeSession} activeExecution={activeExecution} toolchain={toolchain} loading={store.loading} onSelect={(id) => void store.selectSession(id)} onOpenProject={() => void store.openProject()} onCreateProject={() => setCreateOpen(true)} onClone={() => setCloneOpen(true)} onDetectToolchain={() => void store.detectToolchain()} onToolchainSettings={() => setToolchainOpen(true)} onDependencies={() => setDependenciesOpen(true)} onConfigure={() => setConfigureOpen(true)} onBuild={() => runCommand('run.build')} onRun={() => runCommand('run.run')} onTidy={() => void tidy()} onStop={() => void store.stopRun()} onClose={() => void closeFlow.requestCloseSession()} />}
      {!zen && <CodeStudioWorkspaceBar goSessionId={activeSession.id} />}
      <CodeStudioBloodRun sessionId={activeSession.id} />
      <CodeStudioSnapshots sessionId={activeSession.id} />
      <CodeStudioStartupAnalyzer sessionId={activeSession.id} />
      <CodeStudioRecoveryBanner sessionId={activeSession.id} />
      <CodeStudioCrashRecoveryDialog sessionId={activeSession.id} />
      <CodeStudioWorkspace session={activeSession} {...store.layout} zen={zen} onProjectResize={beginResize('projectWidth')} onStructureResize={beginResize('structureWidth', -1)} onBottomResize={beginResize('bottomHeight', -1)} onCursor={setCursor} onRequestCloseDocument={closeFlow.requestCloseDocuments} onRunTarget={(target, anchor) => setRunTargetMenu({ target, ...anchor })} onBookmarks={() => setBookmarksOpen(true)} onDependencies={() => setDependenciesOpen(true)} onCommand={runCommandStable} />
      {runTargetMenu && <CodeStudioRunTargetMenu {...runTargetMenu} onAction={runTarget} onClose={() => setRunTargetMenu(null)} />}
      <CodeStudioRunTargetPicker
        open={!!runTargetChoice}
        targets={runTargetChoice?.targets ?? []}
        onClose={() => setRunTargetChoice(null)}
        onChoose={(target) => {
          const kind = runTargetChoice?.kind ?? 'run'
          setRunTargetChoice(null)
          void startDiscoveredTarget(target, kind)
        }}
      />
      {zen ? <ZenExit onExit={toggleZen} /> : <CodeStudioStatusBar session={activeSession} toolchain={toolchain} documentInfo={summary.activeId ? { id: summary.activeId, relativePath: summary.activePath ?? '', language: summary.activeLanguage ?? '', readOnly: summary.activeReadOnly, lineEnding: summary.activeLineEnding ?? 'LF' } : null} execution={activeExecution} onLanguageServer={openLanguageServerMenu} onLinter={() => runCommand(commandAvailability('code.lint', commandContext) === true ? 'code.lint' : 'go.toolPaths')} onSetAuthorization={(allowed) => void authorizeProjectTools(allowed)} onManageToolchains={() => setToolchainOpen(true)} />}
      <CodeStudioQuickOpen />
      <CodeStudioFilePicker />
      <CodeStudioCaretPopup />
      <CodeStudioInlineAssistantPopup />
      <CodeStudioHierarchyDialog />
      <CodeStudioGoWorkDialog open={goWorkOpen} sessionId={activeSession.id} onClose={() => setGoWorkOpen(false)} />
      <CodeStudioGenerateMenu />
      <CodeStudioImplementInterfaceDialog />
      <CodeStudioChangeSignatureDialog />
      <CodeStudioMoveSymbolDialog />
      <CodeStudioSpringEndpoints />
      <CodeStudioJavaJdk />
      <CodeStudioPythonInterpreter />
      <CodeStudioRustToolchain />
      <CodeStudioBloodToolchain />
      <CodeStudioRustTree />
      <CodeStudioCargoDependencies />
      <CodeStudioRustEnvironment />
      <CodeStudioJavaTree />
      <CodeStudioJavaOsgi />
      <CodeStudioFlowExplorer />
      <CodeStudioJavaJvm />
      <CodeStudioSpringGraph />
      <CodeStudioCamelRoutes />
      <CodeStudioCamelDebug />
      {sharedDialogs}
      {store.activeSessionId && <CodeStudioRunConfigurations open={configureOpen} sessionId={store.activeSessionId} initialDraft={configDraft} onClose={() => { setConfigureOpen(false); setConfigDraft(null) }} />}
      <CodeStudioSecretsPrompt
        open={!!pendingSecrets}
        configurationName={pendingSecrets?.config.name ?? ''}
        keys={pendingSecrets?.keys ?? []}
        onCancel={() => setPendingSecrets(null)}
        onSubmit={(secrets) => {
          const config = pendingSecrets?.config
          setPendingSecrets(null)
          if (config) void store.startConfiguredRun(config.id, secrets)
        }}
      />
      <ToolchainDialog open={toolchainOpen} onClose={() => setToolchainOpen(false)} onRunCommand={runCommand} />
      <CodeStudioDependencies open={!!dependenciesOpen} renameModule={dependenciesOpen === 'rename'} session={activeSession} onClose={() => setDependenciesOpen(false)} />
      <CodeStudioExtensionsDialog open={extensionsOpen} sessionId={activeSession.id} onClose={() => setExtensionsOpen(false)} />
      <CodeStudioDependencyGraph open={dependencyGraphOpen} session={activeSession} onClose={() => setDependencyGraphOpen(false)} />
      <CodeStudioInstaller open={installerOpen} sessionId={activeSession.id} trusted={activeSessionTrusted} onClose={() => setInstallerOpen(false)} />
      <CodeStudioADRLinks open={adrLinksOpen} sessionId={activeSession.id} onClose={() => setADRLinksOpen(false)} />
      <CodeStudioRuntimeEnrichment open={runtimeEnrichmentOpen} session={activeSession} onClose={() => setRuntimeEnrichmentOpen(false)} />
      <CodeStudioSearchEverywhere open={searchEverywhereOpen} sessionId={activeSession.id} availability={(id) => commandAvailability(id, commandContext)} onCommand={runCommand} onClose={() => setSearchEverywhereOpen(false)} />
      <CodeStudioCommitDialog sessionId={activeSession.id} open={vcsDialog === 'commit'} onClose={() => setVcsDialog(null)} onResolveConflicts={() => setVcsDialog('conflicts')} />
      {vcsDialog === 'conflicts' && vcs.vcsRepoRoot && (
        <ConflictResolverDialog
          repoPath={vcs.vcsRepoRoot}
          operation=""
          initialConflicts={[]}
          onResolved={() => { setVcsDialog(null); void useCodeStudioVCSStore.getState().refreshStatus(activeSession.id) }}
          onClose={() => { setVcsDialog(null); void useCodeStudioVCSStore.getState().refreshStatus(activeSession.id) }}
        />
      )}
      <CodeStudioProjectServicesDialog sessionId={activeSession.id} projectName={activeSession.project.name} open={servicesOpen} onClose={() => setServicesOpen(false)} />
      {(vcsDialog === 'history' || vcsDialog === 'lineHistory') && <Suspense fallback={null}><CodeStudioGitHistoryDialog document={currentActiveDocument()} open lines={vcsDialog === 'lineHistory'} onClose={() => setVcsDialog(null)} /></Suspense>}
      <CodeStudioHunkPopup />
      <CodeStudioBreakpointPopover />
      <CodeStudioBreakpointsDialog sessionId={activeSession.id} />
      {localHistoryOpen && <Suspense fallback={null}><CodeStudioLocalHistoryDialog document={currentActiveDocument()} open onClose={() => setLocalHistoryOpen(false)} /></Suspense>}
      <CodeStudioCopilotDialog projectRoot={localRoot} projectName={activeSession.project.name} />
      <CodeStudioMilkDialog />
      <CodeStudioClaudeDialog />
      <CodeStudioAgentReviewDialog />
      <CodeStudioAttachDialog sessionId={activeSession.id} mode={attachMode} onClose={() => setAttachMode(null)} />
      <CodeStudioGoToolDialog sessionId={activeSession.id} state={goTool} onClose={() => setGoTool(null)} />
      <CodeStudioQualityDialog session={activeSession} open={qualityOpen} onClose={() => setQualityOpen(false)} />
      <CodeStudioBookmarksDialog open={bookmarksOpen} sessionId={activeSession.id} mode={locationsMode} onClose={() => { setBookmarksOpen(false); setLocationsMode('bookmarks') }} />
      <CodeStudioSymbolSearch open={symbolSearchOpen} sessionId={activeSession.id} onClose={() => setSymbolSearchOpen(false)} />
      <CodeStudioRenameDialog />
      <CodeStudioChangePreviewDialog />
      <CodeStudioToolPathsDialog open={toolPathsOpen} sessionId={activeSession.id} onClose={() => setToolPathsOpen(false)} />
      <CodeStudioLanguageServerLog open={lspLogOpen} sessionId={activeSession.id} onClose={() => setLspLogOpen(false)} />
      {!zen && <CodeStudioActivityBar session={activeSession} onOpenLog={() => setLspLogOpen(true)} />}
      <UnsavedChangesDialog open={!!closeFlow.pending} documents={closeFlow.pending?.documents ?? []} onSave={() => closeFlow.settle(true)} onDiscard={() => closeFlow.settle(false)} onCancel={closeFlow.cancel} />
    </div>
  )
}






