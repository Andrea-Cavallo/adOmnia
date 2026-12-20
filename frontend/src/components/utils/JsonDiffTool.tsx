import { cn } from '@/lib/utils'
import type { JsonDiffModel } from './jsonDiff'
import { diffCounts } from './jsonDiff'

export function JsonDiffTool({
  mode,
  left,
  right,
  xmlLeft,
  xmlRight,
  liveDiff,
  jsonPatch,
  onMode,
  onLeft,
  onRight,
  onXmlLeft,
  onXmlRight,
  onJsonPatch,
  fetchApi,
}: {
  mode: 'json' | 'xml'
  left: string
  right: string
  xmlLeft: string
  xmlRight: string
  liveDiff: JsonDiffModel
  jsonPatch: string
  onMode: (mode: 'json' | 'xml') => void
  onLeft: (value: string) => void
  onRight: (value: string) => void
  onXmlLeft: (value: string) => void
  onXmlRight: (value: string) => void
  onJsonPatch: (value: string) => void
  fetchApi: (path: string, body?: object) => Promise<unknown>
}) {
  const liveDiffCounts = diffCounts(liveDiff.rows)
  return (
    <div className="flex flex-col gap-4">
      <div className="inline-flex self-start overflow-hidden rounded border border-border-2 bg-surface-1">
        {(['json', 'xml'] as const).map((item) => (
          <button
            key={item}
            onClick={() => onMode(item)}
            className={cn(
              'px-3 py-1.5 text-xs font-semibold uppercase tracking-wider transition-colors',
              mode === item ? 'bg-accent text-white' : 'text-text-3 hover:bg-surface-2 hover:text-text-1',
            )}
          >
            {item}
          </button>
        ))}
      </div>

      <div className="grid grid-cols-2 gap-3">
        <div className="flex min-w-0 flex-col gap-1">
          <label htmlFor="utils-diff-left" className="text-[10px] font-semibold uppercase tracking-wider text-text-4">Left</label>
          <textarea
            id="utils-diff-left"
            value={mode === 'json' ? left : xmlLeft}
            onChange={(e) => mode === 'json' ? onLeft(e.target.value) : onXmlLeft(e.target.value)}
            placeholder={mode === 'json' ? 'Left JSON' : 'Left XML'}
            rows={16}
            className="min-h-[360px] px-3 py-2 bg-surface-2 border border-border-2 rounded text-xs text-text-1 font-mono leading-relaxed focus:border-accent outline-none resize-y"
            spellCheck={false}
          />
        </div>
        <div className="flex min-w-0 flex-col gap-1">
          <label htmlFor="utils-diff-right" className="text-[10px] font-semibold uppercase tracking-wider text-text-4">Right</label>
          <textarea
            id="utils-diff-right"
            value={mode === 'json' ? right : xmlRight}
            onChange={(e) => mode === 'json' ? onRight(e.target.value) : onXmlRight(e.target.value)}
            placeholder={mode === 'json' ? 'Right JSON' : 'Right XML'}
            rows={16}
            className="min-h-[360px] px-3 py-2 bg-surface-2 border border-border-2 rounded text-xs text-text-1 font-mono leading-relaxed focus:border-accent outline-none resize-y"
            spellCheck={false}
          />
        </div>
      </div>
      <div className={cn(
        'rounded border px-3 py-2 text-xs',
        liveDiff.error
          ? 'border-error/30 bg-error/10 text-error'
          : liveDiff.equal
            ? 'border-success/30 bg-success/10 text-success'
            : 'border-warning/30 bg-warning/10 text-warning',
      )}>
        <span className="font-semibold">
          {liveDiff.error ? `Invalid ${mode.toUpperCase()}` : liveDiff.equal ? 'No differences' : `${liveDiff.rows.length} differences found`}
        </span>
      </div>
      {mode === 'json' && !liveDiff.error && <div className="flex flex-col gap-2">
        <button onClick={async () => {
          const data = await fetchApi('/json/diff', { left: JSON.parse(left), right: JSON.parse(right) })
          onJsonPatch(data ? JSON.stringify(data, null, 2) : 'Backend diff unavailable')
        }} className="self-start rounded border border-border-2 bg-surface-2 px-3 py-1.5 text-xs text-text-2 hover:border-accent/40 hover:text-text-1">Generate RFC 6902 patch</button>
        {jsonPatch && <pre className="max-h-64 overflow-auto rounded border border-border-1 bg-surface-1 p-3 text-xs text-text-2 font-mono whitespace-pre-wrap">{jsonPatch}</pre>}
      </div>}
      {liveDiff.error && (
        <pre className="rounded border border-error/30 bg-error/10 px-3 py-2 text-xs text-error whitespace-pre-wrap">{liveDiff.error}</pre>
      )}
      {!liveDiff.error && liveDiff.rows.length > 0 && (
        <div className="grid grid-cols-1 gap-2">
          {liveDiff.rows.slice(0, 24).map((row) => (
            <div
              key={`visual-${row.status}-${row.path}`}
              className={cn(
                'rounded border px-3 py-2',
                row.status === 'added' && 'border-success/25 bg-success/8',
                row.status === 'removed' && 'border-error/25 bg-error/8',
                row.status === 'changed' && 'border-warning/25 bg-warning/8',
              )}
            >
              <div className="mb-2 flex items-center gap-2">
                <span className={cn(
                  'rounded px-1.5 py-0.5 font-mono text-[10px] font-bold uppercase',
                  row.status === 'added' && 'bg-success/15 text-success',
                  row.status === 'removed' && 'bg-error/15 text-error',
                  row.status === 'changed' && 'bg-warning/15 text-warning',
                )}>{row.status}</span>
                <span className="min-w-0 truncate font-mono text-xs text-text-2">{row.path}</span>
              </div>
              <div className="grid grid-cols-2 gap-2">
                <pre className="max-h-28 overflow-auto whitespace-pre-wrap break-words rounded border border-error/20 bg-surface-0 px-2 py-1.5 font-mono text-xs text-error">{row.left || '-'}</pre>
                <pre className="max-h-28 overflow-auto whitespace-pre-wrap break-words rounded border border-success/20 bg-surface-0 px-2 py-1.5 font-mono text-xs text-success">{row.right || '-'}</pre>
              </div>
            </div>
          ))}
        </div>
      )}
      {!liveDiff.error && (
        <div className="overflow-hidden rounded border border-border-1 bg-surface-1">
          <div className="grid grid-cols-4 gap-0 border-b border-border-1 bg-surface-2 px-3 py-2 text-[10px] uppercase tracking-wider text-text-4">
            <span>Total</span>
            <span>Changed</span>
            <span>Added</span>
            <span>Removed</span>
          </div>
          <div className="grid grid-cols-4 gap-0 px-3 py-2 font-mono text-xs">
            <span className="text-text-1">{liveDiff.rows.length}</span>
            <span className="text-warning">{liveDiffCounts.changed}</span>
            <span className="text-success">{liveDiffCounts.added}</span>
            <span className="text-error">{liveDiffCounts.removed}</span>
          </div>
        </div>
      )}
      {!liveDiff.error && liveDiff.rows.length > 0 && (
        <div className="overflow-hidden rounded border border-border-1 bg-surface-1">
          <div className="grid grid-cols-[86px_1.4fr_1fr_1fr] gap-0 border-b border-border-1 bg-surface-2 px-3 py-2 text-[10px] uppercase tracking-wider text-text-4">
            <span>Status</span>
            <span>Path</span>
            <span>Left</span>
            <span>Right</span>
          </div>
          <div className="max-h-[420px] overflow-auto">
            {liveDiff.rows.map((row) => (
              <div
                key={`${row.status}-${row.path}`}
                className={cn(
                  'grid grid-cols-[86px_1.4fr_1fr_1fr] gap-0 border-b border-border-1/40 px-3 py-2 text-xs last:border-b-0',
                  row.status === 'added' && 'bg-success/8',
                  row.status === 'removed' && 'bg-error/8',
                  row.status === 'changed' && 'bg-warning/8',
                )}
              >
                <span className={cn(
                  'font-mono text-[10px] font-semibold uppercase',
                  row.status === 'added' && 'text-success',
                  row.status === 'removed' && 'text-error',
                  row.status === 'changed' && 'text-warning',
                )}>
                  {row.status}
                </span>
                <span className="min-w-0 truncate font-mono text-text-2">{row.path}</span>
                <span className="min-w-0 whitespace-pre-wrap break-words border-l border-border-1/50 pl-2 font-mono text-error">{row.left || '-'}</span>
                <span className="min-w-0 whitespace-pre-wrap break-words border-l border-border-1/50 pl-2 font-mono text-success">{row.right || '-'}</span>
              </div>
            ))}
          </div>
        </div>
      )}
    </div>
  )
}
