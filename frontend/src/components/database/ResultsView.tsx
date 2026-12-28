import { useRowSelection, RowDetails, type Selection } from './DatabaseTools'
import { useEffect, useMemo, useRef, useState, type MouseEvent as ReactMouseEvent } from 'react'
import { useSessionViewState } from '@/lib/sessionViewState'
import { Check, ChevronLeft, ChevronRight, Columns3, Copy, Download, ListTree, Maximize2, Minimize2, RefreshCw, Search, Trash2 } from 'lucide-react'
import { cn } from '@/lib/utils'
import { detectCellType, inferColumnKind, highlightedJson, type DbResult } from './dbShared'
import { flattenRow, normalizeCell } from './dbValue'
import { parsePlan } from './explainPlan'
import { PlanView } from './PlanView'
import { ValueCell } from './ValueCell'
import { ValueInspector, type CellInspectorRequest } from './ValueInspector'
import { useResultsFullscreen } from './useResultsFullscreen'
import { useWindowedRows } from './useWindowedRows'
import { useColumnWidths } from './useColumnWidths'
import { JsonTree } from '@/components/loginspector/JsonTree'
import { EditBar } from './edit/EditBar'
import { CellInput, InsertRow, PendingValue } from './edit/EditableCell'
import { StructureDialog } from './edit/StructureDialog'
import type { TableEditing } from './edit/useTableEditing'
import { cellText, validateCell, type CellValue } from './edit/tableEdit'
import { csvFormulaSafe } from '@/lib/fileUtils'

type ResultTab = 'plan' | 'results' | 'stats' | 'logs'
type ResultsMode = 'table' | 'tree' | 'json'

const ROW_HEIGHT = 32

interface ResultsViewProps {
  result: DbResult | null
  isMongo: boolean
  error: string
  logs: string[]
  /** Limite chiesto al backend, per dire quanto è caricato davvero. */
  limit?: number
  onExportJson: () => void
  onExportCsv: () => void
  onRerun: () => void
  /** Table editing, filters and structure for results that map onto one table. */
  editing?: TableEditing
  /** Opens generated SQL (structure changes) in a console tab. */
  onOpenSql?: (sql: string) => void
  /** Streams every row of the table/query to a file (CSV, JSON, SQL, Excel) in the backend. */
  onExportFile?: () => void
  onImportFile?: () => void
}

const PAGE_SIZES = [25, 50, 100, 200]

export function ResultsView({ result, isMongo, error, logs, limit, onExportJson, onExportCsv, onRerun, editing, onOpenSql, onExportFile, onImportFile }: ResultsViewProps) {
  const [tab, setTab] = useState<ResultTab>('results')
  const [mode, setMode] = useState<ResultsMode>('table')
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState(50)
  const [search, setSearch] = useSessionViewState('database.resultSearch', '')
  const [exportMenu, setExportMenu] = useState(false)
  const [columnsMenu, setColumnsMenu] = useState(false)
  const [hiddenColumns, setHiddenColumns] = useState<string[]>([])
  const [inspector, setInspector] = useState<CellInspectorRequest | null>(null)
  const [expandNested, setExpandNested] = useState(false)
  const [structureOpen, setStructureOpen] = useState(false)
  const { expanded, toggle, containerRef, focusProps } = useResultsFullscreen<HTMLDivElement>()

  const plan = useMemo(() => (result ? parsePlan(result) : null), [result])
  useEffect(() => { setPage(1); setTab(plan ? 'plan' : 'results'); setHiddenColumns([]) }, [result, plan])

  const rows = useMemo(() => {
    if (!expandNested) return result?.rows ?? []
    const driver = isMongo ? 'mongodb' : ''
    return (result?.rows ?? []).map((row) => flattenRow(normalizeCell(row, driver) as Record<string, unknown>))
  }, [result, expandNested, isMongo])
  const columns = useMemo(() => {
    if (!expandNested) return result?.columns ?? []
    const seen = new Set<string>()
    for (const row of rows) for (const key of Object.keys(row)) seen.add(key)
    return [...seen]
  }, [result, expandNested, rows])
  const visibleColumns = columns.filter((column) => !hiddenColumns.includes(column))

  const filtered = useMemo(() => {
    if (!search.trim()) return rows
    const q = search.toLowerCase()
    return rows.filter((r) => columns.some((c) => String(r[c] ?? '').toLowerCase().includes(q)))
  }, [rows, columns, search])

  const totalPages = Math.max(1, Math.ceil(filtered.length / pageSize))
  // A schermo intero tutte le righe caricate; fuori, paginazione client (DB-1.6).
  const startIndex = expanded ? 0 : (page - 1) * pageSize
  const shownRows = expanded ? filtered : filtered.slice(startIndex, startIndex + pageSize)
  const rangeStart = filtered.length === 0 ? 0 : startIndex + 1
  const rangeEnd = Math.min(startIndex + (expanded ? filtered.length : pageSize), filtered.length)

  const tableRows = tab === 'results' && mode === 'table' && result?.columns?.length ? shownRows : []
  const selection = useRowSelection(tableRows)
  const windowed = useWindowedRows<Record<string, unknown>>(tableRows, ROW_HEIGHT, { enabled: tableRows.length > 80 })
  const columnWidths = useColumnWidths()

  const tabs: { id: ResultTab; label: string }[] = [
    ...(plan ? [{ id: 'plan' as const, label: 'Plan' }] : []),
    { id: 'results', label: 'Results' },
    { id: 'stats', label: 'Stats' },
    { id: 'logs', label: 'Logs' },
  ]

  return (
    <div
      ref={containerRef}
      onMouseDownCapture={focusProps.onMouseDownCapture}
      className={cn(
        'flex min-h-0 flex-1 flex-col bg-surface-0',
        // Schermo intero vero (DB-1.5): tutta la finestra, sotto i modali (z-[260]).
        expanded && 'fixed inset-0 z-[240]',
      )}
    >
      {/* tab strip */}
      <div className="flex h-9 flex-none items-center gap-0.5 border-b border-border-1 bg-surface-1 px-2">
        {tabs.map((t) => (
          <button
            key={t.id}
            onClick={() => setTab(t.id)}
            className={cn(
              'relative h-9 px-3 text-[12px] font-medium transition-colors',
              tab === t.id ? 'text-text-1' : 'text-text-3 hover:text-text-2'
            )}
          >
            {t.label}
            {tab === t.id && <span className="absolute inset-x-2 bottom-0 h-0.5 rounded-full bg-accent" />}
          </button>
        ))}
      </div>

      {/* result toolbar */}
      <div className="flex h-9 flex-none items-center gap-2 border-b border-border-1 bg-surface-1 px-3">
        {result ? (
          <span className="text-[11.5px] text-text-3">
            <b className="font-semibold text-text-1">{result.columns?.length ? filtered.length : result.rowsAffected}</b>{' '}
            {result.columns?.length ? (isMongo ? 'documents' : 'rows') : 'affected'}
            {result.columns?.length && result.limited ? (
              // Quanto è caricato davvero (DB-1.5): N righe su un limite di L.
              <span className="ml-1 text-warning" title={result.warning}> (limit {limit ?? '?'}, auto-limited)</span>
            ) : null}
            <span className="mx-1.5 text-text-4">·</span>
            <span className="text-success">{(result.durationMs / 1000).toFixed(3)}s</span>
          </span>
        ) : (
          <span className="text-[11.5px] text-text-4">No results</span>
        )}

        <div className="ml-auto flex items-center gap-1">
          {result?.columns?.length ? (
            <div className="relative mr-1">
              <Search size={12} className="pointer-events-none absolute left-2 top-1/2 -translate-y-1/2 text-text-4" />
              <input
                value={search}
                onChange={(e) => { setSearch(e.target.value); setPage(1) }}
                placeholder="Filter rows"
                className="h-7 w-40 rounded-md border border-border-2 bg-surface-2 pl-7 pr-2 text-[11px] text-text-1 outline-none placeholder:text-text-4 focus:border-accent/50"
              />
            </div>
          ) : null}
          {result?.columns?.length ? (
            <div role="tablist" aria-label="Results view" className="mr-1 flex rounded-md border border-border-2 p-0.5">
              {([['table', 'Table'], ['tree', 'Tree'], ['json', 'JSON']] as const).map(([id, label]) => (
                <button
                  key={id}
                  type="button"
                  role="tab"
                  aria-selected={mode === id}
                  onClick={() => setMode(id)}
                  className={cn('h-6 rounded px-2 text-[10.5px]', mode === id ? 'bg-surface-3 text-text-1' : 'text-text-4 hover:text-text-1')}
                >
                  {label}
                </button>
              ))}
            </div>
          ) : null}
          <button
            type="button"
            onClick={() => setExpandNested((value) => !value)}
            aria-pressed={expandNested}
            disabled={!columns.length}
            title={expandNested ? 'Show nested columns as one cell' : 'Expand nested values into dotted columns'}
            className={cn('grid h-7 w-7 place-items-center rounded-md hover:bg-surface-2 disabled:opacity-30', expandNested ? 'text-accent' : 'text-text-3 hover:text-text-1')}
          >
            <ListTree size={13} />
          </button>
          <div className="relative">
            <button
              onClick={() => setColumnsMenu((value) => !value)}
              disabled={!columns.length}
              className="grid h-7 w-7 place-items-center rounded-md text-text-3 hover:bg-surface-2 hover:text-text-1 disabled:opacity-30"
              title="Choose columns"
            >
              <Columns3 size={13} />
            </button>
            {columnsMenu && (
              <>
                <div className="fixed inset-0 z-20" role="presentation" onClick={() => setColumnsMenu(false)} />
                <div className="absolute right-0 top-full z-30 mt-1 max-h-64 w-52 overflow-y-auto rounded-md border border-border-2 bg-surface-3 p-1 shadow-xl">
                  {columns.map((column) => {
                    const visible = !hiddenColumns.includes(column)
                    const lastVisible = visible && visibleColumns.length === 1
                    return (
                      <button
                        key={column}
                        disabled={lastVisible}
                        onClick={() => setHiddenColumns((current) => visible ? [...current, column] : current.filter((item) => item !== column))}
                        className="flex w-full items-center gap-2 rounded px-2 py-1.5 text-left text-[11px] text-text-2 hover:bg-surface-4 disabled:opacity-50"
                      >
                        <span className="grid h-4 w-4 place-items-center rounded border border-border-3">{visible && <Check size={11} className="text-accent" />}</span>
                        <span className="truncate font-mono">{column}</span>
                      </button>
                    )
                  })}
                </div>
              </>
            )}
          </div>
          {selection.selectedRows.length > 0 && (
            <button
              type="button"
              onClick={() => selection.copySelected(visibleColumns)}
              className="flex h-7 items-center gap-1 rounded-md border border-border-2 px-2 text-[11px] text-text-2 hover:bg-surface-2 hover:text-text-1"
              title={`Copy ${selection.selectedRows.length} selected row${selection.selectedRows.length === 1 ? '' : 's'} as TSV`}
            >
              <Copy size={12} /> {selection.selectedRows.length}
            </button>
          )}
          <div className="relative">
            <button onClick={() => setExportMenu((v) => !v)} disabled={!result} className="grid h-7 w-7 place-items-center rounded-md text-text-3 hover:bg-surface-2 hover:text-text-1 disabled:opacity-30" title="Export"><Download size={13} /></button>
            {exportMenu && (
              <>
                <div className="fixed inset-0 z-20" role="presentation" onClick={() => setExportMenu(false)} />
                <div className="absolute right-0 top-full z-30 mt-1 w-48 overflow-hidden rounded-md border border-border-2 bg-surface-3 py-1 shadow-xl">
                  <button onClick={() => { onExportJson(); setExportMenu(false) }} className="block w-full px-3 py-1.5 text-left text-[11.5px] text-text-2 hover:bg-surface-4 hover:text-text-1">Export JSON</button>
                  <button onClick={() => { onExportCsv(); setExportMenu(false) }} className="block w-full px-3 py-1.5 text-left text-[11.5px] text-text-2 hover:bg-surface-4 hover:text-text-1">Export CSV</button>
                  {onExportFile && <>
                    <div className="my-1 border-t border-border-2" />
                    <button onClick={() => { onExportFile(); setExportMenu(false) }} className="block w-full px-3 py-1.5 text-left text-[11.5px] text-text-2 hover:bg-surface-4 hover:text-text-1" title="Every row, not only the loaded page: CSV, JSON, SQL or Excel">All rows to file…</button>
                  </>}
                </div>
              </>
            )}
          </div>
          <button onClick={toggle} className="grid h-7 w-7 place-items-center rounded-md text-text-3 hover:bg-surface-2 hover:text-text-1" title={expanded ? 'Exit full screen (Esc)' : 'Full screen (Ctrl+Shift+F)'}>
            {expanded ? <Minimize2 size={13} /> : <Maximize2 size={13} />}
          </button>
        </div>
      </div>

      {editing?.table && tab === 'results' && result?.columns?.length ? (
        <EditBar editing={editing} pageSize={limit ?? 200} onStructure={() => setStructureOpen(true)} onImport={onImportFile} onExport={onExportFile} driver={result?.driver} />
      ) : null}

      {/* body */}
      <div className="db-result-split">
        <div ref={windowed.scrollRef} className="min-h-0 flex-1 overflow-auto">
          {error ? (
            <div className="m-4 rounded-lg border border-error/30 bg-error/8 p-4 font-mono text-[12px] leading-relaxed text-error">{error}</div>
          ) : !result ? (
            <EmptyState />
          ) : tab === 'plan' && plan ? (
            <PlanView plan={plan} analyzed={result.explain === 'analyze'} />
          ) : tab === 'stats' ? (
            <StatsView result={result} isMongo={isMongo} rowCount={filtered.length} />
          ) : tab === 'logs' ? (
            <div className="p-4 font-mono text-[11.5px] leading-relaxed text-text-3">
              {logs.length === 0 ? <span className="text-text-4">No log output.</span> : logs.map((l, i) => <div key={i}>{l}</div>)}
            </div>
          ) : result.columns?.length && mode === 'json' ? (
            <pre className="p-4 font-mono text-[11.5px] leading-relaxed text-text-2">{highlightedJson(JSON.stringify(shownRows.map((row) => normalizeCell(row, isMongo ? 'mongodb' : '')), null, 2))}</pre>
          ) : result.columns?.length && mode === 'tree' ? (
            <JsonTree value={shownRows.map((row) => normalizeCell(row, isMongo ? 'mongodb' : ''))} className="min-h-0 flex-1" startExpanded={1} />
          ) : result.columns?.length ? (
            <DataTable
              {...selection}
              columns={visibleColumns}
              rows={windowed.rows}
              pageRows={shownRows}
              pageStart={startIndex}
              scrollToIndex={windowed.scrollToIndex}
              allRows={rows}
              startIndex={startIndex + windowed.start}
              paddingTop={windowed.paddingTop}
              paddingBottom={windowed.paddingBottom}
              widthOf={columnWidths.widthOf}
              gripProps={columnWidths.gripProps}
              isMongo={isMongo && !expandNested}
              onInspect={setInspector}
              edit={editing?.active && !expandNested ? editing : undefined}
            />
          ) : (
            <div className="flex h-full items-center justify-center text-[12px] text-text-4">
              Statement executed. Rows affected: {result.rowsAffected}
            </div>
          )}
        </div>
        {selection.selected && <RowDetails row={selection.selected} mongo={isMongo} close={() => selection.select()} />}
      </div>

      {/* pagination: a schermo intero si vedono tutte le righe caricate */}
      {result?.columns?.length && tab === 'results' && !expanded ? (
        <div className="flex h-10 flex-none items-center gap-3 border-t border-border-1 bg-surface-1 px-3">
          <button onClick={() => setPage((p) => Math.max(1, p - 1))} disabled={page <= 1} className="grid h-7 w-7 place-items-center rounded-md border border-border-2 text-text-3 hover:text-text-1 disabled:opacity-30"><ChevronLeft size={14} /></button>
          <span className="grid h-7 min-w-[28px] place-items-center rounded-md border border-accent/50 bg-accent/10 px-2 text-[11.5px] font-medium text-accent">{page}</span>
          <button onClick={() => setPage((p) => Math.min(totalPages, p + 1))} disabled={page >= totalPages} className="grid h-7 w-7 place-items-center rounded-md border border-border-2 text-text-3 hover:text-text-1 disabled:opacity-30"><ChevronRight size={14} /></button>
          <span className="text-[11px] text-text-4">Page {page} of {totalPages}</span>
          <select
            value={pageSize}
            onChange={(e) => { setPageSize(Number(e.target.value)); setPage(1) }}
            className="h-7 rounded-md border border-border-2 bg-surface-2 pl-2 pr-6 text-[11px] text-text-1 outline-none focus:border-accent/50"
          >
            {PAGE_SIZES.map((n) => <option key={n} value={n}>{n} / page</option>)}
          </select>
          <span className="ml-auto text-[11px] text-text-4">{rangeStart}–{rangeEnd} of {filtered.length}</span>
          <button onClick={onRerun} className="grid h-7 w-7 place-items-center rounded-md text-text-3 hover:bg-surface-2 hover:text-text-1" title="Re-run"><RefreshCw size={13} /></button>
        </div>
      ) : null}

      {inspector && <ValueInspector request={inspector} onClose={() => setInspector(null)} />}
      {structureOpen && editing?.table && onOpenSql && (
        <StructureDialog driver={result?.driver ?? ''} info={editing.table} onClose={() => setStructureOpen(false)} onOpenSql={onOpenSql} loadObjects={editing.loadObjects} />
      )}
    </div>
  )
}

interface DataTableProps extends Selection {
  pageRows: Record<string, unknown>[]
  pageStart: number
  scrollToIndex: (index: number) => void
  columns: string[]
  rows: Record<string, unknown>[]
  allRows: Record<string, unknown>[]
  startIndex: number
  /** Spaziatori della virtualizzazione (DB-1.6). */
  paddingTop?: number
  paddingBottom?: number
  /** Larghezze colonne impostate trascinando la maniglia (DB-1.7). */
  widthOf?: (column: string) => number | undefined
  gripProps?: (column: string) => {
    onMouseDown: (event: ReactMouseEvent<HTMLElement>) => void
    onDoubleClick: (event: ReactMouseEvent<HTMLElement>) => void
  }
  isMongo: boolean
  onInspect: (request: CellInspectorRequest) => void
  edit?: TableEditing
}

// Selection now carries selectedRows, select(row, event) and copySelected(columns).

function DataTable({ selectedRows, select, columns, rows, pageRows, pageStart, scrollToIndex, allRows, startIndex, paddingTop = 0, paddingBottom = 0, widthOf, gripProps, isMongo, onInspect, edit }: DataTableProps) {
  const [editingCell, setEditingCell] = useState<{ row: Record<string, unknown>; column: string } | null>(null)
  const tableColumns = edit?.table?.columns ?? []
  const tableRef = useRef<HTMLTableElement>(null)
  const pendingFocus = useRef<{ row: number; column: number } | null>(null)
  const [cell, setCell] = useState<{ row: number; column: number } | null>(null)
  useEffect(() => {
    const target = pendingFocus.current
    if (!target) return
    const element = tableRef.current?.querySelector<HTMLElement>(`[data-grid-row="${target.row}"][data-grid-column="${target.column}"]`)
    if (element) { element.focus(); pendingFocus.current = null }
  }, [rows])
  const focusCell = (row: number, column: number) => {
    const target = { row: Math.max(pageStart, Math.min(pageStart + pageRows.length - 1, row)), column: Math.max(0, Math.min(columns.length - 1, column)) }
    setCell(target)
    pendingFocus.current = target
    scrollToIndex(target.row - pageStart)
    const element = tableRef.current?.querySelector<HTMLElement>(`[data-grid-row="${target.row}"][data-grid-column="${target.column}"]`)
    if (element) { element.focus(); pendingFocus.current = null }
  }
  return (
    <table ref={tableRef} aria-label="Query results" className="min-w-full border-separate border-spacing-0 text-left">
      <colgroup>
        <col style={{ width: 40 }} />
        {columns.map((col) => (
          <col key={col} style={widthOf?.(col) ? { width: widthOf(col) } : undefined} />
        ))}
      </colgroup>
      <thead className="sticky top-0 z-10">
        <tr>
          <th className="sticky left-0 z-20 w-10 border-b border-r border-border-1 bg-surface-2" style={{ height: 38 }} />
          {columns.map((col) => (
            <th key={col} className="relative whitespace-nowrap border-b border-r border-border-1 bg-surface-2 px-3.5 text-left align-middle" style={{ height: 38, width: widthOf?.(col) }}>
              <div className="text-[11.5px] font-semibold text-text-1">{col}</div>
              <div className="text-[9.5px] font-normal text-text-4">{inferColumnKind(col, allRows)}</div>
              {gripProps && (
                <div {...gripProps(col)} className="absolute right-0 top-0 h-full w-1.5 cursor-col-resize hover:bg-accent/40" />
              )}
            </th>
          ))}
        </tr>
      </thead>
      <tbody>
        {edit?.edits.inserts.map((values, i) => (
          <InsertRow key={`new-${i}`} index={i} columns={columns} tableColumns={tableColumns} values={values} rowHeight={ROW_HEIGHT}
            onChange={(column, value) => edit.setInsertCell(i, column, value)} onRemove={() => edit.removeInsert(i)} />
        ))}
        {paddingTop > 0 && <tr style={{ height: paddingTop }}><td colSpan={columns.length + 1} /></tr>}
        {rows.map((row, idx) => (
          <tr key={JSON.stringify(row._id ?? startIndex + idx)} className={cn('group db-record', selectedRows.includes(row) && 'bg-accent/8', edit?.edits.deletes.has(row) && 'bg-error/8 line-through opacity-60')} role="row" aria-selected={selectedRows.includes(row)}
              onClick={event => { if (!(event.target as Element).closest('button')) select(row, event) }}
              onKeyDown={event => {
                if (event.target !== event.currentTarget) return
                if (event.key === 'F2' && edit) {
                  const first = columns.find((col) => tableColumns.some((column) => column.name === col))
                  if (!first) return
                  event.preventDefault()
                  setEditingCell({ row, column: first })
                  return
                }
                if (event.key !== 'Enter' && event.key !== ' ') return
                event.preventDefault()
                select(row, event)
              }}
              tabIndex={0}>
            <td className="sticky left-0 w-10 border-b border-r border-border-1 bg-surface-1 pr-2 text-right font-mono text-[10px] text-text-4 group-hover:bg-surface-2" style={{ height: ROW_HEIGHT }}>
              {/* Il numero di riga apre la riga intera come albero (DB-1.4). */}
              <button
                type="button"
                onClick={() => onInspect({
                  title: `Row ${startIndex + idx + 1}`,
                  value: row,
                  kind: 'Row',
                  driver: isMongo ? 'mongodb' : '',
                  copyText: JSON.stringify(row, null, 2),
                })}
                className="rounded px-1 hover:bg-surface-3 hover:text-text-1"
                title="Open row view"
              >
                {startIndex + idx + 1}
              </button>
              {edit && (
                <button type="button" onClick={() => edit.toggleDelete(row)} aria-label={edit.edits.deletes.has(row) ? 'Keep row' : 'Delete row'}
                  title={edit.edits.deletes.has(row) ? 'Keep row' : 'Delete row'}
                  className={cn('ml-0.5 rounded p-0.5 hover:bg-surface-3', edit.edits.deletes.has(row) ? 'text-error' : 'text-text-4 opacity-0 group-hover:opacity-100 hover:text-error')}>
                  <Trash2 size={10} />
                </button>
              )}
            </td>
            {columns.map((col, columnIndex) => {
              const isRight = detectCellType(row[col]) === 'num'
              const column = tableColumns.find((c) => c.name === col)
              const pending = edit?.edits.updates.get(row)
              const changed = !!pending && col in pending
              const invalid = changed && column ? validateCell(column, pending[col]) : ''
              const canEdit = edit && column && !edit.busy && !edit.edits.deletes.has(row)
              const isEditing = editingCell?.row === row && editingCell.column === col
              return (
                <td
                  key={col}
                  role="gridcell"
                  tabIndex={cell ? (cell.row === startIndex + idx && cell.column === columnIndex ? 0 : -1) : (idx === 0 && columnIndex === 0 ? 0 : -1)}
                  data-grid-row={startIndex + idx}
                  data-grid-column={columnIndex}
                  onFocus={() => setCell({ row: startIndex + idx, column: columnIndex })}
                  onClick={event => { if (event.target === event.currentTarget || !(event.target as Element).closest('button,input')) event.currentTarget.focus() }}
                  onCopy={event => {
                    if (isEditing) return
                    event.preventDefault()
                    const value = changed ? pending[col] : row[col]
                    // Neutralize spreadsheet formula triggers on copy: a cell value
                    // must not become a formula when pasted into Excel.
                    event.clipboardData.setData('text/plain', value == null ? 'NULL' : csvFormulaSafe(cellText(value)))
                  }}
                  onKeyDown={event => {
                    if (event.target !== event.currentTarget) return
                    const r = startIndex + idx
                    const targets: Record<string, [number, number]> = { ArrowUp: [r - 1, columnIndex], ArrowDown: [r + 1, columnIndex], ArrowLeft: [r, columnIndex - 1], ArrowRight: [r, columnIndex + 1], Home: [event.ctrlKey || event.metaKey ? pageStart : r, 0], End: [event.ctrlKey || event.metaKey ? pageStart + pageRows.length - 1 : r, columns.length - 1] }
                    if (targets[event.key]) { event.preventDefault(); focusCell(...targets[event.key]); return }
                    if ((event.key === 'Enter' || event.key === 'F2') && canEdit) { event.preventDefault(); setEditingCell({ row, column: col }) }
                  }}
                  onDoubleClick={canEdit ? () => setEditingCell({ row, column: col }) : undefined}
                  title={invalid || (canEdit ? 'Double-click or F2 to edit; Ctrl+C to copy' : 'Ctrl+C to copy')}
                  aria-invalid={!!invalid}
                  className={cn('max-w-[360px] truncate border-b border-r border-border-1 px-3.5 font-mono text-[11.5px] group-hover:bg-surface-1 focus:outline focus:outline-2 focus:-outline-offset-2 focus:outline-accent', invalid && 'bg-error/10 text-error', isRight && 'text-right')}
                  style={{ height: ROW_HEIGHT, maxWidth: widthOf?.(col) }}
                >
                  {isEditing && edit ? (
                    <CellInput initial={changed ? pending[col] : (row[col] as CellValue | undefined) ?? null} column={column}
                      onCommit={(value) => { edit.setCell(row, col, value); setEditingCell(null) }} onCancel={() => setEditingCell(null)} />
                  ) : changed && edit ? (
                    <PendingValue value={pending[col]} oldValue={row[col]} onRevert={() => edit.revertCell(row, col)} />
                  ) : <ValueCell
                    variant={isMongo ? 'mongo' : 'sql'}
                    column={col}
                    value={row[col]}
                    onInspect={(value, kind) => onInspect({
                      title: `${col} · row ${startIndex + idx + 1}`,
                      value,
                      kind,
                      driver: isMongo ? 'mongodb' : '',
                      copyText: JSON.stringify(value, null, 2),
                    })}
                  />}
                </td>
              )
            })}
          </tr>
        ))}
        {paddingBottom > 0 && <tr style={{ height: paddingBottom }}><td colSpan={columns.length + 1} /></tr>}
      </tbody>
    </table>
  )
}

function StatsView({ result, isMongo, rowCount }: { result: DbResult; isMongo: boolean; rowCount: number }) {
  const stats: { label: string; value: string }[] = [
    { label: isMongo ? 'Documents' : 'Rows returned', value: result.columns?.length ? String(rowCount) : '—' },
    { label: 'Rows affected', value: String(result.rowsAffected) },
    { label: 'Columns', value: String(result.columns?.length ?? 0) },
    { label: 'Duration', value: `${result.durationMs} ms` },
    { label: 'Driver', value: result.driver },
    { label: 'Statement', value: result.statementType || '—' },
    { label: 'Auto-limited', value: result.limited ? 'yes' : 'no' },
    { label: 'Destructive', value: result.destructive ? 'yes' : 'no' },
  ]
  return (
    <div className="grid grid-cols-2 gap-3 p-4 md:grid-cols-4">
      {stats.map((s) => (
        <div key={s.label} className="rounded-lg border border-border-1 bg-surface-1 px-3 py-2.5">
          <div className="text-[10px] uppercase tracking-wider text-text-4">{s.label}</div>
          <div className="mt-1 font-mono text-[14px] font-medium text-text-1">{s.value}</div>
        </div>
      ))}
    </div>
  )
}

function EmptyState() {
  return (
    <div className="flex h-full flex-col items-center justify-center gap-2 text-text-4">
      <div className="grid h-12 w-12 place-items-center rounded-xl border border-border-2 bg-surface-1">
        <Search size={20} />
      </div>
      <span className="text-[12px]">Run a query to see results.</span>
    </div>
  )
}
