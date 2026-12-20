import { HTTP_DESCRIPTIONS, HTTP_STATUS, statusClass } from './httpStatus'

const copy = (s: string) => navigator.clipboard.writeText(s).catch(() => {})

export function HttpStatusTool({
  filter,
  onFilter,
}: {
  filter: string
  onFilter: (value: string) => void
}) {
  return (
    <div className="flex flex-col gap-3">
      <input value={filter} onChange={(e) => onFilter(e.target.value)} placeholder="Filter by code or keyword..." className="h-8 px-3 bg-surface-2 border border-border-2 rounded text-xs text-text-1 focus:border-accent outline-none" />
      <div className="border border-border-1 rounded overflow-hidden bg-surface-0">
        <div className="grid grid-cols-[72px_190px_1fr] gap-0 px-3 py-2 text-[10px] uppercase tracking-wider text-text-4 border-b border-border-1 bg-surface-1">
          <span>Code</span>
          <span>Status</span>
          <span>When to use it</span>
        </div>
        <div className="divide-y divide-border-1/40">
          {HTTP_STATUS.filter((s) => {
            const query = filter.toLowerCase().trim()
            const detail = HTTP_DESCRIPTIONS[s.code] ?? ''
            return !query
              || String(s.code).includes(query)
              || s.text.toLowerCase().includes(query)
              || s.category.toLowerCase().includes(query)
              || detail.toLowerCase().includes(query)
          }).map((s) => (
            <button
              key={s.code}
              onClick={() => copy(String(s.code))}
              className="w-full grid grid-cols-[72px_190px_1fr] gap-0 px-3 py-2.5 text-left hover:bg-surface-2/60 transition-colors"
              title="Copy status code"
            >
              <span className={`font-mono text-xs font-semibold ${statusClass(s.code)}`}>{s.code}</span>
              <span className="text-xs font-semibold text-text-1">{s.text}</span>
              <span className="text-xs text-text-3">{HTTP_DESCRIPTIONS[s.code] ?? s.category}</span>
            </button>
          ))}
        </div>
      </div>
    </div>
  )
}
