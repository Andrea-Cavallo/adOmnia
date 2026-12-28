import { isRemoteSessionId } from '@/lib/code-studio/remoteSession'
import { GitActivity, servicePath } from '../GitActivity'
import { useEffect, useMemo, useRef, useState } from 'react'
import { Camera, Globe, RefreshCw, ScrollText, Square } from 'lucide-react'
import { useSnapshotsDrawer } from './CodeStudioSnapshots'
import { openWorkspaceApi, openWorkspaceLogs, workspaceServices } from '@/lib/devsession/workspaceFlow'
import { streamSessionToLogInspector } from '@/lib/devsession/logInspectorSource'
import { showModule } from '@/lib/moduleRouting'
import { showEntityNotice } from '@/lib/entities/notice'
import { type LiveSession } from '@/lib/devsession-api'
import { useDevSessionStore } from '@/stores/devSession'
import { useCodeStudioStore } from '@/stores/codeStudio'

/** One-click environment: while the workspace runs, its services with their ports, Open API and Open logs. */
export function CodeStudioWorkspaceBar({ goSessionId }: { goSessionId: string }) {
  const sessions = useDevSessionStore((state) => state.sessions)
  const stopSession = useDevSessionStore((state) => state.stop)
  const restartRun = useCodeStudioStore((state) => state.restartRun)
  const services = useMemo(() => workspaceServices(sessions, goSessionId), [sessions, goSessionId])
  const [openServiceId, setOpenServiceId] = useState<string | null>(null)
  const barRef = useRef<HTMLDivElement>(null)

  useEffect(() => {
    if (!openServiceId) return
    const onPointerDown = (event: MouseEvent) => {
      if (barRef.current && !barRef.current.contains(event.target as Node)) setOpenServiceId(null)
    }
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') setOpenServiceId(null)
    }
    document.addEventListener('mousedown', onPointerDown)
    document.addEventListener('keydown', onKeyDown)
    return () => {
      document.removeEventListener('mousedown', onPointerDown)
      document.removeEventListener('keydown', onKeyDown)
    }
  }, [openServiceId])

  if (services.length === 0) return null
  const fail = (error: unknown) => showEntityNotice(`Open API failed: ${error instanceof Error ? error.message : String(error)}`)

  const openSingleLogs = (session: LiveSession) => {
    streamSessionToLogInspector(session.id, session.service)
    showModule('loginspector')
    setOpenServiceId(null)
  }

  const openSingleApi = () => {
    setOpenServiceId(null)
    void openWorkspaceApi(goSessionId).catch(fail)
  }

  const restartSingleService = async (session: LiveSession) => {
    setOpenServiceId(null)
    try {
      if (session.kind === 'run' && session.resourceId) {
        await restartRun(session.resourceId)
        showEntityNotice(`Restarting ${session.service}…`)
      } else {
        await stopSession(session.id)
        showEntityNotice(`Stopped ${session.service}.`)
      }
    } catch (error) {
      showEntityNotice(`Restart ${session.service} failed: ${error instanceof Error ? error.message : String(error)}`)
    }
  }

  return (
    <div ref={barRef} role="region" aria-label="Running workspace" className="relative flex shrink-0 items-center gap-2 border-b border-border-1 bg-[var(--gs-island)] px-3 py-1 text-[11px] text-text-3">
      <span className="font-semibold uppercase tracking-[0.12em] text-[10px] text-text-4">Workspace</span>
      <ul className="flex min-w-0 flex-1 items-center gap-1.5 overflow-x-auto no-scrollbar">
        {services.map((session) => {
          const isOpen = openServiceId === session.id
          return (
            <li key={session.id} className="relative flex items-center shrink-0">
              <button
                type="button"
                aria-haspopup="menu"
                aria-expanded={isOpen}
                onClick={() => setOpenServiceId(isOpen ? null : session.id)}
                className={`flex shrink-0 items-center gap-1 rounded border px-1.5 py-0.5 transition-colors cursor-pointer ${isOpen ? 'border-accent/60 bg-surface-2 text-text-1' : 'border-border-1 hover:border-accent/50 hover:bg-surface-2/80'}`}
                title={session.portSource ? `${session.service} — Port detected from ${session.portSource} (click for logs, routes, restart)` : `${session.service} — Click for logs, routes, restart`}
              >
                <span className={`h-1.5 w-1.5 rounded-full ${session.state === 'running' ? 'bg-success' : session.state === 'paused' ? 'bg-warning' : 'bg-text-4'}`} aria-hidden="true" />
                <span className="text-text-1">{session.service}</span>
                <span className="font-mono text-text-3">{session.port ? `:${session.port}` : '…'}</span>
              </button>
              {!isRemoteSessionId(session.goSessionId) && <GitActivity path={servicePath(session)} compact />}
              {isOpen && (
                <div
                  role="menu"
                  aria-label={`${session.service} actions`}
                  className="fixed z-40 mt-1 w-48 rounded-lg border border-border-1 bg-surface-1 p-1 text-[11px] shadow-xl"
                >
                  <div className="border-b border-border-1/70 px-2 py-1.5">
                    <div className="flex items-center justify-between gap-2 font-medium text-text-1">
                      <span className="truncate">{session.service}</span>
                      <span className="font-mono text-[10px] text-text-3">{session.port ? `:${session.port}` : 'pending'}</span>
                    </div>
                    <div className="mt-0.5 text-[10px] text-text-4">
                      {session.state}{session.portSource ? ` · ${session.portSource}` : ''}
                    </div>
                  </div>
                  <button
                    type="button"
                    role="menuitem"
                    onClick={() => openSingleLogs(session)}
                    className="flex w-full items-center gap-2 rounded px-2 py-1.5 text-left text-text-2 hover:bg-surface-2 hover:text-text-1"
                  >
                    <ScrollText size={12} className="shrink-0 text-text-3" />
                    <span>View service logs</span>
                  </button>
                  <button
                    type="button"
                    role="menuitem"
                    onClick={openSingleApi}
                    className="flex w-full items-center gap-2 rounded px-2 py-1.5 text-left text-text-2 hover:bg-surface-2 hover:text-text-1"
                  >
                    <Globe size={12} className="shrink-0 text-text-3" />
                    <span>Open discovered routes</span>
                  </button>
                  <button
                    type="button"
                    role="menuitem"
                    onClick={() => void restartSingleService(session)}
                    className="flex w-full items-center gap-2 rounded px-2 py-1.5 text-left text-text-2 hover:bg-surface-2 hover:text-text-1"
                  >
                    {session.kind === 'run' && session.resourceId ? (
                      <>
                        <RefreshCw size={12} className="shrink-0 text-text-3" />
                        <span>Restart service</span>
                      </>
                    ) : (
                      <>
                        <Square size={12} className="shrink-0 text-text-3" />
                        <span>Stop service</span>
                      </>
                    )}
                  </button>
                </div>
              )}
            </li>
          )
        })}
      </ul>
      <button type="button" onClick={() => void openWorkspaceApi(goSessionId).catch(fail)} className="code-studio-widget h-6 gap-1 px-2" title="The detected routes as requests in the API Workspace, linked to the running service">
        <Globe size={12} /> Open API
      </button>
      <button type="button" onClick={() => openWorkspaceLogs(goSessionId)} className="code-studio-widget h-6 gap-1 px-2" title="Every running service of this project in the Log Inspector">
        <ScrollText size={12} /> Open logs
      </button>
      <button type="button" onClick={() => useSnapshotsDrawer.getState().setOpen(true)} className="code-studio-widget h-6 gap-1 px-2" title="Save goroutines, heap, requests, messages, SQL, logs and traces now, to compare before and after">
        <Camera size={12} /> Snapshot
      </button>
    </div>
  )
}
