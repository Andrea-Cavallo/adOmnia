import { Loader2, Maximize2, Play, Square, X } from 'lucide-react'
import { enterApiCodeSplit } from '@/lib/api-code-link/actions'
import { useDebugPopup } from '@/lib/devsession/sendTab'
import { cn } from '@/lib/utils'
import { useAppStore } from '@/stores/app'
import { useDevSessionStore } from '@/stores/devSession'
import { runForTab } from '@/stores/devSessionModel'
import { useTabsStore } from '@/stores/tabs'
import { basename } from './liveUi'

const PREVIEW_LIMIT = 1200

/** Pretty JSON when it is JSON, the text as it is otherwise. */
function preview(text: string): string {
  try { return JSON.stringify(JSON.parse(text), null, 2).slice(0, PREVIEW_LIMIT) } catch { return text.slice(0, PREVIEW_LIMIT) }
}

const close = () => useDebugPopup.setState({ tabId: null })

/**
 * The request being debugged, as a small card over Code Studio: the code, the frames and the
 * variables keep the whole window. Open shows the full request beside the code.
 */
export function DebugRequestPopup() {
  const tabId = useDebugPopup((state) => state.tabId)
  const visible = useAppStore((state) => state.activeRail === 'codestudio' && !state.splitView)
  const tab = useTabsStore((state) => state.tabs.find((item) => item.id === tabId))
  const progress = useDevSessionStore((state) => (tabId ? state.progress[tabId] : undefined))
  const run = useDevSessionStore((state) => (tabId ? runForTab(state, tabId) : null))
  const session = useDevSessionStore((state) => (run ? state.sessions[run.sessionId] : undefined))
  const step = useDevSessionStore((state) => state.step)
  const stop = useDevSessionStore((state) => state.stop)
  if (!tabId || !tab || !visible) return null

  const { request, response, loading } = tab
  const paused = loading && run?.state === 'paused' && session?.state === 'paused'
  const where = paused ? session?.pause ?? run?.hits[run.hits.length - 1] : undefined
  const done = !loading && !progress && response
  const failed = progress?.error ?? (done && response.error ? response.error.message : '')
  const status = failed ? 'Failed' : paused ? `Paused at ${basename(where?.relativePath || where?.file || '')}:${where?.line ?? ''}`
    : done ? `${response.status} ${response.statusText.replace(/^\d+\s*/, '')}` : progress?.message || 'Waiting for the response…'
  const tone = failed ? 'text-error' : paused ? 'text-warning' : done ? (response.status < 400 ? 'text-success' : 'text-error') : 'text-text-3'
  const text = failed || (done ? response.body : request.bodies[request.activeBodyIdx]?.raw ?? '')

  return (
    <section aria-label="Debugged request" className="fixed bottom-16 right-4 z-40 flex max-h-64 w-80 flex-col overflow-hidden rounded-lg border border-border-2 bg-surface-1 text-[12px] shadow-lg">
      <header className="flex h-8 shrink-0 items-center gap-2 border-b border-border-1 pl-3 pr-1">
        <span className="font-mono text-[11px] font-semibold text-accent">{request.method}</span>
        <span className="min-w-0 flex-1 truncate font-mono text-text-1" title={request.url}>{request.url.replace(/^(?:\{\{[^}]+\}\}|[a-z]+:\/\/[^/]+)/i, '') || '/'}</span>
        <button type="button" onClick={() => { close(); enterApiCodeSplit() }} aria-label="Open the full request" title="Open the full request beside the code" className="grid h-6 w-6 place-items-center rounded text-text-3 hover:bg-surface-3 hover:text-text-1"><Maximize2 size={12} /></button>
        <button type="button" onClick={close} aria-label="Close" title="Close" className="grid h-6 w-6 place-items-center rounded text-text-3 hover:bg-surface-3 hover:text-text-1"><X size={13} /></button>
      </header>
      <div role="status" aria-live="polite" className={cn('flex shrink-0 items-center gap-2 px-3 py-2 font-semibold', tone)}>
        {!done && !failed && !paused && <Loader2 size={12} className="shrink-0 animate-spin" aria-hidden="true" />}
        {paused && <span className="h-2 w-2 shrink-0 rounded-full bg-warning" aria-hidden="true" />}
        <span className="min-w-0 truncate">{status}</span>
        {/* Stopped at a breakpoint, the time is the developer's, not the service's. */}
        {done && !failed && !run?.hits.length && <span className="ml-auto shrink-0 font-normal text-text-3">{Math.round(response.ms)} ms</span>}
      </div>
      {text && <pre className="min-h-0 flex-1 overflow-auto whitespace-pre-wrap break-words px-3 pb-2 font-mono text-[12px] leading-[17px] text-text-2">{preview(text)}</pre>}
      {paused && session && (
        <footer className="flex shrink-0 gap-2 border-t border-border-1 p-2">
          <button type="button" onClick={() => void step(session.id, 'continue')} className="flex h-7 flex-1 items-center justify-center gap-1.5 rounded-md bg-accent/15 font-medium text-accent hover:bg-accent/25"><Play size={12} />Continue</button>
          <button type="button" onClick={() => void stop(session.id)} className="flex h-7 items-center gap-1.5 rounded-md px-3 text-error hover:bg-error/10"><Square size={11} />Stop</button>
        </footer>
      )}
    </section>
  )
}
