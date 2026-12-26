import { useState } from 'react'
import { ArrowDown, ArrowUp, ChevronDown, ChevronLeft, ChevronRight, Copy, Download, Filter, Upload, KeyRound, Lock, Plus, Rows3, Save, Undo2, Wrench, X, ListChecks } from 'lucide-react'
import { FilterConditions } from './FilterConditions'
import { filterSummary, hasEmptyFilterGroup } from './filters'
import { cn } from '@/lib/utils'
import { DialogBody, DialogContent, DialogFooter, DialogHeader, DialogOverlay } from '@/components/ui/dialog'
import { EMPTY_BROWSE, type BrowseState, type TableEditing } from './useTableEditing'

const BTN = 'flex h-7 items-center gap-1.5 rounded-md border border-border-2 px-2 text-[11px] text-text-2 hover:bg-surface-2 hover:text-text-1 disabled:opacity-40'
const FIELD = 'h-7 rounded-md border border-border-2 bg-surface-2 px-2 text-[11px] text-text-1 outline-none focus:border-accent/50'

interface EditBarProps {
  editing: TableEditing
  pageSize: number
  onStructure: () => void
  onImport?: () => void
  onExport?: () => void
  driver?: string
}

/** Table context above the grid: key, pending change set, filters and structure. */
export function EditBar({ editing, pageSize, onStructure, onImport, onExport, driver }: EditBarProps) {
  const [filtersOpen, setFiltersOpen] = useState(false)
  const [statements, setStatements] = useState<string[] | null>(null)
  const [changesOpen, setChangesOpen] = useState(false)
  const { table, blocker, active, count, issues, busy, error, browse, browsing } = editing
  if (!table) return null
  const filtered = browsing && (browse.filters.length > 0 || browse.sort.length > 0)
  const openPreview = async () => setStatements(await editing.preview())
  return (
    <div className="flex-none border-b border-border-1 bg-surface-1">
      <div className="flex min-h-9 flex-wrap items-center gap-2 px-3 py-1">
        <span className="flex items-center gap-1.5 font-mono text-[11px] text-text-2" title={table.columns.map((c) => `${c.name} ${c.type}${c.nullable ? '' : ' NOT NULL'}`).join('\n')}>
          <Rows3 size={12} className="text-accent" />
          {table.schema ? `${table.schema}.` : ''}{table.table}
        </span>
        {table.primaryKey.length > 0 && (
          <span className="flex items-center gap-1 text-[10.5px] text-text-4" title="Rows are identified by the primary key">
            <KeyRound size={11} /> {table.primaryKey.join(', ')}
          </span>
        )}
        {blocker && (
          <span className="flex items-center gap-1 text-[10.5px] text-warning" title={blocker}>
            <Lock size={11} /> Read-only view
          </span>
        )}
        <div className="ml-auto flex items-center gap-1">
          <button type="button" className={cn(BTN, filtered && 'border-accent/50 text-accent')} onClick={() => setFiltersOpen((v) => !v)} aria-expanded={filtersOpen}>
            <Filter size={12} /> Advanced filters{filtered ? ` · ${browse.filters.length + browse.sort.length}` : ''}
          </button>
          <button type="button" className={BTN} onClick={onStructure} title="Columns, indexes and constraints"><Wrench size={12} /> Structure</button>
          {onExport && <button type="button" className={BTN} onClick={onExport} title="Export every row to CSV, JSON, SQL or Excel"><Download size={12} /> Export</button>}
          {onImport && <button type="button" className={BTN} onClick={onImport} title="Import CSV/JSON into this table or run a SQL script"><Upload size={12} /> Import</button>}
          {active && <button type="button" className={BTN} onClick={editing.addRow} disabled={busy}><Plus size={12} /> Row</button>}
          {count > 0 && (
            <>
              <button type="button" className={cn(BTN, changesOpen && 'border-accent/50 text-accent')} onClick={() => setChangesOpen((v) => !v)} aria-expanded={changesOpen}
                title="Review pending changes with old and new values">
                <ListChecks size={12} />
                <span className="rounded bg-warning/15 px-1.5 py-0.5 text-[10.5px] font-medium text-warning">{editing.enabledCount}/{count}</span>
                {changesOpen ? <ChevronDown size={11} /> : <ChevronRight size={11} />}
              </button>
              <button type="button" className={BTN} onClick={() => void openPreview()} disabled={busy}>Preview SQL</button>
              <button type="button" className={BTN} onClick={editing.discard} disabled={busy}><Undo2 size={12} /> Discard</button>
              <button type="button" onClick={() => void editing.apply()} disabled={busy || issues.length > 0 || editing.enabledCount === 0}
                className="flex h-7 items-center gap-1.5 rounded-md bg-accent px-2.5 text-[11px] font-semibold text-white hover:bg-accent-hover disabled:opacity-40"
                title={issues.length ? issues.join('\n') : editing.enabledCount === 0 ? 'Every change is unchecked' : `Apply ${editing.enabledCount} change${editing.enabledCount === 1 ? '' : 's'} in one transaction`}>
                <Save size={12} /> Save{editing.enabledCount !== count ? ` (${editing.enabledCount})` : ''}
              </button>
            </>
          )}
        </div>
      </div>
      {blocker && active === false && count === 0 && <p className="px-3 pb-1.5 text-[10.5px] text-text-4">{blocker}</p>}
      {(error || issues.length > 0) && (
        <div className="mx-3 mb-2 whitespace-pre-wrap rounded border border-error/30 bg-error/8 px-2.5 py-1.5 font-mono text-[10.5px] text-error">{error || issues.join('\n')}</div>
      )}
      {browsing && browse.filters.length > 0 && <div className="flex flex-wrap items-center gap-1 px-3 pb-2" aria-label="Active filters">
        {browse.filters.map((filter, i) => <button key={i} type="button" onClick={() => setFiltersOpen(true)} title={filterSummary(filter)}
          className="max-w-80 truncate rounded border border-accent/30 bg-accent/10 px-2 py-1 text-[10px] text-text-2">
          {i > 0 ? browse.match.toUpperCase() + ' ' : ''}{filterSummary(filter)}
        </button>)}
      </div>}
      {filtersOpen && <FilterEditor editing={editing} pageSize={pageSize} driver={driver} />}
      {changesOpen && count > 0 && (
        <div className="border-t border-border-1 px-3 py-2">
          <p className="mb-1.5 text-[10.5px] text-text-4">Uncheck a change to exclude it from the next Save. Old → new values are shown for updates.</p>
          <ul className="max-h-48 space-y-0.5 overflow-y-auto">
            {editing.pendingItems.map((item) => (
              <li key={item.id} className={cn('flex items-center gap-2 rounded px-2 py-1 text-[11px]', item.excluded && 'opacity-40')}>
                <input
                  type="checkbox"
                  checked={!item.excluded}
                  onChange={() => editing.toggleExcluded(item.id)}
                  aria-label={`${item.excluded ? 'Include' : 'Exclude'} ${item.op} ${item.label}${item.column ? ` ${item.column}` : ''}`}
                  className="flex-none"
                />
                <span className={cn('flex-none rounded px-1.5 py-px text-[10px] font-medium', 
                  item.op === 'delete' ? 'bg-error/15 text-error' : item.op === 'insert' ? 'bg-success/15 text-success' : 'bg-warning/15 text-warning')}>
                  {item.op}
                </span>
                <span className="flex-none font-mono text-text-2">{item.label}</span>
                {item.column && <span className="flex-none font-mono text-text-1">{item.column}</span>}
                {item.op === 'update' && (
                  <span className="flex min-w-0 items-center gap-1 truncate font-mono text-[10.5px]">
                    <span className="truncate rounded bg-error/10 px-1 text-error line-through decoration-error/40">{item.oldValue === '' ? '∅' : item.oldValue}</span>
                    <span className="text-text-4">→</span>
                    <span className="truncate rounded bg-warning/15 px-1 text-warning">{item.newValue}</span>
                  </span>
                )}
                {item.op === 'insert' && item.newValue && (
                  <span className="min-w-0 truncate font-mono text-[10.5px] text-text-3">{item.newValue}</span>
                )}
              </li>
            ))}
          </ul>
        </div>
      )}
      {statements && (
        <DialogOverlay open onClose={() => setStatements(null)} className="z-[270]">
          <DialogContent size="lg">
            <DialogHeader><h3 className="text-[13px] font-semibold text-text-1">Changes to {table.table}</h3></DialogHeader>
            <DialogBody>
              <p className="mb-2 text-[11px] text-text-3">These statements run in one transaction. An update or delete that no longer matches exactly one row cancels them all.</p>
              <pre className="max-h-[50vh] overflow-auto rounded-md border border-border-1 bg-surface-0 p-3 font-mono text-[11px] leading-relaxed text-text-2">{statements.join(';\n') + ';'}</pre>
            </DialogBody>
            <DialogFooter>
              <button type="button" className={BTN} onClick={() => void navigator.clipboard.writeText(statements.join(';\n') + ';')}><Copy size={12} /> Copy</button>
              <button type="button" className={BTN} onClick={() => setStatements(null)}>Close</button>
            </DialogFooter>
          </DialogContent>
        </DialogOverlay>
      )}
    </div>
  )
}

function FilterEditor({ editing, pageSize, driver }: { editing: TableEditing; pageSize: number; driver?: string }) {
  const columns = editing.table?.columns.map((c) => c.name) ?? []
  const [draft, setDraft] = useState<BrowseState>(editing.browse)
  const run = (state: BrowseState) => { setDraft(state); void editing.runBrowse(state) }
  const page = Math.floor(editing.browse.offset / pageSize) + 1
  return (
    <form className="space-y-1.5 border-t border-border-1 px-3 py-2" onSubmit={(e) => { e.preventDefault(); if (!editing.busy && !hasEmptyFilterGroup(draft.filters)) run({ ...draft, offset: 0 }) }}>
      <FilterConditions filters={draft.filters} match={draft.match} columns={editing.table?.columns ?? []} driver={driver}
        onChange={(filters, match) => setDraft(d => ({ ...d, filters, match }))} />
      {hasEmptyFilterGroup(draft.filters) && <p role="alert" className="text-[11px] text-warning">Add a condition to each group or remove the empty group.</p>}
      {draft.sort.map((s, i) => (
        <div key={`s${i}`} className="flex items-center gap-1.5">
          <span className="w-12 text-[10.5px] text-text-4">{i === 0 ? 'Sort' : 'then'}</span>
          <select aria-label="Sort column" className={FIELD} value={s.column}
            onChange={(e) => setDraft((d) => ({ ...d, sort: d.sort.map((x, j) => (j === i ? { ...x, column: e.target.value } : x)) }))}>
            {columns.map((c) => <option key={c}>{c}</option>)}
          </select>
          <button type="button" className={FIELD} onClick={() => setDraft((d) => ({ ...d, sort: d.sort.map((x, j) => (j === i ? { ...x, desc: !x.desc } : x)) }))}>
            {s.desc ? <span className="flex items-center gap-1"><ArrowDown size={11} /> desc</span> : <span className="flex items-center gap-1"><ArrowUp size={11} /> asc</span>}
          </button>
          <button type="button" aria-label="Remove sort" className="grid h-7 w-7 place-items-center rounded text-text-4 hover:bg-surface-2 hover:text-text-1"
            onClick={() => setDraft((d) => ({ ...d, sort: d.sort.filter((_, j) => j !== i) }))}><X size={12} /></button>
        </div>
      ))}
      <div className="flex flex-wrap items-center gap-1.5 pt-0.5">
        <button type="button" className={BTN} onClick={() => setDraft((d) => ({ ...d, sort: [...d.sort, { column: columns[0] ?? '', desc: false }] }))}><Plus size={12} /> Sort</button>
        <button type="submit" disabled={editing.busy || hasEmptyFilterGroup(draft.filters)} className="flex h-7 items-center rounded-md bg-accent px-2.5 text-[11px] font-semibold text-white hover:bg-accent-hover disabled:opacity-40">Apply on server</button>
        {editing.browsing && <button type="button" className={BTN} onClick={() => run(EMPTY_BROWSE)}>Clear</button>}
        {editing.browsing && (
          <span className="ml-auto flex items-center gap-1 text-[10.5px] text-text-4">
            <button type="button" aria-label="Previous page" className={BTN} disabled={editing.browse.offset === 0 || editing.busy}
              onClick={() => run({ ...editing.browse, offset: Math.max(0, editing.browse.offset - pageSize) })}><ChevronLeft size={12} /></button>
            Server page {page}
            <button type="button" aria-label="Next page" className={BTN} disabled={editing.busy || !editing.more}
              onClick={() => run({ ...editing.browse, offset: editing.browse.offset + pageSize })}><ChevronRight size={12} /></button>
          </span>
        )}
      </div>
      {editing.statement && <code className="block truncate font-mono text-[10px] text-text-4" title={editing.statement}>{editing.statement}</code>}
    </form>
  )
}
