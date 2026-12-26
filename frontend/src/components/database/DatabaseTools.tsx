import { useCallback, useEffect, useRef, useState } from 'react'
import { Search, X } from 'lucide-react'
import { DRIVER_META, DbDriverIcon, SELECTABLE_DRIVERS, type SelectableDbDriver } from './dbShared'
import { normalizeCell } from './dbValue'
import { JsonTree } from '@/components/loginspector/JsonTree'
import './databaseStudio.css'

export function DriverPicker({ create, close }: { create: (driver: SelectableDbDriver) => void; close: () => void }) {
  const ref = useRef<HTMLDialogElement>(null)
  const [search, setSearch] = useState('')
  const drivers = SELECTABLE_DRIVERS.filter(d => DRIVER_META[d].label.toLowerCase().includes(search.trim().toLowerCase()))
  useEffect(() => {
    const dialog = ref.current!
    dialog.showModal()
    return () => dialog.close()
  }, [])
  return <dialog ref={ref} className="db-picker" aria-label="New connection" onCancel={close}>
    <header><strong>New connection</strong><button aria-label="Close" onClick={close}><X size={16} /></button></header>
    <label><Search size={15} /><input autoFocus aria-label="Search drivers" placeholder="Search database drivers" value={search}
      onChange={event => setSearch(event.target.value)} onKeyDown={e => {
        if (e.key === 'Enter' && drivers.length === 1) create(drivers[0])
      }} /></label>
    <div>{drivers.map(driver => <button key={driver} onClick={() => create(driver)}>
      <DbDriverIcon driver={driver} size={32} />{DRIVER_META[driver].label}
    </button>)}</div>
    {!drivers.length && <p>No matching drivers</p>}
  </dialog>
}

type Row = Record<string, unknown>
export interface Selection {
  selected?: Row
  /** All selected rows, in selection order. Empty when nothing is selected. */
  selectedRows: Row[]
  select: (row?: Row, event?: { ctrlKey?: boolean; metaKey?: boolean; shiftKey?: boolean }) => void
  /** Copies the selected rows as TSV to the clipboard. */
  copySelected: (columns: string[]) => void
}

export function useRowSelection(rows: Row[]): Selection {
  const [selectedRows, setSelectedRows] = useState<Row[]>([])
  const lastIndex = useRef<number>(-1)

  const select = useCallback((row?: Row, event?: { ctrlKey?: boolean; metaKey?: boolean; shiftKey?: boolean }) => {
    if (!row) { setSelectedRows([]); lastIndex.current = -1; return }
    const idx = rows.indexOf(row)
    if (idx < 0) return
    if (event?.shiftKey && lastIndex.current >= 0) {
      // Range selection from the last clicked row.
      const [from, to] = lastIndex.current < idx ? [lastIndex.current, idx] : [idx, lastIndex.current]
      const range = rows.slice(from, to + 1)
      setSelectedRows((current) => {
        const merged = event.ctrlKey || event.metaKey ? [...current] : []
        for (const r of range) if (!merged.includes(r)) merged.push(r)
        return merged
      })
      return
    }
    if (event?.ctrlKey || event?.metaKey) {
      setSelectedRows((current) => current.includes(row) ? current.filter((r) => r !== row) : [...current, row])
      lastIndex.current = idx
      return
    }
    setSelectedRows([row])
    lastIndex.current = idx
  }, [rows])

  const copySelected = useCallback((columns: string[]) => {
    if (!selectedRows.length) return
    const esc = (v: unknown) => {
      const s = v == null ? 'NULL' : typeof v === 'object' ? JSON.stringify(v) : String(v)
      return /[\t\n\r"]/.test(s) ? `"${s.replace(/"/g, '""')}"` : s
    }
    const header = columns.join('\t')
    const body = selectedRows.map((row) => columns.map((c) => esc(row[c])).join('\t')).join('\n')
    void navigator.clipboard.writeText(`${header}\n${body}`)
  }, [selectedRows])

  const valid = selectedRows.filter((r) => rows.includes(r))
  return {
    selected: valid.length === 1 ? valid[0] : undefined,
    selectedRows: valid,
    select,
    copySelected,
  }
}

export function RowDetails({ row, mongo, close }: { row: Row; mongo: boolean; close: () => void }) {
  const [filter, setFilter] = useState('')
  const fields = Object.keys(row).filter(k => k.toLowerCase().includes(filter.toLowerCase()))
  return <aside className="db-details" aria-label="Row details">
    <header><strong>{mongo ? 'Document' : 'Row details'}</strong><button aria-label="Close details" onClick={close}><X size={15} /></button></header>
    <label><Search size={14}/><input aria-label="Search fields" placeholder="Search fields" value={filter} onChange={e => setFilter(e.target.value)} /></label>
    <dl>{fields.map(key => {
      const value = normalizeCell(row[key], mongo ? 'mongodb' : '')
      const kind = value === null ? 'null' : Array.isArray(value) ? 'array' : typeof value
      return <div key={key}>
        <dt>{key}<small>{kind}</small></dt>
        <dd>{value && typeof value === 'object' ? <JsonTree value={value} startExpanded={1} /> : value === '' ? '""' : String(value)}</dd>
      </div>
    })}</dl>
    {!fields.length && <p>No matching fields</p>}
  </aside>
}
