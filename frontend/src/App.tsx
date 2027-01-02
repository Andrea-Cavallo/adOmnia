import { listenForRequestWindows } from '@/lib/requestWindow'
import React, { Suspense, useEffect, useRef, useState } from 'react'
import { isWorkspaceRail } from '@/lib/protocolModules'
import { AppSidebar } from '@/components/layout/AppSidebar'
import { MainAreaRouter } from '@/components/layout/MainAreaRouter'
import { StatusBar } from '@/components/layout/StatusBar'
import { ThemeProvider } from '@/components/themes/ThemeProvider'
import { ConfirmDialogHost } from '@/components/ui/ConfirmDialogHost'
import { EnvironmentManagerHost } from '@/components/environment/EnvironmentManagerHost'
import { StorageQuotaBanner } from '@/components/layout/StorageQuotaBanner'
import { ErrorBoundary } from '@/components/layout/ErrorBoundary'
import { DropOverlay } from '@/components/layout/DropOverlay'
import { DropToast } from '@/components/layout/DropToast'
import { PluginNotificationToast } from '@/components/plugins/PluginNotificationToast'
import { isInSplit } from '@/lib/workspaceLayout'
import { WorkspaceSidebarColumn, loadSidebarModule } from '@/components/layout/WorkspaceSidebarColumn'
import { useAppStore } from '@/stores/app'
import { useAppInit } from '@/hooks/useAppInit'
import { useAppearance } from '@/hooks/useAppearance'
import { useKeyboardShortcuts } from '@/hooks/useKeyboardShortcuts'
import { useFileDrop } from '@/hooks/useFileDrop'
import { useLaunchFolder } from '@/hooks/useLaunchFolder'
import { useSettingsStore } from '@/stores/settings'
import { useWorkspaceHydration, useWorkspaceHydrationShell } from '@/hooks/useWorkspaceHydration'
import { markStartup, reportStartupPerformance } from '@/lib/startupPerformance'
import { useDevLogsStore } from '@/stores/devLogs'
import { RecordStartupPerformance } from '@/wailsjs/go/main/App'
import { saveWorkspaceStartupHint } from '@/lib/startupHints'
import { findSpatialFocusIndex, focusableElements, ownsArrowKey } from '@/lib/accessibility'
import { initialRailFromMemento } from '@/lib/uiSessionMemento'

// Restored API workspaces fetch their sidebar alongside bootstrap, rather than
// waiting for React. A fresh Hub never requests this optional chunk.
if (initialRailFromMemento() === 'collections') void loadSidebarModule().catch(() => undefined)
import { EntityNotice } from '@/components/layout/EntityNotice'
const CommandPalette = React.lazy(() => import('@/components/layout/CommandPalette').then((module) => ({ default: module.CommandPalette })))
const ContextualHelpModal = React.lazy(() => import('@/components/layout/ContextualHelpModal').then((module) => ({ default: module.ContextualHelpModal })))
// Code Studio (store, API, LSP) resta fuori dal bundle iniziale: la guardia di chiusura serve
// solo con buffer modificati o processi attivi, impossibili prima del primo frame stabile.
const CodeStudioCloseGuard = React.lazy(() => import('@/components/code-studio/CodeStudioCloseGuard').then((module) => ({ default: module.CodeStudioCloseGuard })))
// Live Development Session: the debug bar and its overlays load after the first frame, outside the startup bundle.
const DebugBar = React.lazy(() => import('@/components/devsession/DebugBar').then((module) => ({ default: module.DebugBar })))
// Lazy: l'host dei toast resta fuori dal budget di boot (dynamic import esclusi da check:startup).
const ToastStack = React.lazy(() => import('@/components/ui/ToastStack').then((module) => ({ default: module.ToastStack })))
const DevSessionHost = React.lazy(() => import('@/components/devsession/DevSessionHost').then((module) => ({ default: module.DevSessionHost })))
const DevLogOverlay = React.lazy(() => import('@/components/ui/DevLogOverlay').then((module) => ({ default: module.DevLogOverlay })))
const RemoteSSHDialogHost = React.lazy(() => import('@/components/layout/RequestRoutePicker').then((module) => ({ default: module.RemoteSSHDialogHost })))
const UpdateNotice = React.lazy(() => import('@/components/settings/UpdateNotice'))
const ApiCodeLinkHost = React.lazy(() => import('@/components/api-code-link/ApiCodeLinkHost').then((module) => ({ default: module.ApiCodeLinkHost })))
const DroppedDocumentReader = React.lazy(() => import('@/components/markdown/DroppedDocumentReader'))

function App() {
  useEffect(listenForRequestWindows, [])
  const { commandPaletteOpen, setCommandPaletteOpen, firstStableFrame } = useAppInit()
  const [helpOpen, setHelpOpen] = useState(false)
  const { dragOver, dropPreview, dropFeedback, documentPreview, closeDocument, handlers } = useFileDrop()
  const devLogVisible  = useAppStore((s) => s.devToolsVisible)
  const toggleDevTools = useAppStore((s) => s.toggleDevTools)
  const activeRail     = useAppStore((s) => s.activeRail)
  const sidebarCollapsed = useSettingsStore((s) => s.settings.appearance.sidebarCollapsed)
  const splitView = useAppStore((s) => s.splitView)
  const splitAuxiliary = useAppStore((s) => s.splitAuxiliary)
  const splitPair = useAppStore((s) => s.splitPair)
  // Request beside the code: the collections tree would only steal width from the code, so it stays folded.
  const showSidebar    = isWorkspaceRail(activeRail) && !sidebarCollapsed && !isInSplit(activeRail, splitView, splitAuxiliary, splitPair)
  const codeStudioMaximized = useAppStore((s) => s.codeStudioMaximized || s.codeStudioZen) && activeRail === 'codestudio' && !splitView
  // Code Studio keeps the adOmnia navigation like every other module; only Zen hides it.
  const codeStudioZen = useAppStore((s) => s.codeStudioZen) && activeRail === 'codestudio' && !splitView
  const codeStudioRailHidden = useAppStore((s) => s.codeStudioRailHidden) && activeRail === 'codestudio' && !splitView
  const workspaceHydrated = useWorkspaceHydration()
  const workspaceShellPhase = useWorkspaceHydrationShell(workspaceHydrated)
  const addDevLog = useDevLogsStore((s) => s.addEntry)
  useAppearance()
  useKeyboardShortcuts({ setCommandPaletteOpen, setHelpOpen })
  useLaunchFolder()

  const appRootRef = useRef<HTMLDivElement>(null)

  useEffect(() => {
    if (!firstStableFrame) return
    let disposed = false
    let stop: (() => void) | undefined
    void import('@/stores/updater').then(({startUpdater}) => { if (!disposed) stop = startUpdater() })
    return () => { disposed = true; stop?.() }
  }, [firstStableFrame])

  useEffect(() => {
    // Dynamic import keeps the gO store out of the startup bundle (check:startup budget).
    let disposers: Array<() => void> = []
    let disposed = false
    void Promise.all([import('@/stores/devcontext'), import('@/lib/entities/openers'), import('@/stores/devSession'), import('@/lib/agentAppSync')]).then(([devcontext, openers, devSession, agentApp]) => {
      if (!disposed) disposers = [devcontext.startDevContextSync(), openers.registerDefaultOpeners(), devSession.startDevSessionSync(), agentApp.startAgentAppSync()]
    })
    return () => { disposed = true; disposers.forEach((dispose) => dispose()) }
  }, [])
  useEffect(() => {
    markStartup('startup:react-mounted')
  }, [])

  useEffect(() => {
    const handleSpatialNavigation = (event: KeyboardEvent) => {
      if (event.defaultPrevented || event.altKey || event.ctrlKey || event.metaKey || event.shiftKey) return
      if (!['ArrowUp', 'ArrowDown', 'ArrowLeft', 'ArrowRight'].includes(event.key)) return
      const activeElement = document.activeElement instanceof HTMLElement ? document.activeElement : null
      if (ownsArrowKey(activeElement, event.key)) return
      const controls = appRootRef.current ? focusableElements(appRootRef.current) : []
      const nextIndex = findSpatialFocusIndex(controls.map((control) => control.getBoundingClientRect()), controls.indexOf(activeElement as HTMLElement), event.key)
      if (nextIndex === null) return
      event.preventDefault()
      controls[nextIndex]?.focus()
    }
    window.addEventListener('keydown', handleSpatialNavigation)
    return () => window.removeEventListener('keydown', handleSpatialNavigation)
  }, [])

  useEffect(() => {
    if (!workspaceHydrated) return
    markStartup('startup:workspace-hydrated')
  }, [workspaceHydrated])

  useEffect(() => {
    if (workspaceShellPhase !== 'ready') return
    let secondFrame = 0
    const firstFrame = window.requestAnimationFrame(() => {
      secondFrame = window.requestAnimationFrame(() => {
        const durations = reportStartupPerformance()
        if (durations.rendererToWorkspaceHydrated !== undefined) {
          saveWorkspaceStartupHint(durations.rendererToWorkspaceHydrated)
        }
        void RecordStartupPerformance(JSON.stringify(durations)).catch(() => undefined)
        if (import.meta.env.DEV) {
          addDevLog('info', 'Startup performance', 'frontend', 'startup', { ...durations })
        }
        window.dispatchEvent(new Event('adomnia:first-stable-frame'))
      })
    })
    return () => {
      window.cancelAnimationFrame(firstFrame)
      if (secondFrame) window.cancelAnimationFrame(secondFrame)
    }
  }, [workspaceShellPhase, addDevLog])

  return (
    <ErrorBoundary>
      <ThemeProvider>
        <div
          ref={appRootRef}
          className="h-screen w-screen flex flex-col overflow-hidden bg-surface-0 relative"
          data-app-shell
          // Wails 3 only forwards native OS file drops that land on an element
          // marked as a drop target. This root covers the whole window, which
          // matches the previous v2 whole-window behaviour.
          data-file-drop-target
          {...handlers}
        >
          {/* Nessuna barra del titolo separata: con "Titlebar app" l'header del pannello (o la toolbar di Code Studio massimizzato) fa da barra della finestra. */}
          <StorageQuotaBanner />
          <div className="flex flex-1 min-h-0">
            {/* Una sola navigazione per tutta l'app (Hub compresa): rail da 64 px, il logo la apre e la chiude. */}
            {!codeStudioZen && !codeStudioRailHidden && <AppSidebar />}
            {/* Resizable collections sidebar — hidden on welcome hub */}
            {showSidebar && <WorkspaceSidebarColumn />}
            <ErrorBoundary><MainAreaRouter /></ErrorBoundary>
          </div>
          {!codeStudioMaximized && firstStableFrame && <Suspense fallback={null}><DebugBar /></Suspense>}
          {!codeStudioMaximized && <StatusBar />}
          {documentPreview && <Suspense fallback={null}><DroppedDocumentReader file={documentPreview} onClose={closeDocument} /></Suspense>}
          {dragOver && <DropOverlay preview={dropPreview} />}
          {dropFeedback && <DropToast feedback={dropFeedback} />}
          <PluginNotificationToast />
          <Suspense fallback={null}><ToastStack /></Suspense>
        </div>
        <EnvironmentManagerHost />
        {commandPaletteOpen && <Suspense fallback={null}><CommandPalette open onClose={() => setCommandPaletteOpen(false)} /></Suspense>}
        {helpOpen && <Suspense fallback={null}><ContextualHelpModal open onClose={() => setHelpOpen(false)} /></Suspense>}
        <EntityNotice />
        <ConfirmDialogHost />
        {firstStableFrame && <Suspense fallback={null}><CodeStudioCloseGuard /></Suspense>}
        {firstStableFrame && <Suspense fallback={null}><DevSessionHost /></Suspense>}
        {firstStableFrame && <Suspense fallback={null}><RemoteSSHDialogHost /></Suspense>}
        {firstStableFrame && <Suspense fallback={null}><UpdateNotice /></Suspense>}
        {firstStableFrame && <Suspense fallback={null}><ApiCodeLinkHost /></Suspense>}
        {import.meta.env.DEV && devLogVisible && <Suspense fallback={null}><DevLogOverlay visible onClose={toggleDevTools} /></Suspense>}
      </ThemeProvider>
    </ErrorBoundary>
  )
}

export default App
