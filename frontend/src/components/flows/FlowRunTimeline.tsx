import '@/styles/studioNothing.css'
import { CheckCircle2, Loader2, XCircle } from 'lucide-react'
import { type RunEntry } from '@/lib/flowRunner'
import { handleKeyboardActivation } from '@/lib/accessibility'
import { cn } from '@/lib/utils'

export function FlowRunTimeline({ entries, running, selectedNodeId, onSelect, onClear }: {
  entries: RunEntry[]
  running: boolean
  selectedNodeId: string | null
  onSelect: (id: string) => void
  onClear: () => void
}) {
  const success = entries.length > 0 && entries.every((entry) => entry.status !== 'failed')
  const total = entries.reduce((sum, entry) => sum + entry.durationMs, 0)

  return (
    <div className="flex min-h-0 flex-1 flex-col bg-surface-1">
      <div className="flex h-[34px] flex-shrink-0 items-center gap-2.5 pr-2">
        <div className="flex h-full min-w-0 flex-1 items-center gap-2.5 px-4">
          {running && <span className="inline-flex shrink-0 items-center gap-1.5 text-[11px] text-accent"><Loader2 size={11} className="animate-spin" /> Running</span>}
          {!running && entries.length > 0 && (
            <span className={cn('inline-flex shrink-0 items-center gap-1.5 text-[11px]', success ? 'text-success' : 'text-error')}>
              {success ? <CheckCircle2 size={11} /> : <XCircle size={11} />}{success ? 'Success' : 'Failed'}
            </span>
          )}
          <span className="truncate text-[11px] text-text-3">{entries.length} steps{entries.length > 0 ? ` · ${Math.round(total)} ms` : ''}</span>
        </div>
        <button type="button" onClick={onClear} disabled={entries.length === 0} className="rounded-md px-2 py-1 text-[11px] text-text-3 hover:bg-surface-2 hover:text-text-1 disabled:opacity-40">Clear</button>
      </div>

        <div className="min-h-0 flex-1 overflow-auto border-t border-border-1">
          {entries.length === 0 ? (
            <div className="grid h-full place-items-center text-xs text-text-3">{running ? 'Executing flow...' : 'Run the flow to populate this timeline.'}</div>
          ) : (
            <table className="w-full border-collapse text-xs">
              <thead className="sticky top-0 z-10 bg-surface-1">
                <tr className="border-b border-border-1 text-left text-[10px] uppercase tracking-[0.12em] text-text-4">
                  <th className="w-14 px-4 py-2">Step</th>
                  <th className="px-4 py-2">Name</th>
                  <th className="w-24 px-4 py-2">Status</th>
                  <th className="w-20 px-4 py-2">HTTP</th>
                  <th className="w-24 px-4 py-2">Duration</th>
                  <th className="px-4 py-2">Error</th>
                </tr>
              </thead>
              <tbody>
                {entries.map((entry, index) => (
                  <tr
                    key={entry.id}
                    role="button"
                    tabIndex={0}
                    aria-label={`Inspect ${entry.nodeLabel} execution`}
                    onClick={() => onSelect(entry.nodeId)}
                    onKeyDown={(event) => handleKeyboardActivation(event, () => onSelect(entry.nodeId))}
                    className={cn('cursor-pointer border-b border-border-1 hover:bg-surface-2/70 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-accent', selectedNodeId === entry.nodeId && 'bg-accent/10')}
                  >
                    <td className="px-4 py-2 font-mono text-[11px] text-text-3">{String(index + 1).padStart(2, '0')}</td>
                    <td className="px-4 py-2 text-text-1">{entry.nodeLabel}</td>
                    <td className="px-4 py-2">
                      <span className={cn('inline-flex items-center gap-1.5 text-[11px]', entry.status === 'success' ? 'text-success' : entry.status === 'failed' ? 'text-error' : 'text-warning')}>
                        <span className={cn('h-[5px] w-[5px] rounded-full', entry.status === 'success' ? 'bg-success' : entry.status === 'failed' ? 'bg-error' : 'bg-warning')} />
                        {entry.status}
                      </span>
                    </td>
                    <td className="px-4 py-2 font-mono text-text-3">{entry.httpStatus ?? '-'}</td>
                    <td className="px-4 py-2 font-mono text-text-3">{Math.round(entry.durationMs)}ms</td>
                    <td className="max-w-[360px] truncate px-4 py-2 text-error">{entry.error ?? ''}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        </div>
    </div>
  )
}
