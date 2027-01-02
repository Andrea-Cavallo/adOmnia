import { useEffect, useMemo, useState } from 'react'
import { Bug, FileCode, Loader2, RefreshCw, Send } from 'lucide-react'
import type { DevEntity } from '@/lib/devcontext-api'
import { routeHandlerLocation } from '@/lib/devsession/routeMatch'
import { useCodeStudioStore } from '@/stores/codeStudio'
import { useCodeStudioDebugStore } from '@/stores/codeStudioDebug'
import { useDevContextStore } from '@/stores/devcontext'

/** Lines after the handler declaration where an existing breakpoint already stops the request. */
const HANDLER_BREAKPOINT_WINDOW = 40

const METHOD_TONE: Record<string, string> = {
  GET: 'text-success', POST: 'text-accent', PUT: 'text-warning', PATCH: 'text-warning', DELETE: 'text-danger',
}

/** Routes in a stable reading order: by path, then by method. */
export function sortedRoutes(entities: DevEntity[]): DevEntity[] {
  return entities
    .filter((entity) => entity.kind === 'route')
    .sort((a, b) => (a.attrs.path ?? '').localeCompare(b.attrs.path ?? '') || (a.attrs.method ?? '').localeCompare(b.attrs.method ?? ''))
}

/** Debug Request runs the service under Delve, so only Go handlers offer it. */
export function canDebugRoute(route: DevEntity): boolean {
  return routeHandlerLocation(route).file.endsWith('.go')
}

/** A breakpoint on the handler, unless one already sits in its first lines: Debug must stop inside it. */
async function ensureHandlerBreakpoint(sessionId: string, route: DevEntity): Promise<void> {
  const { file, line } = routeHandlerLocation(route)
  if (!file) return
  const debug = useCodeStudioDebugStore.getState()
  await debug.loadBreakpoints(sessionId)
  const existing = useCodeStudioDebugStore.getState().breakpoints[sessionId]?.[file] ?? []
  if (existing.some((item) => item.line >= line && item.line <= line + HANDLER_BREAKPOINT_WINDOW)) return
  await debug.putBreakpoint(sessionId, file, { line })
}

async function runRoute(sessionId: string, route: DevEntity, action: 'debug' | 'send'): Promise<void> {
  if (action === 'debug') await ensureHandlerBreakpoint(sessionId, route)
  const { runHandlerAction } = await import('@/lib/devsession/codeToApi')
  await runHandlerAction(sessionId, route, action)
}

function RouteRow({ sessionId, route }: { sessionId: string; route: DevEntity }) {
  const method = (route.attrs.method ?? 'ANY').toUpperCase()
  const location = routeHandlerLocation(route)
  const debuggable = canDebugRoute(route)
  const [busy, setBusy] = useState(false)
  const act = (action: 'debug' | 'send') => {
    setBusy(true)
    void runRoute(sessionId, route, action).finally(() => setBusy(false))
  }
  const openSource = () => { if (location.file) void useCodeStudioStore.getState().openLocation(location.file, location.line, 1) }
  return (
    <li className="group flex h-7 items-center gap-2 px-2 hover:bg-surface-3">
      <span className={`w-12 shrink-0 font-mono text-[10.5px] font-semibold ${METHOD_TONE[method] ?? 'text-text-3'}`}>{method}</span>
      <button type="button" onClick={() => (debuggable ? act('debug') : act('send'))} disabled={busy}
        title={debuggable ? `Debug ${method} ${route.attrs.path}: run the service under Delve, send the request and stop in ${location.name}` : `Send ${method} ${route.attrs.path}`}
        className="min-w-0 flex-1 truncate text-left font-mono text-[11.5px] text-text-1 hover:text-accent disabled:opacity-60">
        {route.attrs.path ?? route.label}
      </button>
      <span className="hidden min-w-0 max-w-[40%] truncate text-[10.5px] text-text-4 md:inline" title={`${location.file}:${location.line}`}>{location.name}</span>
      <span className="flex shrink-0 items-center gap-0.5">
        {busy && <Loader2 size={12} className="animate-spin text-text-3" aria-label="Working" />}
        {debuggable && (
          <button type="button" onClick={() => act('debug')} disabled={busy} aria-label={`Debug ${method} ${route.attrs.path}`}
            title="Debug Request: run under Delve, send the request, stop in the handler"
            className="flex h-5 items-center gap-1 rounded px-1.5 text-[10.5px] font-semibold text-warning hover:bg-warning/10 disabled:opacity-40">
            <Bug size={11} aria-hidden="true" />Debug
          </button>
        )}
        <button type="button" onClick={() => act('send')} disabled={busy} aria-label={`Send ${method} ${route.attrs.path}`} title="Send the request in API Workspace beside the code"
          className="grid h-5 w-5 place-items-center rounded text-text-3 hover:bg-surface-4 hover:text-text-1 disabled:opacity-40">
          <Send size={11} aria-hidden="true" />
        </button>
        <button type="button" onClick={openSource} disabled={!location.file} aria-label={`Open the handler of ${method} ${route.attrs.path}`} title={`${location.file}:${location.line}`}
          className="grid h-5 w-5 place-items-center rounded text-text-3 hover:bg-surface-4 hover:text-text-1 disabled:opacity-40">
          <FileCode size={11} aria-hidden="true" />
        </button>
      </span>
    </li>
  )
}

/**
 * Route map: every HTTP route the Developer Context found in the project, one click from a
 * breakpoint in its handler. It is the first thing shown after opening a folder from the Hub.
 */
export function CodeStudioRoutesPanel({ sessionId }: { sessionId: string }) {
  const snapshot = useDevContextStore((state) => state.snapshots[sessionId])
  const error = useDevContextStore((state) => state.errors[sessionId])
  const [rescanning, setRescanning] = useState(false)
  useEffect(() => { void useDevContextStore.getState().ensure(sessionId) }, [sessionId])
  const routes = useMemo(() => sortedRoutes(snapshot?.entities ?? []), [snapshot])
  const debuggable = routes.some((route) => canDebugRoute(route))
  const rescan = () => {
    setRescanning(true)
    void useDevContextStore.getState().rescan(sessionId).finally(() => setRescanning(false))
  }

  return (
    <div className="flex h-full min-h-0 flex-col text-[11px]">
      <div className="flex h-8 shrink-0 items-center gap-2 border-b border-border-1 px-2">
        <span className="font-medium text-text-2">HTTP routes</span>
        {snapshot && <span className="rounded-full bg-surface-3 px-1.5 text-[10px] text-text-3">{routes.length}</span>}
        {debuggable && <span className="min-w-0 truncate text-[10.5px] text-text-4">Click a route to stop in its handler.</span>}
        <button type="button" onClick={rescan} disabled={rescanning} title="Scan the project again" aria-label="Scan the project again"
          className="ml-auto rounded p-1 text-text-3 hover:bg-surface-3 disabled:opacity-40">
          {rescanning ? <Loader2 size={12} className="animate-spin" /> : <RefreshCw size={12} />}
        </button>
      </div>
      {error && <p className="p-3 text-danger">{error}</p>}
      {!snapshot && !error && <p className="flex items-center gap-2 p-3 text-text-4"><Loader2 size={12} className="animate-spin" />Looking for routes…</p>}
      {snapshot && routes.length === 0 && (
        <p className="p-3 text-text-4">No HTTP routes found. adOmnia reads the source without running it: Go (net/http, Gin, Echo, Chi, Fiber), Java (Spring), Python (FastAPI, Flask) and Node (Express).</p>
      )}
      {routes.length > 0 && (
        <ul className="min-h-0 flex-1 overflow-auto py-1">
          {routes.map((route) => <RouteRow key={route.id} sessionId={sessionId} route={route} />)}
        </ul>
      )}
    </div>
  )
}
