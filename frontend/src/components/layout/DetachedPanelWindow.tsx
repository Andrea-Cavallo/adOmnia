import { lazy, Suspense, useEffect } from 'react'
import { isWorkspaceRail } from '@/lib/protocolModules'
import { ArrowDownToLine } from 'lucide-react'
import { ThemeProvider } from '@/components/themes/ThemeProvider'
import { ErrorBoundary } from '@/components/layout/ErrorBoundary'
import { ConfirmDialogHost } from '@/components/ui/ConfirmDialogHost'
import { ToastStack } from '@/components/ui/ToastStack'
import { TitlebarWindowControls, useWindowTitlebar } from '@/components/layout/Titlebar'
import { useAppInit } from '@/hooks/useAppInit'
import { useAppearance } from '@/hooks/useAppearance'
import { useWorkspaceHydration } from '@/hooks/useWorkspaceHydration'
import { startAgentAppSync } from '@/lib/agentAppSync'
import type { RailItem } from '@/lib/navigation'
import { closeAfterSavingOnRequest, closePanelWindow } from '@/lib/panel-windows-api'
import { startModuleActionListener, useModuleEpoch } from '@/lib/moduleRouting'
import { useUiTranslation } from '@/lib/uiI18n'
import { useAppStore } from '@/stores/app'
import { useSettingsStore } from '@/stores/settings'
import { WorkspaceSidebarColumn } from './WorkspaceSidebarColumn'
import { panelFor } from './MainAreaRouter'
import { usePanelLabel } from './panelLabel'

const RequestRoutePicker = lazy(() => import('./RequestRoutePicker').then((module) => ({ default: module.RequestRoutePicker })))
const RemoteSSHDialogHost = lazy(() => import('./RequestRoutePicker').then((module) => ({ default: module.RemoteSSHDialogHost })))

function Loading() {
  return <div className="flex flex-1 items-center justify-center"><div className="h-5 w-5 animate-spin rounded-full border-2 border-text-3 border-t-transparent" /></div>
}

/** One adOmnia module in its own window: no rail and no Hub, the same backend as the main window. */
export function DetachedPanelWindow({ rail }: { rail: RailItem }) {
  useAppInit()
  useAppearance()
  const tr = useUiTranslation()
  const titlebar = useWindowTitlebar()
  const hydrated = useWorkspaceHydration()
  const { component, titleKey } = panelFor(rail)
  const label = usePanelLabel(rail, titleKey)
  const epoch = useModuleEpoch(rail)
  const sidebarCollapsed = useSettingsStore((s) => s.settings.appearance.sidebarCollapsed)
  // The API Workspace is collections + request/response: its sidebar lives outside the panel, as in the main window.
  const showSidebar = isWorkspaceRail(rail) && hydrated && !sidebarCollapsed
  // Links from the code (Code Studio, other windows) reach this module here.
  useEffect(() => { startModuleActionListener() }, [])
  // What an agent prepares for this module must show here, not in the main window.
  useEffect(() => startAgentAppSync(rail), [rail])
  // Closing (X, Bring back, or quitting adOmnia) first writes the edits still queued here.
  useEffect(() => closeAfterSavingOnRequest(rail), [rail])

  // Panels that read the active rail behave as if they were selected in the main window. Startup
  // restores the main window's last rail, so the rail stays pinned to this window's module.
  useEffect(() => {
    useAppStore.setState({ activeRail: rail })
    return useAppStore.subscribe((state) => { if (state.activeRail !== rail) useAppStore.setState({ activeRail: rail }) })
  }, [rail])
  useEffect(() => { document.title = `${label} · adOmnia` }, [label])

  return (
    <ErrorBoundary>
      <ThemeProvider>
        <div className="flex h-screen w-screen flex-col overflow-hidden bg-surface-0">
          <div {...titlebar.props} className={`flex h-10 shrink-0 items-center gap-2 border-b border-border-1 bg-surface-1 pl-3 ${titlebar.active ? 'app-titlebar' : 'pr-3'}`}>
            <span className="flex-1 px-1 text-[11px] font-semibold uppercase tracking-[0.12em] text-text-2">{label}</span>
            <Suspense fallback={null}><RequestRoutePicker /></Suspense>
            <button
              type="button"
              onClick={() => void closePanelWindow(rail)}
              title={tr('Bring back to the main window')}
              aria-label={tr('Bring back to the main window')}
              className="flex h-6 items-center gap-1.5 rounded px-2 text-[11px] text-text-3 transition-colors hover:bg-surface-3 hover:text-text-1"
            >
              <ArrowDownToLine size={12} />{tr('Bring back to the main window')}
            </button>
            <TitlebarWindowControls />
          </div>
          <div className="flex min-h-0 flex-1">
            {showSidebar && <WorkspaceSidebarColumn />}
            <div key={epoch} className="flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden">
              {isWorkspaceRail(rail) && !hydrated ? <Loading /> : <Suspense fallback={<Loading />}>{component}</Suspense>}
            </div>
          </div>
        </div>
        <ConfirmDialogHost />
        <ToastStack />
        <Suspense fallback={null}><RemoteSSHDialogHost /></Suspense>
      </ThemeProvider>
    </ErrorBoundary>
  )
}
