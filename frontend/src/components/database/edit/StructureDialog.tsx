import { useEffect, useState } from 'react'
import { DialogBody, DialogContent, DialogFooter, DialogHeader, DialogOverlay } from '@/components/ui/dialog'
import { DDL_LABELS, ddlFor, ddlUnsupported, type DdlChange, type DdlKind } from './ddl'
import type { TableInfo } from './tableEdit'
import { KeyRound, Link2, ListOrdered, ShieldCheck, Trash2 } from 'lucide-react'

interface TableObject {
  name: string
  kind: string
  columns: string[]
  definition?: string
  refTable?: string
  refColumns?: string[]
}

const KIND_ICON: Record<string, typeof ListOrdered> = {
  index: ListOrdered,
  primary: KeyRound,
  unique: ShieldCheck,
  foreign: Link2,
  check: ShieldCheck,
}

const KIND_LABEL: Record<string, string> = {
  index: 'Index',
  primary: 'Primary key',
  unique: 'Unique',
  foreign: 'Foreign key',
  check: 'Check',
  constraint: 'Constraint',
}

const FIELD = 'mt-1 h-8 w-full rounded-md border border-border-2 bg-surface-0 px-2.5 font-mono text-[12px] text-text-1 outline-none focus:border-accent'
const LABEL = 'block text-[11px] font-medium text-text-2'

interface Draft {
  column: string
  to: string
  type: string
  nullable: boolean
  default: string
  name: string
  columns: string
  unique: boolean
  constraint: 'primary' | 'unique' | 'foreign' | 'check'
  refTable: string
  refColumns: string
  check: string
}

const list = (text: string) => text.split(',').map((s) => s.trim()).filter(Boolean)

function changeOf(kind: DdlKind, d: Draft, info: TableInfo): DdlChange {
  const current = info.columns.find((c) => c.name === d.column)
  switch (kind) {
    case 'addColumn': return { kind, column: d.to, type: d.type, nullable: d.nullable, default: d.default }
    case 'dropColumn': return { kind, column: d.column }
    case 'renameColumn': return { kind, column: d.column, to: d.to }
    case 'alterType': return { kind, column: d.column, type: d.type, nullable: current?.nullable ?? true }
    case 'setDefault': return { kind, column: d.column, default: d.default }
    case 'setNullable': return { kind, column: d.column, type: current?.type ?? d.type, nullable: d.nullable }
    case 'createIndex': return { kind, name: d.name, columns: list(d.columns), unique: d.unique }
    case 'dropIndex': return { kind, name: d.name }
    case 'addConstraint': return { kind, name: d.name, constraint: d.constraint, columns: list(d.columns), refTable: d.refTable, refColumns: list(d.refColumns), check: d.check }
    case 'dropConstraint': return { kind, name: d.name }
  }
}

/** Builds one ALTER/CREATE/DROP for the table and opens it in the console, where Safe Mode reviews it. */
export function StructureDialog({ driver, info, onClose, onOpenSql, loadObjects }: {
  driver: string
  info: TableInfo
  onClose: () => void
  onOpenSql: (sql: string) => void
  /** Loads the existing indices and constraints of the table. */
  loadObjects?: () => Promise<TableObject[]>
}) {
  const [kind, setKind] = useState<DdlKind>('addColumn')
  const [objects, setObjects] = useState<TableObject[] | null>(null)
  const [objectsError, setObjectsError] = useState('')
  
  useEffect(() => {
    if (!loadObjects) return
    let cancelled = false
    loadObjects()
      .then((list) => { if (!cancelled) setObjects(list) })
      .catch((e) => { if (!cancelled) setObjectsError(e instanceof Error ? e.message : String(e)) })
    return () => { cancelled = true }
  }, [loadObjects])

  const dropObject = (obj: TableObject) => {
    const change: DdlChange = obj.kind === 'index'
      ? { kind: 'dropIndex', name: obj.name }
      : { kind: 'dropConstraint', name: obj.name }
    try {
      const sql = ddlFor(driver, info, change)
      onOpenSql(sql)
      onClose()
    } catch { /* unsupported: the user can still type the name below */ }
  }
  const first = info.columns[0]
  const [draft, setDraft] = useState<Draft>({
    column: first?.name ?? '', to: '', type: 'VARCHAR(255)', nullable: true, default: '', name: '', columns: first?.name ?? '',
    unique: false, constraint: 'unique', refTable: '', refColumns: 'id', check: '',
  })
  const set = (patch: Partial<Draft>) => setDraft((d) => ({ ...d, ...patch }))
  let sql = ''
  let problem = ''
  try { sql = ddlFor(driver, info, changeOf(kind, draft, info)) } catch (e) { problem = e instanceof Error ? e.message : String(e) }
  const needsColumn = ['dropColumn', 'renameColumn', 'alterType', 'setDefault', 'setNullable'].includes(kind)
  const needsName = ['createIndex', 'dropIndex', 'addConstraint', 'dropConstraint'].includes(kind)
  const missing = ((kind === 'addColumn' || kind === 'renameColumn') && !draft.to.trim()) || (needsName && !draft.name.trim()) ||
    ((kind === 'addColumn' || kind === 'alterType') && !draft.type.trim())
  return (
    <DialogOverlay open onClose={onClose} className="z-[270]">
      <DialogContent size="md">
        <DialogHeader><h3 className="text-[13px] font-semibold text-text-1">Structure of {info.table}</h3></DialogHeader>
        <DialogBody className="space-y-3">
          {loadObjects && (
            <div className="space-y-1.5">
              <p className="text-[11px] font-medium text-text-2">Existing indexes and constraints</p>
              {objectsError && <p className="rounded border border-warning/30 bg-warning/10 px-2.5 py-1.5 text-[11px] text-warning">{objectsError}</p>}
              {objects === null && !objectsError && <p className="text-[11px] text-text-4">Loading…</p>}
              {objects !== null && objects.length === 0 && <p className="text-[11px] text-text-4">No indexes or constraints on this table.</p>}
              {objects !== null && objects.length > 0 && (
                <ul className="max-h-40 space-y-0.5 overflow-y-auto rounded-md border border-border-1 bg-surface-0 p-1">
                  {objects.map((obj) => {
                    const Icon = KIND_ICON[obj.kind] ?? ListOrdered
                    const droppable = obj.kind === 'index' || obj.kind === 'unique' || obj.kind === 'foreign' || obj.kind === 'check'
                    return (
                      <li key={`${obj.kind}:${obj.name}`} className="group flex items-center gap-2 rounded px-2 py-1 text-[11px] hover:bg-surface-2">
                        <Icon size={12} className="flex-none text-text-4" />
                        <span className="font-mono text-text-1">{obj.name}</span>
                        <span className="rounded bg-surface-3 px-1.5 py-px text-[10px] text-text-3">{KIND_LABEL[obj.kind] ?? obj.kind}</span>
                        {obj.refTable && <span className="truncate text-[10px] text-text-4">→ {obj.refTable}</span>}
                        {droppable && (
                          <button
                            type="button"
                            onClick={() => dropObject(obj)}
                            title={`Drop ${obj.name}`}
                            aria-label={`Drop ${obj.name}`}
                            className="ml-auto grid h-5 w-5 flex-none place-items-center rounded text-text-4 opacity-0 hover:bg-error/10 hover:text-error group-hover:opacity-100"
                          >
                            <Trash2 size={11} />
                          </button>
                        )}
                      </li>
                    )
                  })}
                </ul>
              )}
            </div>
          )}
          <label className={LABEL}>Change
            <select className={FIELD} value={kind} onChange={(e) => setKind(e.target.value as DdlKind)}>
              {(Object.keys(DDL_LABELS) as DdlKind[]).map((k) => (
                <option key={k} value={k} disabled={!!ddlUnsupported(driver, k)}>{DDL_LABELS[k]}{ddlUnsupported(driver, k) ? ' (not supported)' : ''}</option>
              ))}
            </select>
          </label>
          {needsColumn && (
            <label className={LABEL}>Column
              <select className={FIELD} value={draft.column} onChange={(e) => set({ column: e.target.value })}>
                {info.columns.map((c) => <option key={c.name} value={c.name}>{c.name} · {c.type}{c.nullable ? '' : ' NOT NULL'}</option>)}
              </select>
            </label>
          )}
          {(kind === 'addColumn' || kind === 'renameColumn') && (
            <label className={LABEL}>{kind === 'addColumn' ? 'Name' : 'New name'}<input className={FIELD} value={draft.to} onChange={(e) => set({ to: e.target.value })} /></label>
          )}
          {(kind === 'addColumn' || kind === 'alterType') && (
            <label className={LABEL}>Type<input className={FIELD} value={draft.type} onChange={(e) => set({ type: e.target.value })} /></label>
          )}
          {(kind === 'addColumn' || kind === 'setDefault') && (
            <label className={LABEL}>Default expression <span className="font-normal text-text-4">(SQL, e.g. 0, 'new', CURRENT_TIMESTAMP; empty = none)</span>
              <input className={FIELD} value={draft.default} onChange={(e) => set({ default: e.target.value })} />
            </label>
          )}
          {(kind === 'addColumn' || kind === 'setNullable') && (
            <label className="flex items-center gap-2 text-[11px] text-text-2">
              <input type="checkbox" checked={draft.nullable} onChange={(e) => set({ nullable: e.target.checked })} /> Allow NULL
            </label>
          )}
          {needsName && (
            <label className={LABEL}>{kind.includes('Index') ? 'Index name' : 'Constraint name'}<input className={FIELD} value={draft.name} onChange={(e) => set({ name: e.target.value })} /></label>
          )}
          {kind === 'addConstraint' && (
            <label className={LABEL}>Kind
              <select className={FIELD} value={draft.constraint} onChange={(e) => set({ constraint: e.target.value as Draft['constraint'] })}>
                <option value="primary">Primary key</option><option value="unique">Unique</option><option value="foreign">Foreign key</option><option value="check">Check</option>
              </select>
            </label>
          )}
          {(kind === 'createIndex' || (kind === 'addConstraint' && draft.constraint !== 'check')) && (
            <label className={LABEL}>Columns <span className="font-normal text-text-4">(comma separated)</span><input className={FIELD} value={draft.columns} onChange={(e) => set({ columns: e.target.value })} /></label>
          )}
          {kind === 'createIndex' && (
            <label className="flex items-center gap-2 text-[11px] text-text-2"><input type="checkbox" checked={draft.unique} onChange={(e) => set({ unique: e.target.checked })} /> Unique</label>
          )}
          {kind === 'addConstraint' && draft.constraint === 'foreign' && (
            <div className="grid grid-cols-2 gap-2">
              <label className={LABEL}>References table<input className={FIELD} value={draft.refTable} onChange={(e) => set({ refTable: e.target.value })} /></label>
              <label className={LABEL}>Columns<input className={FIELD} value={draft.refColumns} onChange={(e) => set({ refColumns: e.target.value })} /></label>
            </div>
          )}
          {kind === 'addConstraint' && draft.constraint === 'check' && (
            <label className={LABEL}>Condition<input className={FIELD} value={draft.check} placeholder="price >= 0" onChange={(e) => set({ check: e.target.value })} /></label>
          )}
          {problem
            ? <p className="rounded border border-warning/30 bg-warning/10 px-2.5 py-2 text-[11px] text-warning">{problem}</p>
            : <pre className="whitespace-pre-wrap rounded-md border border-border-1 bg-surface-0 p-2.5 font-mono text-[11px] text-text-2">{sql}</pre>}
          <p className="text-[10.5px] text-text-4">The statement opens in a new console tab. Review it and run it there: Safe Mode and read-only connections apply as usual.</p>
        </DialogBody>
        <DialogFooter>
          <button type="button" onClick={onClose} className="h-8 rounded-md border border-border-2 px-3 text-[11.5px] text-text-2 hover:bg-surface-3">Cancel</button>
          <button type="button" disabled={!sql || !!problem || missing} onClick={() => { onOpenSql(sql); onClose() }}
            className="h-8 rounded-md bg-accent px-3 text-[11.5px] font-semibold text-white hover:bg-accent-hover disabled:opacity-40">Open in console</button>
        </DialogFooter>
      </DialogContent>
    </DialogOverlay>
  )
}
