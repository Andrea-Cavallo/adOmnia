import { useEffect, useRef, useState } from 'react'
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
  select: (row?: Row) => void
}

export function useRowSelection(rows: Row[]): Selection {
  const [row, select] = useState<Row>()
  return { selected: row && rows.includes(row) ? row : undefined, select }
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
