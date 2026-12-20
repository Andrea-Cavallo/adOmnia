import React, { useEffect, useCallback, Suspense } from 'react'
import { useAppStore, type RailItem } from '@/stores/app'
import { useTabsStore } from '@/stores/tabs'
import { useCollectionsStore } from '@/stores/collections'
import { blankRequest } from '@/lib/types'
import { useWorkspaceHydration, useWorkspaceHydrationShell } from '@/hooks/useWorkspaceHydration'
import { WorkspaceMainSkeleton, WorkspacePanelHeaderSkeleton } from '@/components/layout/WorkspaceHydrationShell'
import { PanelHeader, PanelSkeleton } from './mainAreaChrome'
import { HubPanel, RequestWorkspace } from './RequestWorkspace'
import { RequestHistoryPanel, DailyScenariosPanel, SsePanel, BrokerStudioPanel, MockPanel, ProxyPanel, BrowserDebugPanel, UtilsPanel, FlowsPanel, SoapPanel, LatexStudioPanel, PdfEditorPanel, DiagramStudioPanel, JsonViewerPanel, LogInspectorPanel, SecurityCenterPanel, ApiDocsPanel, StoragePanel, DatabasePanel, VaultPanel, SettingsPanel, CodeStudioPanel } from './lazyPanels'

export { RequestWorkspace } from './RequestWorkspace'























type PanelDef = {
  component: React.ReactNode
  titleKey?: string
  overflow?: boolean
}

function panelFor(activeRail: RailItem): PanelDef {
  switch (activeRail) {
    case 'collections': return { component: <RequestWorkspace rail="collections" />, titleKey: 'API Workspace' }
    case 'scenarios':   return { component: <DailyScenariosPanel />, titleKey: 'Daily Scenarios', overflow: true }
    case 'history':     return { component: <RequestHistoryPanel />,  titleKey: 'Request History', overflow: true }
    case 'websocket':   return { component: <RequestWorkspace rail="websocket" />, titleKey: 'WebSocket' }
    case 'sse':         return { component: <SsePanel />,             titleKey: 'SSE Client',    overflow: true }
    case 'broker':      return { component: <BrokerStudioPanel />,    titleKey: 'Broker Studio', overflow: true }
    case 'mock':        return { component: <MockPanel />,            titleKey: 'mock',      overflow: true }
    case 'proxy':       return { component: <ProxyPanel />,           titleKey: 'proxy',     overflow: true }
    case 'grpc': return { component: <RequestWorkspace rail="grpc" />, titleKey: 'gRPC' }
    case 'browser':     return { component: <BrowserDebugPanel />,    titleKey: 'browser' }
    case 'powertools':  return { component: <UtilsPanel />,           titleKey: 'Power Tools', overflow: true }
    case 'flows':     return { component: <FlowsPanel />,              titleKey: 'flows',     overflow: true }
    case 'soap':      return { component: <SoapPanel />,             titleKey: 'soap',      overflow: true }
    case 'har':         return { component: <UtilsPanel initialTool="harviewer" />, titleKey: 'Power Tools', overflow: true }
    case 'observe':     return { component: <UtilsPanel initialTool="observability" />, titleKey: 'Power Tools', overflow: true }
    case 'dockerlab':   return { component: <UtilsPanel initialTool="dockerlab" />, titleKey: 'Power Tools', overflow: true }
    case 'latex':       return { component: <LatexStudioPanel />,      titleKey: 'latex',     overflow: true }
    case 'pdfeditor':   return { component: <PdfEditorPanel />,        titleKey: 'pdfeditor', overflow: true }
    case 'diagrams':    return { component: <DiagramStudioPanel />,    titleKey: 'diagrams',  overflow: true }
    case 'storage':     return { component: <StoragePanel />,         titleKey: 'storage',   overflow: true }
    case 'database':    return { component: <DatabasePanel />,        titleKey: 'Database Studio', overflow: true }
    case 'jsonviewer':  return { component: <JsonViewerPanel />,      titleKey: 'JSON Studio', overflow: true }
    case 'loginspector': return { component: <LogInspectorPanel />,   titleKey: 'Log Inspector', overflow: true }
    case 'security': return { component: <SecurityCenterPanel />,   titleKey: 'Security Center', overflow: true }
    case 'xmltools':    return { component: <UtilsPanel initialTool="xmlstudio" />, titleKey: 'Power Tools', overflow: true }
    case 'welcome':     return { component: <HubPanel /> }
    case 'vault':       return { component: <VaultPanel />,           titleKey: 'vault',     overflow: true }
    case 'workspace':   return { component: <SettingsPanel initialSection="workspace" />, titleKey: 'settings', overflow: true }
    case 'apidocs':     return { component: <ApiDocsPanel />,          titleKey: 'apidocs', overflow: true }
    case 'themes':      return { component: <SettingsPanel initialSection="themes" />, titleKey: 'settings', overflow: true }
    case 'templates':   return { component: <SettingsPanel initialSection="templates" />, titleKey: 'settings', overflow: true }
    case 'plugins':     return { component: <SettingsPanel initialSection="plugins" />, titleKey: 'settings', overflow: true }
    case 'secretscanner': return { component: <UtilsPanel initialTool="secretscanner" />, titleKey: 'Power Tools', overflow: true }
    case 'codestudio':       return { component: <CodeStudioPanel />,        titleKey: 'codestudio', overflow: true }
    case 'settings':    return { component: <SettingsPanel />,        titleKey: 'settings' }
    default:            return { component: <HubPanel /> }
  }
}

export function MainArea() {
  const activeRail = useAppStore((s) => s.activeRail)
  const goBack = useAppStore((s) => s.goBack)
  const workspaceHydrated = useWorkspaceHydration()
  const workspaceShellPhase = useWorkspaceHydrationShell(workspaceHydrated)
  const workspaceHydrating = activeRail === 'collections' && workspaceShellPhase !== 'ready'
  const quietWorkspaceShell = workspaceShellPhase === 'quiet'

  // Alt+← to go back, Escape to close secondary panels
  const handleKeyDown = useCallback((e: KeyboardEvent) => {
    const target = e.target as HTMLElement
    const tag = target.tagName
    if (tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT') return
    // Un pannello che ha già gestito il tasto (es. Back di Code Studio) o un editor di codice hanno la precedenza.
    if (e.defaultPrevented || target.isContentEditable || target.closest?.('.monaco-editor')) return
    if (e.altKey && e.key === 'ArrowLeft') {
      e.preventDefault()
      goBack()
    }
  }, [goBack])

  useEffect(() => {
    window.addEventListener('keydown', handleKeyDown)
    return () => window.removeEventListener('keydown', handleKeyDown)
  }, [handleKeyDown])

  // This listener lives in the main workspace rather than the sidebar so the
  // workspace-header context menu also works while the sidebar is collapsed.
  useEffect(() => {
    const createQuickRequest = () => {
      const request = blankRequest('GET', 'New Request')
      const collectionId = useCollectionsStore.getState().addQuickRequest(request)
      useTabsStore.getState().openTab(request, collectionId)
    }
    document.addEventListener('adomnia:new-quick-request', createQuickRequest)
    return () => document.removeEventListener('adomnia:new-quick-request', createQuickRequest)
  }, [])

  const { component, titleKey, overflow } = panelFor(activeRail)

  return (
    <main className={`flex-1 flex flex-col min-w-0 relative bg-surface-0${overflow ? ' overflow-hidden' : ''}`}>
      {workspaceHydrating
        ? <WorkspacePanelHeaderSkeleton quiet={quietWorkspaceShell} />
        : titleKey && <PanelHeader titleKey={titleKey} />}
      <div key={activeRail} className="flex-1 flex flex-col min-w-0 overflow-hidden panel-enter">
        <Suspense fallback={<PanelSkeleton />}>
          {workspaceHydrating ? <WorkspaceMainSkeleton quiet={quietWorkspaceShell} /> : component}
        </Suspense>
      </div>
    </main>
  )
}
