import { useRef, useState } from 'react'
import { Search, Table2 } from 'lucide-react'
import { cn } from '@/lib/utils'
import { DialogBody, DialogContent, DialogFooter, DialogHeader, DialogOverlay } from '@/components/ui/dialog'
import { cellText } from './tableEdit'

interface SearchMatch {
  table: string
  columns: string[]
  rows: Record<string, unknown>[]
  limited: boolean
}

interface SearchResponse {
  matches: SearchMatch[]
  searched: number
  skipped: string[]
  timedOut: boolean
  durationMs: number
}

/** The backend caps one search at this many tables, so a large catalog is never scanned whole. */
const MAX_TABLES = 200

const FIELD = 'h-8 rounded-md border border-border-2 bg-surface-0 px-2.5 text-[12px] text-text-1 outline-none focus:border-accent'

/** Finds a value in the text columns of the chosen tables, bounded by table count, rows per table and the query timeout. */
export function ValueSearchDialog({ tables, search, onOpen, onClose }: {
  tables: string[]
  search: (body: { term: string; tables: string[]; perTable: number }, signal: AbortSignal) => Promise<unknown>
  onOpen: (table: string, columns: string[], term: string) => void
  onClose: () => void
}) {
  const [term, setTerm] = useState('')
  const [scope, setScope] = useState<Set<string>>(() => new Set(tables.slice(0, MAX_TABLES)))
  const [perTable, setPerTable] = useState(20)
  const [running, setRunning] = useState(false)
  const [error, setError] = useState('')
  const [result, setResult] = useState<SearchResponse | null>(null)
  const abort = useRef<AbortController | null>(null)

  const run = async () => {
    const controller = new AbortController()
    abort.current = controller
    setRunning(true); setError(''); setResult(null)
    try {
      setResult(await search({ term: term.trim(), tables: [...scope], perTable }, controller.signal) as SearchResponse)
    } catch (e) {
      setError(controller.signal.aborted ? 'Search cancelled.' : e instanceof Error ? e.message : String(e))
    } finally {
      abort.current = null
      setRunning(false)
    }
  }
  const toggle = (name: string) => setScope((current) => {
    const next = new Set(current)
    if (next.has(name)) next.delete(name)
    else if (next.size < MAX_TABLES) next.add(name)
    return next
  })

  return (
    <DialogOverlay open onClose={() => { abort.current?.abort(); onClose() }} className="z-[270]">
      <DialogContent size="xl">
        <DialogHeader><h3 className="flex items-center gap-2 text-[13px] font-semibold text-text-1"><Search size={14} className="text-accent" /> Search data in tables</h3></DialogHeader>
        <DialogBody className="grid min-h-0 grid-cols-[220px_1fr] gap-4">
          <div className="flex min-h-0 flex-col">
            <div className="mb-1.5 flex items-center justify-between text-[10.5px] text-text-4">
              <span>Scope · {scope.size}/{tables.length}</span>
              <span className="flex gap-2">
                <button type="button" className="hover:text-text-1" onClick={() => setScope(new Set(tables.slice(0, MAX_TABLES)))}>All</button>
                <button type="button" className="hover:text-text-1" onClick={() => setScope(new Set())}>None</button>
              </span>
            </div>
            <div className="max-h-[46vh] overflow-y-auto rounded-md border border-border-1 bg-surface-0 p-1">
              {tables.map((name) => (
                <label key={name} className="flex items-center gap-2 rounded px-1.5 py-1 font-mono text-[11px] text-text-2 hover:bg-surface-2">
                  <input type="checkbox" checked={scope.has(name)} onChange={() => toggle(name)} /> <span className="truncate">{name}</span>
                </label>
              ))}
            </div>
            {tables.length > MAX_TABLES && <p className="mt-1 text-[10px] text-text-4">At most {MAX_TABLES} tables per search.</p>}
          </div>
          <div className="flex min-h-0 flex-col gap-2">
            <form className="flex gap-2" onSubmit={(e) => { e.preventDefault(); if (!running) void run() }}>
              <input autoFocus aria-label="Value to find" value={term} onChange={(e) => setTerm(e.target.value)} placeholder="Text to find (case-insensitive)" className={cn(FIELD, 'flex-1 font-mono')} />
              <select aria-label="Rows per table" value={perTable} onChange={(e) => setPerTable(Number(e.target.value))} className={FIELD}>
                {[5, 20, 50, 100].map((n) => <option key={n} value={n}>{n} rows / table</option>)}
              </select>
              {running
                ? <button type="button" onClick={() => abort.current?.abort()} className="h-8 rounded-md border border-error/40 px-3 text-[11.5px] text-error hover:bg-error/10">Stop</button>
                : <button type="submit" disabled={term.trim().length < 2 || scope.size === 0} className="h-8 rounded-md bg-accent px-3 text-[11.5px] font-semibold text-white hover:bg-accent-hover disabled:opacity-40">Search</button>}
            </form>
            <p className="text-[10.5px] text-text-4">Only text columns are scanned, with the connection's query timeout. Stop cancels the query on the server.</p>
            {error && <div className="rounded border border-error/30 bg-error/8 px-2.5 py-2 text-[11px] text-error">{error}</div>}
            {running && <div className="text-[11px] text-text-3">Searching {scope.size} tables…</div>}
            {result && (
              <div className="min-h-0 flex-1 space-y-2 overflow-y-auto">
                <div className="text-[11px] text-text-3">
                  {result.matches.length} of {result.searched} tables match · {result.durationMs} ms
                  {result.timedOut && <span className="ml-1 text-warning">· stopped at the timeout, the rest was not searched</span>}
                </div>
                {result.matches.map((m) => (
                  <section key={m.table} className="rounded-md border border-border-1 bg-surface-0">
                    <header className="flex items-center gap-2 border-b border-border-1 px-2.5 py-1.5">
                      <Table2 size={12} className="text-accent" />
                      <span className="font-mono text-[11.5px] text-text-1">{m.table}</span>
                      <span className="text-[10.5px] text-text-4">{m.rows.length}{m.limited ? '+' : ''} rows · in {m.columns.join(', ')}</span>
                      <button type="button" onClick={() => onOpen(m.table, m.columns, term.trim())} className="ml-auto h-6 rounded border border-border-2 px-2 text-[10.5px] text-text-2 hover:bg-surface-2 hover:text-text-1">Open filtered</button>
                    </header>
                    <ul className="divide-y divide-border-1">
                      {m.rows.slice(0, 5).map((row, i) => (
                        <li key={i} className="truncate px-2.5 py-1 font-mono text-[10.5px] text-text-3">
                          {Object.entries(row).map(([k, v]) => `${k}=${cellText(v)}`).join('  ')}
                        </li>
                      ))}
                    </ul>
                  </section>
                ))}
                {result.skipped.length > 0 && (
                  <details className="text-[10.5px] text-text-4"><summary>{result.skipped.length} tables skipped</summary>{result.skipped.map((s) => <div key={s}>{s}</div>)}</details>
                )}
              </div>
            )}
          </div>
        </DialogBody>
        <DialogFooter>
          <button type="button" onClick={() => { abort.current?.abort(); onClose() }} className="h-8 rounded-md border border-border-2 px-3 text-[11.5px] text-text-2 hover:bg-surface-3">Close</button>
        </DialogFooter>
      </DialogContent>
    </DialogOverlay>
  )
}
