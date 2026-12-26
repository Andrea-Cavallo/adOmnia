import { useCallback, useEffect, useMemo, useState } from 'react'
import { confirm, type ConfirmDetail } from '@/lib/confirmDialog'
import type { DbResult } from '../dbShared'
import {
  buildChanges, cellText, changeId, editBlocker, editableSource, emptyEdits, pendingCount, pendingEnabledCount, validateEdits,
  type CellValue, type PendingEdits, type TableInfo, type TableSource,
} from './tableEdit'

export type FilterOp = '=' | '!=' | '<' | '<=' | '>' | '>=' | 'contains' | 'starts' | 'ends' | 'between' | 'in' | 'null' | 'notnull' | 'regex' | 'fulltext' | 'jsonpath'

export interface ColumnFilter {
  filters?: ColumnFilter[]
  match?: 'and' | 'or'
  column: string
  op: FilterOp
  value?: string
  value2?: string
}

export interface ColumnSort {
  column: string
  desc: boolean
}

export interface BrowseState {
  filters: ColumnFilter[]
  match: 'and' | 'or'
  sort: ColumnSort[]
  offset: number
}

interface BrowseResult extends DbResult {
  table: TableInfo
  statement: string
  offset: number
}

interface UseTableEditingArgs {
  driver: string
  /** The result set on screen. */
  result: DbResult | null
  /** The SQL that produced it, to find the table it reads. */
  sourceQuery: string
  connection: () => Promise<Record<string, unknown>>
  /** Connection, database and environment for the save confirmation. */
  target: ConfirmDetail[]
  api: (path: string, body: unknown) => Promise<unknown>
  timeoutMs: number
  limit: number
  onResult: (result: DbResult) => void
  onRerun: () => void
  onMessage: (text: string) => void
}

export interface TableEditing {
  table: TableInfo | null
  /** Why the rows on screen cannot be edited ('' when they can, or when there is no table). */
  blocker: string
  /** Rows can be edited: a table with a key, and every key column on screen. */
  active: boolean
  edits: PendingEdits
  count: number
  issues: string[]
  busy: boolean
  error: string
  setCell: (row: Record<string, unknown>, column: string, value: CellValue) => void
  revertCell: (row: Record<string, unknown>, column: string) => void
  toggleDelete: (row: Record<string, unknown>) => void
  addRow: () => void
  setInsertCell: (index: number, column: string, value: CellValue | undefined) => void
  removeInsert: (index: number) => void
  discard: () => void
  preview: () => Promise<string[] | null>
  apply: () => Promise<void>
  /** Server-side filtering, sorting and paging of the table. */
  browse: BrowseState
  browsing: boolean
  /** The server page is full: there may be more rows after it. */
  more: boolean
  statement: string
  runBrowse: (state: BrowseState) => Promise<void>
  openTable: (source: TableSource, state?: Partial<BrowseState>) => Promise<void>
  /** Lists the existing indices and constraints of the table, for the Structure dialog. */
  loadObjects: () => Promise<{ name: string; kind: string; columns: string[]; definition?: string; refTable?: string; refColumns?: string[] }[]>
  /** Pending changes with old and new values, for the review panel. */
  pendingItems: PendingChangeItem[]
  /** Number of changes that will be saved (excluding the unchecked ones). */
  enabledCount: number
  /** Includes or excludes one change from the next Save. */
  toggleExcluded: (id: string) => void
}

export const EMPTY_BROWSE: BrowseState = { filters: [], match: 'and', sort: [], offset: 0 }

const UNARY: FilterOp[] = ['null', 'notnull']

/** The filter as the backend reads it: IN takes a comma list, the rest one or two values. */
export function filterPayload(f: ColumnFilter): Record<string, unknown> {
  if (f.filters) return { filters: f.filters.map(filterPayload), match: f.match ?? 'and' }
  if (UNARY.includes(f.op)) return { column: f.column, op: f.op }
  if (f.op === 'in') return { column: f.column, op: f.op, values: (f.value ?? '').split(',').map((v) => v.trim()).filter(Boolean) }
  if (f.op === 'between') return { column: f.column, op: f.op, value: f.value ?? '', value2: f.value2 ?? '' }
  return { column: f.column, op: f.op, value: f.value ?? '' }
}

function copyEdits(e: PendingEdits): PendingEdits {
  return { updates: new Map(e.updates), deletes: new Set(e.deletes), inserts: [...e.inserts], excluded: new Set(e.excluded) }
}

/** One row of the pending-changes panel: what changed, old and new value. */
export interface PendingChangeItem {
  id: string
  op: 'update' | 'insert' | 'delete'
  label: string
  column?: string
  oldValue?: string
  newValue?: string
  excluded: boolean
  row: Record<string, unknown>
  insertIndex?: number
}

export function useTableEditing(args: UseTableEditingArgs): TableEditing {
  const { driver, result, sourceQuery, connection, target, api, timeoutMs, limit, onResult, onRerun, onMessage } = args
  // Edits belong to the result they were made on: a new result starts clean.
  const [store, setStore] = useState<{ result: DbResult | null; edits: PendingEdits }>({ result: null, edits: emptyEdits() })
  const edits = useMemo(() => (store.result === result ? store.edits : emptyEdits()), [store, result])
  const [busy, setBusy] = useState(false)
  const [errorState, setError] = useState<{ result: DbResult | null; text: string }>({ result: null, text: '' })
  const error = errorState.result === result ? errorState.text : ''
  const [browsed, setBrowsed] = useState<{ result: BrowseResult; state: BrowseState; source: TableSource } | null>(null)
  const browsing = !!browsed && browsed.result === result

  const source = useMemo(() => (browsing ? null : editableSource(driver, sourceQuery)), [browsing, driver, sourceQuery])
  const sourceKey = source ? `${driver}|${source.schema ?? ''}|${source.table}` : ''
  const [loaded, setLoaded] = useState<{ key: string; info: TableInfo | null }>({ key: '', info: null })
  useEffect(() => {
    if (!sourceKey || !source || loaded.key === sourceKey) return
    let cancelled = false
    void connection()
      .then((conn) => api('/database/table-info', { ...conn, schema: source.schema ?? '', table: source.table, timeoutMs }))
      .then((info) => { if (!cancelled) setLoaded({ key: sourceKey, info: info as TableInfo }) })
      .catch(() => { if (!cancelled) setLoaded({ key: sourceKey, info: null }) })
    return () => { cancelled = true }
    // connection/api change identity every render; the table is what matters.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [sourceKey])

  const table = browsing ? browsed.result.table : sourceKey && loaded.key === sourceKey ? loaded.info : null
  const columns = result?.columns ?? []
  const blocker = result?.columns?.length ? editBlocker(table, columns) : ''
  const active = !!table && !blocker && !!result?.columns?.length && !result.explain

  const update = useCallback((fn: (e: PendingEdits) => void) => {
    setStore((current) => {
      const next = copyEdits(current.result === result ? current.edits : emptyEdits())
      fn(next)
      return { result, edits: next }
    })
  }, [result])

  const setCell = useCallback((row: Record<string, unknown>, column: string, value: CellValue) => update((e) => {
    const values = { ...(e.updates.get(row) ?? {}) }
    const original = row[column] ?? null
    if (value === original || (value !== null && original !== null && String(value) === String(original))) delete values[column]
    else values[column] = value
    if (Object.keys(values).length) e.updates.set(row, values)
    else e.updates.delete(row)
  }), [update])

  const revertCell = useCallback((row: Record<string, unknown>, column: string) => update((e) => {
    const values = { ...(e.updates.get(row) ?? {}) }
    delete values[column]
    if (Object.keys(values).length) e.updates.set(row, values)
    else e.updates.delete(row)
  }), [update])

  const toggleDelete = useCallback((row: Record<string, unknown>) => update((e) => {
    if (e.deletes.has(row)) e.deletes.delete(row)
    else e.deletes.add(row)
  }), [update])

  const addRow = useCallback(() => update((e) => { e.inserts = [{}, ...e.inserts] }), [update])
  const setInsertCell = useCallback((index: number, column: string, value: CellValue | undefined) => update((e) => {
    const values = { ...e.inserts[index] }
    if (value === undefined) delete values[column]
    else values[column] = value
    e.inserts = e.inserts.map((row, i) => (i === index ? values : row))
  }), [update])
  const removeInsert = useCallback((index: number) => update((e) => { e.inserts = e.inserts.filter((_, i) => i !== index) }), [update])
  const discard = useCallback(() => setStore({ result, edits: emptyEdits() }), [result])

  const issues = useMemo(() => (table ? validateEdits(table, edits) : []), [table, edits])

  const send = async (preview: boolean, confirmed: boolean): Promise<{ statements: string[]; rowsAffected: number }> => {
    if (!table) throw new Error('No table to change')
    return await api('/database/apply', {
      ...await connection(), schema: table.schema ?? '', table: table.table,
      changes: buildChanges(table, edits, true), preview, confirm: confirmed, timeoutMs,
    }) as { statements: string[]; rowsAffected: number }
  }

  const fail = (e: unknown) => setError({ result, text: e instanceof Error ? e.message : String(e) })

  const preview = async () => {
    setBusy(true)
    try { return (await send(true, false)).statements } catch (e) { fail(e); return null } finally { setBusy(false) }
  }

  const runBrowseFor = async (src: TableSource, state: BrowseState) => {
    setBusy(true)
    try {
      const data = await api('/database/browse', {
        ...await connection(), schema: src.schema ?? '', table: src.table, timeoutMs, limit,
        filters: state.filters.filter((f) => f.filters || f.column).map((f) => filterPayload(f)), match: state.match,
        sort: state.sort.filter((s) => s.column), offset: state.offset,
      }) as BrowseResult
      setBrowsed({ result: data, state, source: src })
      onResult(data)
    } catch (e) { fail(e) } finally { setBusy(false) }
  }

  const apply = async () => {
    if (issues.length) { setError({ result, text: issues.join('\n') }); return }
    setBusy(true)
    let confirmed = false
    try {
      for (;;) {
        try {
          const res = await send(false, confirmed)
          onMessage(`Saved ${pendingCount(edits)} change${pendingCount(edits) === 1 ? '' : 's'} to ${table?.table} (${res.rowsAffected} row${res.rowsAffected === 1 ? '' : 's'})`)
          break
        } catch (e) {
          const text = e instanceof Error ? e.message : String(e)
          if (!confirmed && text.endsWith('requires confirmation') && await confirm({
            title: 'Save changes', details: target, confirmLabel: 'Save', variant: 'danger',
            message: `${text}.\n${(await send(true, false)).statements.join(';\n')}\n\nContinue?`,
          })) { confirmed = true; continue }
          throw e
        }
      }
      setStore({ result, edits: emptyEdits() })
      if (browsing && browsed) await runBrowseFor(browsed.source, browsed.state)
      else onRerun()
    } catch (e) { fail(e) } finally { setBusy(false) }
  }

  const currentSource: TableSource | null = browsing ? browsed.source : table ? { schema: table.schema, table: table.table } : null

  const toggleExcluded = useCallback((id: string) => update((e) => {
    if (e.excluded.has(id)) e.excluded.delete(id)
    else e.excluded.add(id)
  }), [update])

  const pendingItems = useMemo<PendingChangeItem[]>(() => {
    if (!table) return []
    const items: PendingChangeItem[] = []
    const keyLabel = (row: Record<string, unknown>) => table.primaryKey.map((k) => String(row[k] ?? '')).join('/')
    for (const row of edits.deletes) {
      const id = changeId('delete', row, '', table)
      items.push({ id, op: 'delete', label: `Row ${keyLabel(row)}`, oldValue: undefined, newValue: undefined, excluded: edits.excluded.has(id), row })
    }
    for (const [row, values] of edits.updates) {
      if (edits.deletes.has(row)) continue
      for (const [col, value] of Object.entries(values)) {
        const id = changeId('update', row, col, table)
        items.push({
          id, op: 'update', label: `Row ${keyLabel(row)}`, column: col,
          oldValue: cellText(row[col]), newValue: cellText(value),
          excluded: edits.excluded.has(id), row,
        })
      }
    }
    edits.inserts.forEach((values, i) => {
      const id = changeId('insert', {}, '', table, i)
      const summary = Object.entries(values).map(([k, v]) => `${k}=${cellText(v)}`).join(', ')
      items.push({ id, op: 'insert', label: `New row ${i + 1}`, newValue: summary, excluded: edits.excluded.has(id), row: values, insertIndex: i })
    })
    return items
  }, [table, edits])

  const enabledCount = useMemo(() => (table ? pendingEnabledCount(edits, table) : 0), [table, edits])

  const loadObjects = useCallback(async () => {
    if (!table) return []
    return await api('/database/table-objects', {
      ...await connection(), schema: table.schema ?? '', table: table.table, timeoutMs,
    }) as { name: string; kind: string; columns: string[]; definition?: string; refTable?: string; refColumns?: string[] }[]
  }, [table, connection, api, timeoutMs])

  return {
    table, blocker, active, edits, count: pendingCount(edits), issues, busy, error,
    setCell, revertCell, toggleDelete, addRow, setInsertCell, removeInsert, discard, preview, apply,
    browse: browsing ? browsed.state : EMPTY_BROWSE,
    browsing,
    more: browsing && browsed.result.limited,
    statement: browsing ? browsed.result.statement : '',
    runBrowse: async (state) => { if (currentSource) await runBrowseFor(currentSource, state) },
    openTable: (src, state) => runBrowseFor(src, { ...EMPTY_BROWSE, ...state }),
    loadObjects,
    pendingItems,
    enabledCount,
    toggleExcluded,
  }
}
