import { useCallback, useEffect } from 'react'
import { Events, Window } from '@wailsio/runtime'
import * as AppBindings from '../../../bindings/github.com/Andrea-Cavallo/adOmnia/app'
import { ErrorBoundary } from '@/components/layout/ErrorBoundary'
import { TitlebarWindowControls, useWindowTitlebar } from '@/components/layout/Titlebar'
import { ThemeProvider } from '@/components/themes/ThemeProvider'
import { ConfirmDialogHost } from '@/components/ui/ConfirmDialogHost'
import { ToastStack } from '@/components/ui/ToastStack'
import { useAppearance } from '@/hooks/useAppearance'
import { useAppInit } from '@/hooks/useAppInit'
import { useErrorToast } from '@/hooks/useErrorToast'
import { AgentView } from '@/lib/agent-space-api'
import { windowSearch } from '@/lib/panel-windows-api'
import { sendTranscript, useAgentSpaceStore } from '@/stores/agentSpace'
import { useSettingsStore } from '@/stores/settings'
import { ActivityView } from './ActivityView'
import { AgentPane } from './AgentPane'
import type { Say } from './agentUi'

const TRANSCRIPT_MS = 5000

/** The terminal or the activity of one agent in its own window. Closing it leaves the agent running. */
export function AgentWindow() {
  useAppInit()
  useAppearance()
  const titlebar = useWindowTitlebar()
  const params = new URLSearchParams(windowSearch())
  const [session, agentId, view, key] = ['session', 'agent', 'view', 'panel'].map((name) => params.get(name) ?? '')
  const italian = useSettingsStore((state) => state.settings.appearance.language === 'it')
  const say = useCallback<Say>((it, en) => (italian ? it : en), [italian])
  const { current, error, run, attach } = useAgentSpaceStore()
  useErrorToast(error || null, () => useAgentSpaceStore.setState({ error: '' }))
  useEffect(() => { void run(() => attach(session)) }, [run, attach, session])
  useEffect(() => {
    const send = () => { if (view === AgentView.AgentTerminal) sendTranscript(agentId) }
    const timer = setInterval(send, TRANSCRIPT_MS)
    const off = Events.On('panelwindow:close-requested', (event) => {
      if (event.data !== key) return
      send()
      void AppBindings.ConfirmPanelWindowClose(key)
    })
    return () => { clearInterval(timer); off() }
  }, [agentId, key, view])
  const agent = current?.session.agents?.find((item) => item.id === agentId)
  const title = agent ? `${agent.name} · ${view === AgentView.AgentActivity ? say('Attività', 'Activity') : say('Terminale', 'Terminal')}` : ''
  useEffect(() => { if (title) document.title = `${title} · adOmnia` }, [title])
  return (
    <ErrorBoundary>
      <ThemeProvider>
        <div className="flex h-screen w-screen flex-col overflow-hidden bg-surface-0">
          <div {...titlebar.props} className={`flex h-9 shrink-0 items-center gap-2 border-b border-border-1 bg-surface-1 pl-3 ${titlebar.active ? 'app-titlebar' : 'pr-3'}`}>
            <span className="min-w-0 flex-1 truncate text-[11px] font-semibold text-text-2">{title}{current && ` — ${current.project.project.name} / ${current.session.name}`}</span>
            <TitlebarWindowControls />
          </div>
          <div className="grid min-h-0 flex-1 p-1.5">
            {agent && current && (view === AgentView.AgentActivity
              ? <ActivityView say={say} agent={agent} />
              : <AgentPane say={say} agent={agent} projectFolder={current.project.project.folder} full={false} own onFull={() => void Window.ToggleFullscreen()} />)}
          </div>
        </div>
        <ConfirmDialogHost />
        <ToastStack />
      </ThemeProvider>
    </ErrorBoundary>
  )
}
