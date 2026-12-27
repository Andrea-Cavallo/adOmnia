import { reportWorkspaceInteractive } from '@/lib/startupPerformance'
import React, { useState, useEffect, useCallback, useMemo, useRef, Suspense } from 'react'
import { Plus, Send } from 'lucide-react'
import { useAppStore, type RailItem } from '@/stores/app'
import { useTabsStore } from '@/stores/tabs'
import { useCollectionsStore } from '@/stores/collections'
import { useEnvironmentsStore } from '@/stores/environments'
import { useSettingsStore } from '@/stores/settings'
import { Composer } from '@/components/composer/Composer'
import { ApiToolsBar } from '@/components/collections/ApiToolsBar'
import { ResponsePanel } from '@/components/response/ResponsePanel'
import { TabBar } from '@/components/layout/TabBar'
import { REQUEST_DRAG_TYPE } from '@/lib/collectionMoves'
import { openDroppedRequests } from '@/components/collections/useTreeInteraction'
import { LoadTestDrawer } from '@/components/loadtest/LoadTestDrawer'
import { executeRequest } from '@/lib/executeRequest'
import { uid, type EnvVariable, type RequestItem, type Tab } from '@/lib/types'
import type { TabViewState } from '@/stores/tabs'
import { safeSetItem } from '@/lib/safeLocalStorage'
import { ResizeHandle } from '@/components/ui/ResizeHandle'
import { cn } from '@/lib/utils'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { RequestValidationDialog } from '@/components/composer/RequestValidationDialog'
import { ParallelSendPanel } from '@/components/collections/ParallelSendPanel'
import { validateRequestParams, type RequestParamIssue } from '@/lib/requestParamValidation'
import { appendMockEndpoints, createMockEndpointFromRequest } from '@/lib/mockEndpointStore'
import { DropToast } from '@/components/layout/DropToast'
import type { DropFeedback } from '@/hooks/useFileDrop'
import { useUiTranslation } from '@/lib/uiI18n'
import { DetachRequest } from '@/wailsjs/go/main/App'
import { EventsOn } from '@/wailsjs/runtime/runtime'
import { useWorkspaceHydration } from '@/hooks/useWorkspaceHydration'
import { useFlowRecorderStore } from '@/stores/flowRecorder'
import { createRecordedFlowDefinition, saveFlowDefinitions } from '@/lib/flowStorage'
import { usePanelActiveRef } from '@/components/layout/PanelActivity'
import { finishLiveSend, liveVars, prepareLiveSend } from '@/lib/devsession/liveRequest'
import { prepareDebugRequest } from '@/lib/devsession/debugRequest'
import { showEntityNotice } from '@/lib/entities/notice'
import { useDevSessionStore } from '@/stores/devSession'
import { LiveResponseFrame } from '@/components/devsession/LiveResponseFrame'
import { LiveRequestStrip } from '@/components/devsession/LiveRequestStrip'
import { WebSocketRequestBar } from '@/components/websocket/WebSocketRequestBar'
import { WebSocketComposer } from '@/components/websocket/WebSocketComposer'
import { WebSocketMessagesPanel } from '@/components/websocket/WebSocketMessagesPanel'
import { useWsConnections } from '@/stores/websocketConnections'
import { activeMessage, isWebSocketRequest, messageMode } from '@/lib/websocket/wsRequest'
import { migrateLegacyWebSocketTab, openWebSocketUrl } from '@/lib/websocket/openWebSocketTab'
import { moduleOfRail } from '@/lib/protocolModules'
import { GrpcRequestBar } from '@/components/grpc/GrpcRequestBar'
import { GrpcComposer } from '@/components/grpc/GrpcComposer'
import { GrpcStreamPanel } from '@/components/grpc/GrpcStreamPanel'
import { grpcSettings, isGrpcRequest } from '@/lib/grpc/grpcRequest'
import { findMethod, rpcKind, type GrpcRpcKind } from '@/lib/grpc/grpcSchema'
import { migrateLegacyGrpcTabs, openGrpcContract, openGrpcService } from '@/lib/grpc/openGrpcTab'
import { grpcDescriptorsOf } from '@/stores/grpcDescriptors'
import { useGrpcStreams } from '@/stores/grpcStreams'
import { WEBSOCKET_HANDOFF_INTENT, useEntityHandoff } from '@/lib/entities/dispatch'

import { ActiveRequestBar } from './ActiveRequestBar'
import { PanelSkeleton } from './mainAreaChrome'
import { ProtocolModuleEmpty, inProtocolModule, openModuleTab } from './protocolModuleEmpty'
import { COMPOSER_HEIGHT_KEY, COMPOSER_WIDTH_KEY, COMPOSER_WIDTH_MIN, clampComposerHeight, clampComposerWidth, loadComposerHeight, loadComposerWidth, loadRequestResponseLayout, type RequestResponseLayout } from './requestWorkspaceLayout'
import { JsonViewerPanel, ApiDocsPanel, WelcomePanel, AiStudioPanel } from './lazyPanels'

type PendingClose =
  | { kind: 'single'; tabId: string }
  | { kind: 'right'; tabId: string }
  | { kind: 'left'; tabId: string }
  | { kind: 'all'; tabId: string }
// ─── RequestWorkspace ─────────────────────────────────────────────────────────

export type RequestWorkspaceProps = {
  /** A native detached window owns exactly one existing tab. */
  standaloneTabId?: string
  /** A split detached window renders just one half of the request workflow. */
  standalonePane?: 'request' | 'response'
  /**
   * The rail this workspace is mounted for: the API workspace, WebSocket and gRPC are kept alive side by side,
   * so each one must know its own module instead of reading the active rail.
   */
  rail?: RailItem
}

export type RequestWindowSession = {
  tabId: string
  snapshot: string
}

export type RequestWindowSnapshot = {
  tab: Tab
  viewState?: TabViewState
  environmentId?: string | null
}

/** Renders a rail tool inside the tab workspace instead of the request UI. */
export function ToolTabPane({ tab }: { tab: Tab }) {
  const closeTab = useTabsStore((s) => s.closeTab)
  const updateRequest = useTabsStore((s) => s.updateRequest)
  const markClean = useTabsStore((s) => s.markClean)
  if (tab.tool === 'performance') {
    // The lab edits its own copy of the request: it never asks to be saved into the collection.
    const change = (request: RequestItem) => { updateRequest(tab.id, request); markClean(tab.id) }
    return (
      <div className="flex-1 min-h-0 flex flex-col overflow-hidden">
        <LoadTestDrawer key={tab.id} request={tab.request} collectionId={tab.collectionId} onRequestChange={change} onClose={() => closeTab(tab.id)} />
      </div>
    )
  }
  return (
    <div className="flex-1 min-h-0 flex flex-col overflow-hidden">
      <Suspense fallback={<PanelSkeleton />}>
        {tab.tool === 'jsonviewer' ? <JsonViewerPanel /> : tab.tool === 'ai' ? <AiStudioPanel /> : <ApiDocsPanel />}
      </Suspense>
    </div>
  )
}

/** Segnaposto della Hub col fondo della finestra, finché il suo chunk non arriva. */
export function HubPanel() {
  return <Suspense fallback={<div className="h-full bg-surface-0" />}><WelcomePanel /></Suspense>
}

export function RequestWorkspace({ standaloneTabId, standalonePane, rail = 'collections' }: RequestWorkspaceProps) {
  const panelActive = usePanelActiveRef()
  const workspaceHydrated = useWorkspaceHydration()
  useEffect(() => {
    if (!workspaceHydrated || standaloneTabId) return
    let painted = 0
    const committed = requestAnimationFrame(() => {
      painted = requestAnimationFrame(() => {
        if (panelActive.current) reportWorkspaceInteractive()
      })
    })
    return () => { cancelAnimationFrame(committed); cancelAnimationFrame(painted) }
  }, [workspaceHydrated, standaloneTabId, panelActive])
  const tr = useUiTranslation()
  const allTabs = useTabsStore((s) => s.tabs)
  const selectedTabId = useTabsStore((s) => s.activeTabId)
  const setActiveTab = useTabsStore((s) => s.setActiveTab)
  const closeTab = useTabsStore((s) => s.closeTab)
  const closeRequestTabs = useTabsStore((s) => s.closeRequestTabs)
  const closeTabsToRight = useTabsStore((s) => s.closeTabsToRight)
  const closeTabsToLeft = useTabsStore((s) => s.closeTabsToLeft)
  const closeAllTabs = useTabsStore((s) => s.closeAllTabs)
  const reorderTab = useTabsStore((s) => s.reorderTab)
  const newTab = useTabsStore((s) => s.newTab)
  const duplicateTab = useTabsStore((s) => s.duplicateTab)
  const togglePinned = useTabsStore((s) => s.togglePinned)
  const updateRequest = useTabsStore((s) => s.updateRequest)
  const setLoading = useTabsStore((s) => s.setLoading)
  const setResponse = useTabsStore((s) => s.setResponse)
  const markClean = useTabsStore((s) => s.markClean)
  const updateViewState = useTabsStore((s) => s.updateViewState)
  const detachedTabIds = useTabsStore((s) => s.detachedTabIds)
  const setDetached = useTabsStore((s) => s.setDetached)
  const replaceTabSnapshot = useTabsStore((s) => s.replaceTabSnapshot)
  const updateCollectionRequest = useCollectionsStore((s) => s.updateRequest)
  const deleteCollectionNode = useCollectionsStore((s) => s.deleteNode)
  const collections = useCollectionsStore((s) => s.collections)
  const activeWorkspaceId = useCollectionsStore((s) => s.activeWorkspaceId)
  const tabs = useMemo(
    () => standaloneTabId
      ? allTabs.filter((tab) => tab.id === standaloneTabId)
      : allTabs.filter((tab) => (tab.workspaceId ?? activeWorkspaceId) === activeWorkspaceId && !detachedTabIds[tab.id]),
    [activeWorkspaceId, allTabs, detachedTabIds, standaloneTabId],
  )
  // A protocol module (WebSocket, gRPC) has its own tab strip with only its own
  // items, while the API workspace holds every other tab.
  const activeRail = useAppStore((s) => s.activeRail)
  const protocolModule = standaloneTabId ? null : moduleOfRail(rail)
  const moduleTabs = useMemo(
    () => (standaloneTabId ? tabs : tabs.filter((tab) => inProtocolModule(tab, protocolModule))),
    [standaloneTabId, tabs, protocolModule],
  )
  const activeTabId = standaloneTabId ?? (moduleTabs.some((tab) => tab.id === selectedTabId)
    ? selectedTabId
    : moduleTabs[moduleTabs.length - 1]?.id ?? null)
  // Switching module brings its own last tab forward, so shortcuts never act on
  // a tab the visible strip does not contain.
  useEffect(() => {
    // Only the workspace in front picks the tab: the hidden ones would fight over the selection.
    if (standaloneTabId || !workspaceHydrated || activeRail !== rail) return
    if (moduleTabs.some((tab) => tab.id === selectedTabId)) return
    const next = moduleTabs[moduleTabs.length - 1]
    if (next) setActiveTab(next.id)
  }, [activeRail, rail, moduleTabs, selectedTabId, setActiveTab, standaloneTabId, workspaceHydrated])
  // The old WebSocket panel's saved connection becomes a tab the first time the
  // module opens with nothing of its own.
  useEffect(() => {
    if (!protocolModule || !workspaceHydrated || moduleTabs.length > 0) return
    if (protocolModule === 'websocket') migrateLegacyWebSocketTab()
    else migrateLegacyGrpcTabs()
  }, [protocolModule, workspaceHydrated, moduleTabs.length])
  // A .proto dropped on the app lands here: it becomes a call described by that file.
  const pendingFileImport = useAppStore((s) => s.pendingFileImport)
  useEffect(() => {
    if (protocolModule !== 'grpc' || !workspaceHydrated || pendingFileImport?.kind !== 'proto') return
    const routed = useAppStore.getState().consumeFileImport('proto')
    if (routed?.kind === 'proto') openGrpcContract({ text: routed.text, name: routed.name })
  }, [protocolModule, workspaceHydrated, pendingFileImport])
  const confirmBeforeClosingDirtyTabs = useSettingsStore((s) => s.settings.general.confirmBeforeClosingDirtyTabs)

  const environments = useEnvironmentsStore((s) => s.environments)
  const activeEnvId = useEnvironmentsStore((s) => s.activeEnvId)
  const setActiveEnv = useEnvironmentsStore((s) => s.setActiveEnv)
  const updateVariables = useEnvironmentsStore((s) => s.updateVariables)
  const getResolvedVars = useEnvironmentsStore((s) => s.getResolvedVars)
  const setActiveRail = useAppStore((s) => s.setActiveRail)
  const recording = useFlowRecorderStore((s) => s.recording)
  const recordedCalls = useFlowRecorderStore((s) => s.calls)
  const startRecording = useFlowRecorderStore((s) => s.start)
  const stopRecording = useFlowRecorderStore((s) => s.stop)
  const cancelRecording = useFlowRecorderStore((s) => s.cancel)
  const takeRecording = useFlowRecorderStore((s) => s.take)

  const openPerformanceTab = useTabsStore((s) => s.openPerformanceTab)
  // The Performance Lab of an API opens in its own tab, next to the request it tests.
  const openPerformanceLab = useCallback(() => {
    const tab = useTabsStore.getState().tabs.find((t) => t.id === useTabsStore.getState().activeTabId)
    if (tab && !tab.tool) openPerformanceTab(tab.request, tab.collectionId)
  }, [openPerformanceTab])
  useEffect(() => {
    // "Load test" from the collection tree's context menu (the request tab is already active).
    document.addEventListener('adomnia:open-load-test', openPerformanceLab)
    return () => document.removeEventListener('adomnia:open-load-test', openPerformanceLab)
  }, [openPerformanceLab])
  // Hidden fan-out: opened only by Ctrl+Shift+Enter, never by a visible control.
  const [parallelOpen, setParallelOpen] = useState(false)
  const [recordName, setRecordName] = useState('')
  const [recordSaveOpen, setRecordSaveOpen] = useState(false)
  const [recordSaving, setRecordSaving] = useState(false)
  const [recordSaveError, setRecordSaveError] = useState('')
  const recordNameRef = useRef<HTMLInputElement>(null)
  // La finestra di salvataggio può aprirsi da più punti: il focus sul nome lo diamo qui.
  useEffect(() => {
    if (recordSaveOpen) recordNameRef.current?.focus()
  }, [recordSaveOpen])
  const [pendingClose, setPendingClose] = useState<PendingClose | null>(null)
  const [mockFeedback, setMockFeedback] = useState<DropFeedback | null>(null)
  const sendAbortRef = useRef<AbortController | null>(null)
  const [apiToolsOpen, setApiToolsOpen] = useState(() => {
    try { return localStorage.getItem('adomnia.apiToolsOpen') === '1' } catch { return false }
  })
  // Beside the code the request stays minimal: the tools row (redirects, timeout, cURL…) starts closed and
  // its toggle there does not change the full-screen preference.
  const splitView = useAppStore((s) => s.splitView)
  const [splitToolsOpen, setSplitToolsOpen] = useState(false)
  const toolsOpen = splitView ? splitToolsOpen : apiToolsOpen
  const toggleApiTools = useCallback(() => {
    if (useAppStore.getState().splitView) return setSplitToolsOpen((v) => !v)
    setApiToolsOpen((v) => {
      const next = !v
      try { localStorage.setItem('adomnia.apiToolsOpen', next ? '1' : '0') } catch { /* ignore */ }
      return next
    })
  }, [])

  const detachTab = useCallback(async (tabId: string) => {
    const tab = useTabsStore.getState().tabs.find((candidate) => candidate.id === tabId)
    if (!tab || detachedTabIds[tabId]) return
    const snapshot = JSON.stringify({
      tab,
      viewState: useTabsStore.getState().getViewState(tabId),
      environmentId: useEnvironmentsStore.getState().activeEnvId,
    })
    await DetachRequest(tabId, snapshot, tab.request.name || tab.request.url || tr('API Request'))
    setDetached(tabId, true)
    if (useTabsStore.getState().activeTabId === tabId) {
      const nextTab = moduleTabs.find((candidate) => candidate.id !== tabId && !detachedTabIds[candidate.id])
      if (nextTab) setActiveTab(nextTab.id)
    }
  }, [detachedTabIds, moduleTabs, setActiveTab, setDetached, tr])

  // The main window remains the coordinator while a native request window is
  // open. It receives fresh snapshots and restores the same tab on attach or
  // native close, without creating a second request model.
  useEffect(() => {
    if (standaloneTabId) return
    const applySnapshot = (value: unknown, restoreToMain: boolean) => {
      const session = value as RequestWindowSession
      if (!session?.tabId || typeof session.snapshot !== 'string') return
      try {
        const snapshot = JSON.parse(session.snapshot) as RequestWindowSnapshot
        if (!snapshot?.tab?.id) return
        replaceTabSnapshot(snapshot.tab, snapshot.viewState)
        if (restoreToMain) {
          if ('environmentId' in snapshot) setActiveEnv(snapshot.environmentId ?? null)
          setDetached(session.tabId, false)
          setActiveTab(session.tabId)
        }
      } catch {
        // An invalid detached snapshot must not disturb the main workspace.
      }
    }
    const offUpdated = EventsOn('request-window:updated', (value) => applySnapshot(value, false))
    const offAttached = EventsOn('request-window:attached', (value) => applySnapshot(value, true))
    return () => {
      offUpdated()
      offAttached()
    }
  }, [replaceTabSnapshot, setActiveEnv, setActiveTab, setDetached, standaloneTabId])
  const [paramIssues, setParamIssues] = useState<RequestParamIssue[]>([])
  const [deleteRequestTarget, setDeleteRequestTarget] = useState<{
    requestId: string
    collectionId?: string
    name: string
  } | null>(null)
  const composerScrollRef = useRef<HTMLDivElement>(null)

  // ── Resizable horizontal split: Composer (left) | drag | Response (right) ──
  const [preferredLayout] = useState<RequestResponseLayout>(loadRequestResponseLayout)
  const [compact, setCompact] = useState(false)
  const observeSplit = useCallback((element: HTMLDivElement | null) => {
    if (!element || rail !== 'collections') return
    const resize = new ResizeObserver(([entry]) => setCompact(entry.contentRect.width < 660))
    resize.observe(element)
    return () => resize.disconnect()
  }, [rail])
  const requestResponseLayout = compact ? 'vertical' : preferredLayout
  const [composerWidth, setComposerWidth] = useState(() => {
    const saved = loadComposerWidth()
    if (saved !== null || rail === 'collections') return saved
    const width = window.innerWidth
    return Math.round(width * (width < 1180 ? 0.54 : width < 1440 ? 0.60 : 0.66))
  })
  const [composerHeight, setComposerHeight] = useState<number>(loadComposerHeight)
  const dragRef = useRef<{ startX: number; startY: number; startSize: number } | null>(null)
  const isDraggingRef = useRef(false)

  const handleResizeMouseDown = useCallback((e: React.MouseEvent) => {
    e.preventDefault()
    dragRef.current = {
      startX: e.clientX,
      startY: e.clientY,
      startSize: requestResponseLayout === 'horizontal' ? (composerScrollRef.current?.offsetWidth ?? COMPOSER_WIDTH_MIN) : (composerScrollRef.current?.offsetHeight ?? composerHeight),
    }
    isDraggingRef.current = true

    const handleMove = (me: MouseEvent) => {
      if (!dragRef.current) return
      if (requestResponseLayout === 'horizontal') {
        const newWidth = clampComposerWidth(dragRef.current.startSize + me.clientX - dragRef.current.startX)
        setComposerWidth(newWidth)
        safeSetItem(COMPOSER_WIDTH_KEY, String(newWidth))
      } else {
        const newHeight = clampComposerHeight(dragRef.current.startSize + me.clientY - dragRef.current.startY)
        setComposerHeight(newHeight)
        safeSetItem(COMPOSER_HEIGHT_KEY, String(newHeight))
      }
    }

    const handleUp = () => {
      isDraggingRef.current = false
      dragRef.current = null
      document.removeEventListener('mousemove', handleMove)
      document.removeEventListener('mouseup', handleUp)
      document.body.style.cursor = ''
      document.body.style.userSelect = ''
    }

    document.body.style.cursor = requestResponseLayout === 'horizontal' ? 'ew-resize' : 'ns-resize'
    document.body.style.userSelect = 'none'
    document.addEventListener('mousemove', handleMove)
    document.addEventListener('mouseup', handleUp)
  }, [composerHeight, composerWidth, requestResponseLayout])

  // HTTP uses pane-relative CSS limits. Keep the saved dimensions when moving
  // a window to a smaller screen and back.
  useEffect(() => {
    if (rail === 'collections') return
    const onResize = () => {
      if (!isDraggingRef.current) {
        setComposerWidth((w) => w === null ? null : clampComposerWidth(w))
        setComposerHeight((h) => clampComposerHeight(h))
      }
    }
    window.addEventListener('resize', onResize)
    return () => window.removeEventListener('resize', onResize)
  }, [rail])
  // ── End resizable split ─────────────────────────────────────────────────────

  const activeTab = moduleTabs.find((t) => t.id === activeTabId)
  const showRequestPane = standalonePane !== 'response'
  const oaSpec =
    activeTab?.collectionId
      ? collections.find((c) => c.id === activeTab.collectionId)?._openapiSpec
      : undefined
  const oaPath = activeTab?.request?._openapiPath
  const oaMethod = activeTab?.request?.method

  useEffect(() => {
    if (activeTab && composerScrollRef.current) {
      composerScrollRef.current.scrollTop = useTabsStore.getState().getViewState(activeTab.id).composerScrollTop
    }
  }, [activeTab?.id])

  // Send and Debug Request share one pipeline: requests to a live Go service
  // are registered with its session (correlation id, breakpoint tracking).
  const sendActive = async (override?: RequestItem, liveSessionId?: string) => {
    if (!activeTab || activeTab.loading) return
    const issues = validateRequestParams(override ?? activeTab.request)
    if (issues.length > 0) {
      setParamIssues(issues)
      return
    }
    setParamIssues([])
    const controller = new AbortController()
    sendAbortRef.current = controller
    setLoading(activeTab.id, true)
    const live = await prepareLiveSend(activeTab.id, override ?? activeTab.request, getResolvedVars(), liveSessionId)
    const activeEnvironment = environments.find((env) => env.id === activeEnvId) ?? null
    const result = await executeRequest(live.request, live.vars, { signal: controller.signal, recordingEnvironment: activeEnvironment })
    void finishLiveSend(live, result.response)
    if (activeEnvId && Object.keys(result.mutations).length > 0) {
      const env = environments.find((e) => e.id === activeEnvId)
      if (env) updateVariables(activeEnvId, applyEnvironmentMutations(env.variables, result.mutations))
    }
    const response = result.response
    setResponse(activeTab.id, response)
    sendAbortRef.current = null
  }

  const isWebSocketTab = !!activeTab && !activeTab.tool && isWebSocketRequest(activeTab.request)

  /** A WebSocket tab sends its active saved message; disconnected, Send (Ctrl+Enter) connects. */
  const sendWebSocketMessage = async (): Promise<string | null> => {
    if (!activeTab) return null
    const connections = useWsConnections.getState()
    const vars = liveVars(getResolvedVars())
    if (connections.connections[activeTab.id]?.status !== 'connected') {
      if (activeTab.request.url.trim()) await connections.connect(activeTab.id, activeTab.request, vars)
      return null
    }
    const message = activeMessage(activeTab.request)
    if (!message) return 'No saved message to send'
    return connections.send(activeTab.id, message.raw, messageMode(activeTab.request, message), vars)
  }

  const isGrpcTab = !!activeTab && !activeTab.tool && isGrpcRequest(activeTab.request)
  /** Unary or which stream: saved with the method, or read from the loaded schema. */
  const grpcKind: GrpcRpcKind = isGrpcTab && activeTab
    ? grpcSettings(activeTab.request).kind ?? rpcKind(findMethod(grpcDescriptorsOf(activeTab.id).descriptors, grpcSettings(activeTab.request).service, grpcSettings(activeTab.request).method))
    : 'unary'
  const grpcStreamTab = isGrpcTab && grpcKind !== 'unary'
  const isProtocolTab = isWebSocketTab || isGrpcTab

  /** A gRPC tab invokes through the shared pipeline (Response panel, history, Flows); a stream opens the stream view. */
  const invokeGrpc = () => {
    if (!activeTab) return Promise.resolve()
    if (grpcKind === 'unary') return sendActive()
    return useGrpcStreams.getState().start(activeTab.id, activeTab.request, liveVars(getResolvedVars()), grpcKind)
  }

  const handleSend = () => {
    if (isWebSocketTab) return sendWebSocketMessage().then(() => undefined)
    return isGrpcTab ? invokeGrpc() : sendActive()
  }

  // A WebSocket found in code (Code Studio, Developer Context) opens here as a connection tab.
  useEntityHandoff(protocolModule ?? 'collections', (_ref, intent, payload) => {
    if (standaloneTabId) return false
    if (intent === WEBSOCKET_HANDOFF_INTENT) {
      if (typeof payload.url === 'string' && payload.url) openWebSocketUrl(payload.url, _ref.label || 'WebSocket')
      return true
    }
    if (protocolModule !== 'grpc') return false
    // A service found in code is called by reflection at its address; a .proto opened from code describes the call.
    if (intent === 'reflect') openGrpcService(String(payload.address ?? 'localhost:50051'), typeof payload.service === 'string' ? payload.service : _ref.attrs?.service ?? '')
    else openGrpcContract(payload as Parameters<typeof openGrpcContract>[0])
    return true
  })

  /** Debug Request: start or reuse the service under Delve, wait until it listens, then send and follow. */
  const handleDebugRequest = async () => {
    if (!activeTab || activeTab.loading) return
    const tabId = activeTab.id
    const devSession = useDevSessionStore.getState()
    try {
      const prepared = await prepareDebugRequest(tabId, activeTab.request, getResolvedVars())
      devSession.setProgress(tabId, null)
      if (prepared.retargeted) showEntityNotice(`Debug Request sent to ${prepared.session.service} on localhost:${prepared.session.port} instead of the request's own host.`)
      await sendActive(prepared.request, prepared.session.id)
    } catch (error) {
      const current = useDevSessionStore.getState().progress[tabId]
      devSession.setProgress(tabId, { step: current?.step ?? 'service', message: current?.message ?? '', error: error instanceof Error ? error.message : String(error) })
    }
  }

  const requestStopRecording = () => {
    if (!recording) {
      startRecording()
      return
    }
    if (recordedCalls.length === 0) {
      cancelRecording()
      return
    }
    stopRecording()
    setRecordSaveError('')
    setRecordName(`Recorded Flow - ${new Date().toLocaleString()}`)
    setRecordSaveOpen(true)
  }

  const saveRecordedFlow = async () => {
    const calls = recordedCalls
    if (calls.length === 0 || recordSaving) return
    setRecordSaving(true)
    setRecordSaveError('')
    try {
      const definition = createRecordedFlowDefinition(recordName.trim() || `Recorded Flow - ${new Date().toLocaleString()}`, calls)
      const { loadFlowDefinitions } = await import('@/lib/flowStorage')
      const existing = await loadFlowDefinitions()
      await saveFlowDefinitions([definition, ...existing.filter((flow) => flow.id !== definition.id)])
      takeRecording()
      setRecordName('')
      setRecordSaveOpen(false)
      setActiveRail('flows')
    } catch (error) {
      setRecordSaveError(error instanceof Error ? error.message : String(error))
    } finally {
      setRecordSaving(false)
    }
  }

  const handleCancel = () => {
    sendAbortRef.current?.abort()
  }

  useEffect(() => {
    const onSendActiveRequest = (event: Event) => {
      if (!panelActive.current) return
      const command = event as CustomEvent<{ handled: boolean }>
      command.detail.handled = true
      void handleSend()
    }
    document.addEventListener('adomnia:send-active-request', onSendActiveRequest)
    return () => document.removeEventListener('adomnia:send-active-request', onSendActiveRequest)
  })

  useEffect(() => {
    const onDebugActiveRequest = (event: Event) => {
      if (!panelActive.current) return
      const command = event as CustomEvent<{ handled: boolean }>
      command.detail.handled = true
      void handleDebugRequest()
    }
    document.addEventListener('adomnia:debug-active-request', onDebugActiveRequest)
    return () => document.removeEventListener('adomnia:debug-active-request', onDebugActiveRequest)
  })

  useEffect(() => {
    const onParallelSend = (event: Event) => {
      if (!panelActive.current) return
      const command = event as CustomEvent<{ handled: boolean }>
      command.detail.handled = true
      setParallelOpen(true)
    }
    document.addEventListener('adomnia:parallel-send', onParallelSend)
    return () => document.removeEventListener('adomnia:parallel-send', onParallelSend)
  })

  const saveTab = useCallback((tabId: string) => {
    const tab = tabs.find((t) => t.id === tabId)
    if (!tab || tab.tool || !tab.collectionId) return
    updateCollectionRequest(tab.collectionId, tab.request)
    markClean(tab.id)
  }, [tabs, updateCollectionRequest, markClean])

  const handleRenameTab = useCallback((tabId: string, name: string) => {
    const tab = tabs.find((t) => t.id === tabId)
    if (!tab) return
    const renamed = { ...tab.request, name }
    updateRequest(tabId, renamed)
    if (tab.collectionId) {
      updateCollectionRequest(tab.collectionId, renamed)
      markClean(tabId)
    }
  }, [tabs, updateRequest, updateCollectionRequest, markClean])

  const handleSave = () => {
    if (!activeTab || activeTab.tool || !activeTab.collectionId) return
    updateCollectionRequest(activeTab.collectionId, activeTab.request)
    markClean(activeTab.id)
  }

  const confirmDeleteActiveRequest = () => {
    if (!activeTab) return
    setDeleteRequestTarget({
      requestId: activeTab.request.id,
      collectionId: activeTab.collectionId,
      name: activeTab.request.name || activeTab.request.url || 'Untitled',
    })
  }

  const deleteActiveRequest = () => {
    if (!deleteRequestTarget) return
    if (deleteRequestTarget.collectionId) {
      deleteCollectionNode(deleteRequestTarget.collectionId, deleteRequestTarget.requestId)
    }
    closeRequestTabs(deleteRequestTarget.requestId)
  }

  useEffect(() => {
    // Kept mounted while hidden: Ctrl+S in another tool must not save an API tab.
    const onSave = () => { if (panelActive.current) handleSave() }
    document.addEventListener('adomnia:save-active-tab', onSave)
    return () => document.removeEventListener('adomnia:save-active-tab', onSave)
  })

  // Returns the dirty tabs affected by a pending close action
  const getDirtyTabsForPending = useCallback((pending: PendingClose): typeof tabs => {
    if (pending.kind === 'single') {
      const t = moduleTabs.find((tab) => tab.id === pending.tabId)
      return t?.dirty && !t.pinned ? [t] : []
    }
    if (pending.kind === 'all') {
      return moduleTabs.filter((t) => t.dirty && !t.pinned)
    }
    const idx = moduleTabs.findIndex((t) => t.id === pending.tabId)
    if (idx === -1) return []
    const affected = pending.kind === 'right'
      ? moduleTabs.filter((_, i) => i > idx)
      : moduleTabs.filter((_, i) => i < idx)
    return affected.filter((t) => t.dirty && !t.pinned)
  }, [moduleTabs])

  const executePendingClose = useCallback((pending: PendingClose, doSave: boolean) => {
    if (doSave) {
      const dirty = getDirtyTabsForPending(pending)
      dirty.forEach((t) => saveTab(t.id))
    }
    const inModule = (tab: Tab) => inProtocolModule(tab, protocolModule)
    if (pending.kind === 'single') closeTab(pending.tabId)
    else if (pending.kind === 'right') closeTabsToRight(pending.tabId, inModule)
    else if (pending.kind === 'left') closeTabsToLeft(pending.tabId, inModule)
    else closeAllTabs(inModule)
    setPendingClose(null)
  }, [getDirtyTabsForPending, saveTab, closeTab, closeTabsToRight, closeTabsToLeft, closeAllTabs, protocolModule])

  // Attempt close — show dialog if there are dirty tabs
  const attemptClose = useCallback((pending: PendingClose) => {
    const dirty = getDirtyTabsForPending(pending)
    if (confirmBeforeClosingDirtyTabs && dirty.length > 0) {
      setPendingClose(pending)
    } else {
      executePendingClose(pending, false)
    }
  }, [confirmBeforeClosingDirtyTabs, getDirtyTabsForPending]) // eslint-disable-line react-hooks/exhaustive-deps

  const flashMockFeedback = useCallback((msg: string, ok: boolean) => {
    setMockFeedback({ msg, ok })
    window.setTimeout(() => setMockFeedback(null), 3500)
  }, [])

  const handleMockTab = useCallback(async (tabId: string) => {
    const tab = useTabsStore.getState().tabs.find((item) => item.id === tabId)
    if (!tab) return
    const endpoint = createMockEndpointFromRequest(tab.request, tab.response)
    if (!endpoint) {
      flashMockFeedback(`${tab.request.method} is not a mockable HTTP method`, false)
      return
    }
    try {
      const focusedEndpoint = {
        ...endpoint,
        ...(tab.collectionId ? { sourceCollectionId: tab.collectionId } : {}),
        sourceRequestId: tab.request.id,
      }
      await appendMockEndpoints([focusedEndpoint])
      sessionStorage.setItem('adomnia.mock.focus', JSON.stringify({
        endpointId: focusedEndpoint.id,
        collectionId: tab.collectionId ?? '',
      }))
      useAppStore.getState().setActiveRail('mock')
    } catch (err) {
      flashMockFeedback(err instanceof Error ? err.message : tr('Could not create the mock endpoint'), false)
    }
  }, [flashMockFeedback, tr])

  const dirtyInDialog = pendingClose ? getDirtyTabsForPending(pendingClose) : []

  if (moduleTabs.length === 0) {
    if (protocolModule) return <ProtocolModuleEmpty module={protocolModule} />
    return (
      <div data-request-workspace data-api-rail={rail} className="flex-1 flex flex-col items-center justify-center gap-2 bg-surface-0 select-none"
        onDragOver={event => { if (event.dataTransfer.types.includes(REQUEST_DRAG_TYPE)) { event.preventDefault(); event.dataTransfer.dropEffect = 'move' } }}
        onDrop={event => { if (event.dataTransfer.types.includes(REQUEST_DRAG_TYPE)) { event.preventDefault(); openDroppedRequests(event.dataTransfer.getData(REQUEST_DRAG_TYPE)) } }}>
        <div className="api-response-orbit mb-3"><Send size={25} strokeWidth={1.5} /></div>
        <h2 className="api-nothing-headline text-text-1">{tr('No request open')}</h2>
        <p className="text-xs text-text-3">{tr('Select one from the sidebar or press')} <kbd className="api-nothing-shortcut rounded border border-border-2 px-1.5 py-0.5 font-mono text-[11px]">Ctrl+N</kbd></p>
        {!standaloneTabId && <button type="button" className="api-create-request mt-4 flex items-center gap-2 rounded-md px-4 py-2 text-sm font-semibold" onClick={() => newTab()}>
          <Plus size={15} />{tr('New Request')}
        </button>}
      </div>
    )
  }

  return (
    <div data-request-workspace data-api-rail={rail} className="relative flex-1 flex flex-col min-w-0 overflow-hidden">
      {mockFeedback && <DropToast feedback={mockFeedback} />}
      {parallelOpen && activeTab && !activeTab.tool && !isProtocolTab && (
        <ParallelSendPanel
          request={activeTab.request}
          vars={liveVars(getResolvedVars())}
          onClose={() => setParallelOpen(false)}
          onOpenResponse={(response) => setResponse(activeTab.id, response)}
        />
      )}
      {!standaloneTabId && <TabBar
        tabs={moduleTabs}
        activeTabId={activeTabId}
        onSelect={setActiveTab}
        onClose={(id) => attemptClose({ kind: 'single', tabId: id })}
        onCloseToRight={(id) => attemptClose({ kind: 'right', tabId: id })}
        onCloseToLeft={(id) => attemptClose({ kind: 'left', tabId: id })}
        onCloseAll={(id) => attemptClose({ kind: 'all', tabId: id })}
        onReorder={reorderTab}
        onNewTab={protocolModule ? () => openModuleTab(protocolModule) : newTab}
        onDuplicate={duplicateTab}
        onTogglePinned={togglePinned}
        onRenameTab={handleRenameTab}
        onMockTab={handleMockTab}
        onDetach={detachTab}
      />}
      {activeTab && isWebSocketTab && showRequestPane && (
        <WebSocketRequestBar
          tabId={activeTab.id}
          request={activeTab.request}
          isDirty={activeTab.dirty}
          vars={liveVars(getResolvedVars())}
          hasActiveEnv={activeEnvId !== null}
          onChange={(request) => updateRequest(activeTab.id, request)}
          onSave={handleSave}
          onDelete={confirmDeleteActiveRequest}
        />
      )}
      {activeTab && isGrpcTab && showRequestPane && (
        <GrpcRequestBar
          tabId={activeTab.id}
          request={activeTab.request}
          isDirty={activeTab.dirty}
          vars={liveVars(getResolvedVars())}
          hasActiveEnv={activeEnvId !== null}
          loading={!!activeTab.loading}
          onChange={(request) => updateRequest(activeTab.id, request)}
          onInvoke={() => void invokeGrpc()}
          onCancel={() => (grpcStreamTab ? useGrpcStreams.getState().cancel(activeTab.id) : handleCancel())}
          onSave={handleSave}
          onDelete={confirmDeleteActiveRequest}
        />
      )}
      {activeTab && !activeTab.tool && !isProtocolTab && showRequestPane && (
        <ActiveRequestBar
          tabId={activeTab.id}
          request={activeTab.request}
          isDirty={activeTab.dirty}
          loading={activeTab.loading}
          vars={liveVars(getResolvedVars())}
          hasActiveEnv={activeEnvId !== null}
          onChange={(request) => updateRequest(activeTab.id, request)}
          onSend={handleSend}
          onDebug={() => void handleDebugRequest()}
          onCancel={handleCancel}
          onSave={handleSave}
          onDelete={confirmDeleteActiveRequest}
          apiToolsOpen={toolsOpen}
          onToggleApiTools={toggleApiTools}
          recording={recording}
          recordingCount={recordedCalls.length}
          onToggleRecording={requestStopRecording}
        />
      )}
      {showRequestPane && !isProtocolTab && (
        <div className="api-context-row">
          <ApiToolsBar
            activeRequest={activeTab && !activeTab.tool ? activeTab.request : null}
            onChangeRequest={(request) => activeTab && updateRequest(activeTab.id, request)}
            onApplyRequest={(request) => activeTab && updateRequest(activeTab.id, request)}
            onLoadTest={openPerformanceLab}
            open={toolsOpen && !activeTab?.tool}
          />
          {activeTab && !activeTab.tool && (
            <LiveRequestStrip tabId={activeTab.id} request={activeTab.request} vars={getResolvedVars()} onChange={(request) => updateRequest(activeTab.id, request)} />
          )}
        </div>
      )}

      {activeTab?.tool ? (
        <ToolTabPane tab={activeTab} />
      ) : activeTab ? (
		standalonePane === 'request' ? (
		  <div className="flex-1 min-h-0 overflow-hidden">
			{isWebSocketTab ? (
			  <WebSocketComposer key={activeTab.id} tabId={activeTab.id} request={activeTab.request} vars={liveVars(getResolvedVars())} onChange={(req) => updateRequest(activeTab.id, req)} onSend={sendWebSocketMessage} />
			) : isGrpcTab ? (
			  <GrpcComposer key={activeTab.id} tabId={activeTab.id} request={activeTab.request} vars={liveVars(getResolvedVars())} onChange={(req) => updateRequest(activeTab.id, req)} />
			) : (
			  <Composer
				key={activeTab.id}
				tabId={activeTab.id}
				request={activeTab.request}
				onChange={(req) => updateRequest(activeTab.id, req)}
				onSend={handleSend}
				onSave={handleSave}
				onLoadTest={openPerformanceLab}
				loading={activeTab.loading}
				hideRequestBar
			  />
			)}
		  </div>
		) : standalonePane === 'response' ? (
		  <div className="flex-1 min-h-0 min-w-0 overflow-hidden">
			{isWebSocketTab ? <WebSocketMessagesPanel key={activeTab.id} tabId={activeTab.id} /> : grpcStreamTab ? <GrpcStreamPanel key={activeTab.id} tabId={activeTab.id} /> : <LiveResponseFrame tabId={activeTab.id} loading={!!activeTab.loading}>
			<ResponsePanel
			  key={activeTab.id}
			  tabId={activeTab.id}
			  response={activeTab.response}
			  loading={activeTab.loading}
			  oaSpec={oaSpec}
			  oaPath={oaPath}
			  oaMethod={oaMethod}
			  assertions={activeTab.request.assertions}
			/>
			</LiveResponseFrame>}
		  </div>
		) : (
        /* ── Horizontal split: Composer (left, fixed width) | drag | Response (right, flex-1) ── */
        <div ref={observeSplit} className={cn(
          'flex-1 min-h-0 flex overflow-hidden',
          requestResponseLayout === 'horizontal' ? 'flex-row' : 'flex-col',
        )}>
          {/* Composer pane — left side, fixed width, independently scrollable */}
          <div
            ref={composerScrollRef}
            onScroll={(e) => updateViewState(activeTab.id, { composerScrollTop: e.currentTarget.scrollTop })}
            className={cn(
              'shrink-0 min-h-0 overflow-hidden flex flex-col',
              requestResponseLayout === 'horizontal' ? 'border-r border-border-1' : 'min-w-0 border-b border-border-1',
            )}
            style={requestResponseLayout === 'horizontal' ? { width: composerWidth ?? 'clamp(320px, 38%, 650px)', maxWidth: rail === 'collections' ? 'min(65%, max(48%, 100% - 380px))' : '65%' } : { height: composerHeight, maxHeight: rail === 'collections' ? 'max(42%, 100% - 210px)' : undefined }}
          >
            {isWebSocketTab ? (
              <WebSocketComposer key={activeTab.id} tabId={activeTab.id} request={activeTab.request} vars={liveVars(getResolvedVars())} onChange={(req) => updateRequest(activeTab.id, req)} onSend={sendWebSocketMessage} />
            ) : isGrpcTab ? (
              <GrpcComposer key={activeTab.id} tabId={activeTab.id} request={activeTab.request} vars={liveVars(getResolvedVars())} onChange={(req) => updateRequest(activeTab.id, req)} />
            ) : (
            <Composer
              key={activeTab.id}
              tabId={activeTab.id}
              request={activeTab.request}
              onChange={(req) => updateRequest(activeTab.id, req)}
              onSend={handleSend}
              onSave={handleSave}
              onLoadTest={openPerformanceLab}
              loading={activeTab.loading}
              hideRequestBar
            />
            )}
          </div>

          {/* ── Vertical drag handle ────────────────────────────────────── */}
              <ResizeHandle
                label={requestResponseLayout === 'horizontal' ? tr('Drag to resize panels') : tr('Drag to resize Request and Response heights')}
                onMouseDown={handleResizeMouseDown}
                withLine={false}
                orientation={requestResponseLayout === 'horizontal' ? 'vertical' : 'horizontal'}
              />

              {/* ── Response pane — right side, fills remaining space ── */}
              <div className="flex-1 flex min-h-0 min-w-0 flex-col overflow-hidden">
                {isWebSocketTab ? (
                  <WebSocketMessagesPanel
                    key={activeTab.id}
                    tabId={activeTab.id}
                  />
                ) : grpcStreamTab ? (
                  <GrpcStreamPanel
                    key={activeTab.id}
                    tabId={activeTab.id}
                  />
                ) : (
                <LiveResponseFrame tabId={activeTab.id} loading={!!activeTab.loading}>
                <ResponsePanel
                  key={activeTab.id}
                  tabId={activeTab.id}
                  response={activeTab.response}
                  loading={activeTab.loading}
                  oaSpec={oaSpec}
                  oaPath={oaPath}
                  oaMethod={oaMethod}
                  assertions={activeTab.request.assertions}
                />
                </LiveResponseFrame>
                )}
              </div>
        </div>
        )
      ) : null}

      {/* Save-before-close dialog */}
      {pendingClose && (
        <div className="fixed inset-0 z-[200] flex items-center justify-center bg-black/50 backdrop-blur-sm">
          <div className="bg-surface-1 border border-border-1 rounded-xl shadow-2xl w-[420px] p-5 space-y-4">
            <h2 className="text-sm font-semibold text-text-1">{tr('Unsaved Changes')}</h2>
            <p className="text-xs text-text-3">
              {dirtyInDialog.length === 1
                ? <><span className="text-text-1 font-medium">"{dirtyInDialog[0].request.name || dirtyInDialog[0].request.url || tr('Untitled')}"</span>: {tr('Tab has unsaved changes.')}</>
                : <>{dirtyInDialog.length} {tr('tabs have unsaved changes.')}</>
              }
            </p>
            {dirtyInDialog.length > 1 && (
              <ul className="space-y-0.5 max-h-32 overflow-y-auto">
                {dirtyInDialog.map((t) => (
                  <li key={t.id} className="flex items-center gap-2 text-xs text-text-2 px-1">
                    <span className="w-1.5 h-1.5 rounded-full bg-accent shrink-0" />
                    {t.request.name || t.request.url || tr('Untitled')}
                  </li>
                ))}
              </ul>
            )}
            <div className="flex justify-end gap-2 pt-1">
              <button
                onClick={() => setPendingClose(null)}
                className="px-3 py-1.5 text-xs text-text-3 hover:text-text-1 transition-colors"
              >
                {tr('Cancel')}
              </button>
              <button
                onClick={() => executePendingClose(pendingClose, false)}
                className="px-3 py-1.5 text-xs font-medium text-error hover:text-error/80 bg-surface-2 hover:bg-surface-3 rounded-md transition-colors"
              >
                {tr('Discard & Close')}
              </button>
              {dirtyInDialog.some((t) => t.collectionId) && (
                <button
                  onClick={() => executePendingClose(pendingClose, true)}
                  className="px-3 py-1.5 text-xs font-medium bg-accent text-white rounded-md hover:opacity-90 transition-colors"
                >
                  {tr('Save & Close')}
                </button>
              )}
            </div>
          </div>
        </div>
      )}

      <RequestValidationDialog issues={paramIssues} onClose={() => setParamIssues([])} />

      {recordSaveOpen && (
        <div className="fixed inset-0 z-[200] flex items-center justify-center bg-black/50 p-4 backdrop-blur-sm">
          <div className="w-full max-w-md rounded-xl border border-border-1 bg-surface-1 p-5 shadow-2xl">
            <h2 className="text-sm font-semibold text-text-1">{tr('Save recorded flow')}</h2>
            <p className="mt-1 text-xs text-text-3">{tr('{count} API calls will become consecutive, editable Flow nodes.', { count: recordedCalls.length })}</p>
            <div className="mt-3 max-h-48 space-y-2 overflow-y-auto rounded-lg border border-border-1 bg-surface-0 p-3">
              {recordedCalls.map(call => <div key={call.id} className="text-xs text-text-2">
                <div className="truncate"><span className="mr-2 font-mono text-accent">{call.seq} → {call.request.method}</span>{call.request.name || call.request.url}</div>
                {!!call.extractions?.length && <div className="mt-1 break-words font-mono text-[10px] text-success">{call.extractions.map(mapping => `${mapping.path} → {{${mapping.name}}}`).join(', ')}</div>}
              </div>)}
            </div>
            <p className="mt-2 text-[11px] text-text-3">{tr('Matching response values are linked to later requests automatically. Review or edit them in the Flow Variables tab.')}</p>
            <input ref={recordNameRef} value={recordName} onChange={(event) => setRecordName(event.target.value)} className="mt-4 h-10 w-full rounded-lg border border-border-2 bg-surface-0 px-3 text-sm text-text-1 outline-none focus:border-accent" />
            {recordSaveError && <p className="mt-2 text-xs text-error">{recordSaveError}</p>}
            <div className="mt-5 flex justify-end gap-2">
              <button disabled={recordSaving} onClick={() => { cancelRecording(); setRecordName(''); setRecordSaveOpen(false) }} className="rounded-lg px-3 py-2 text-xs font-semibold text-text-3 hover:bg-surface-2 hover:text-text-1 disabled:opacity-50">{tr('Discard recording')}</button>
              <button disabled={recordSaving} onClick={() => void saveRecordedFlow()} className="rounded-lg bg-accent px-3 py-2 text-xs font-bold text-white hover:bg-accent-hover disabled:opacity-50">{recordSaving ? tr('Saving…') : tr('Create Flow')}</button>
            </div>
          </div>
        </div>
      )}

      <ConfirmDialog
        open={Boolean(deleteRequestTarget)}
        title={tr('Delete request?')}
        message={deleteRequestTarget?.collectionId
          ? `"${deleteRequestTarget.name}": ${tr('Are you sure you want to delete this saved request? The request will be removed from its collection and all open tabs.')}`
          : `"${deleteRequestTarget?.name ?? tr('Untitled')}": ${tr('Are you sure you want to delete this unsaved request? It will be discarded.')}`}
        confirmLabel={tr('Delete')}
        variant="danger"
        onConfirm={deleteActiveRequest}
        onCancel={() => setDeleteRequestTarget(null)}
      />
    </div>
  )
}

export function applyEnvironmentMutations(
  variables: EnvVariable[],
  mutations: Record<string, string | null>,
): EnvVariable[] {
  let next = [...variables]
  for (const [key, value] of Object.entries(mutations)) {
    if (!key) continue
    if (value === null) {
      next = next.filter((v) => v.key !== key)
      continue
    }
    const idx = next.findIndex((v) => v.key === key)
    if (idx >= 0) {
      next[idx] = { ...next[idx], value, enabled: true }
    } else {
      next.push({ id: uid(), key, value, enabled: true, type: 'text' })
    }
  }
  return next
}
