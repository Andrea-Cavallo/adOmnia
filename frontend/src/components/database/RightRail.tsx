import { useState, type ReactNode } from 'react'
import { Eye, KeyRound, Braces, ChevronDown, ChevronRight, Database, Archive, GitCompareArrows, Plus, RefreshCw, Search, Table2, Upload, Link2, FunctionSquare, Zap, Repeat, Package, FileCode, ListOrdered } from 'lucide-react'
import { cn } from '@/lib/utils'
import { type SchemaColumn, type SchemaItem, type SchemaObjectKind } from './dbShared'

const KIND_META: Record<SchemaObjectKind, { label: string; plural: string; icon: typeof Table2 }> = {
  table:       { label: 'Table',       plural: 'Tables',       icon: Table2 },
  view:        { label: 'View',        plural: 'Views',        icon: Eye },
  index:       { label: 'Index',       plural: 'Indexes',      icon: ListOrdered },
  foreign_key: { label: 'Foreign key', plural: 'Foreign keys', icon: Link2 },
  procedure:   { label: 'Procedure',   plural: 'Procedures',   icon: FunctionSquare },
  function:    { label: 'Function',    plural: 'Functions',    icon: FunctionSquare },
  trigger:     { label: 'Trigger',     plural: 'Triggers',     icon: Zap },
  sequence:    { label: 'Sequence',    plural: 'Sequences',    icon: Repeat },
  package:     { label: 'Package',     plural: 'Packages',     icon: Package },
  synonym:     { label: 'Synonym',     plural: 'Synonyms',     icon: FileCode },
  collection:  { label: 'Collection',  plural: 'Collections',  icon: Braces },
  key:         { label: 'Key',         plural: 'Keys',         icon: KeyRound },
}

const KIND_ORDER: SchemaObjectKind[] = ['table', 'view', 'index', 'foreign_key', 'procedure', 'function', 'trigger', 'sequence', 'package', 'synonym', 'collection', 'key']

interface RightRailProps {
  connectionName?: string
  namespace?: string
  namespaceLabel?: string
  namespaces?: string[]
  onNamespace?: (name: string) => void
  width: number
  isMongo: boolean
  isRedis?: boolean
  schemaItems: SchemaItem[]
  schemaDb: string
  schemaLoading: boolean
  schemaError: string
  schemaSearch: string
  /** table → columns with types (SQL engines only). */
  schemaColumns: Record<string, SchemaColumn[]>
  /** Tables the current query reads or writes: shown first, expanded. */
  queryTables: string[]
  onRefreshSchema: () => void
  onSchemaSearch: (s: string) => void
  onPickCollection: (name: string, kind?: SchemaObjectKind) => void
  onCreateObject: () => void
  /** SQL engines: import a file into the schema / sync it to another connection. */
  onImport?: () => void
  onSync?: () => void
  onBackup?: () => void
  /** Not connected: the tree is the last catalog read, shown as a cache with a Connect action. */
  offline?: boolean
  onConnect?: () => void
}

function SectionHeader({ icon, title, action }: { icon: ReactNode; title: string; action?: ReactNode }) {
  return (
    <div className="flex items-center justify-between px-3.5 py-2.5">
      <div className="flex items-center gap-2 text-[12px] font-semibold text-text-1">
        <span className="text-text-3">{icon}</span> {title}
      </div>
      {action}
    </div>
  )
}

export function RightRail(props: RightRailProps) {
  const {
    width, isMongo,
    schemaItems, schemaDb, schemaLoading, schemaError, schemaSearch, schemaColumns, queryTables,
    onRefreshSchema, onSchemaSearch, onPickCollection, onCreateObject,
  } = props

  const [toggled, setToggled] = useState<Record<string, boolean>>({})
  const inQuery = new Set(queryTables)
  const filteredSchema = schemaItems
    .filter((s) => !schemaSearch.trim() || s.name.toLowerCase().includes(schemaSearch.toLowerCase()))
    .sort((a, b) => Number(inQuery.has(b.name)) - Number(inQuery.has(a.name)))
  const isOpen = (name: string) => toggled[name] ?? inQuery.has(name)

  return (
    <aside className="db-explorer flex flex-none flex-col overflow-y-auto bg-surface-1" style={{ width }}>
      {/* ── Schema Explorer ───────────────────────────────────────────── */}
      <SectionHeader
        icon={<Database size={14} />}
        title={props.isRedis ? "Key Explorer" : "Schema Explorer"}
        action={<span className="flex items-center">
          {props.onImport && <button onClick={props.onImport} className="grid h-6 w-6 place-items-center rounded-md text-text-3 hover:bg-surface-2 hover:text-text-1" title="Import data (CSV, JSON, SQL script)" aria-label="Import data"><Upload size={12} /></button>}
          {props.onBackup && <button onClick={props.onBackup} className="grid h-6 w-6 place-items-center rounded-md text-text-3 hover:bg-surface-2 hover:text-text-1" title="Backup & restore" aria-label="Backup and restore"><Archive size={12} /></button>}
          {props.onSync && <button onClick={props.onSync} className="grid h-6 w-6 place-items-center rounded-md text-text-3 hover:bg-surface-2 hover:text-text-1" title="Sync to another database" aria-label="Sync to another database"><GitCompareArrows size={12} /></button>}
          <button onClick={onRefreshSchema} className="grid h-6 w-6 place-items-center rounded-md text-text-3 hover:bg-surface-2 hover:text-text-1" title="Refresh">
            <RefreshCw size={12} className={schemaLoading ? 'animate-spin' : ''} />
          </button>
        </span>}
      />
      <div className="flex min-h-0 flex-1 flex-col px-3.5 pb-4">
        <div className="mb-2 flex h-7 items-center gap-2 rounded-md border border-border-2 bg-surface-2 px-2.5 text-[11.5px] text-text-2">
          <Database size={12} className="text-text-4" />
          <span className="truncate" title={props.connectionName}>{schemaDb || props.connectionName || 'No database'}</span>
        </div>
        {props.offline && schemaItems.length > 0 && <div role="status" className="mb-2 flex items-center gap-2 rounded-md border border-warning/40 bg-warning/10 px-2.5 py-1.5 text-[11px] text-text-2">
          <span className="flex-1">Cached schema · offline. Counts may be stale.</span>
          {props.onConnect && <button type="button" onClick={props.onConnect} className="rounded bg-accent px-2 py-0.5 text-[11px] font-medium text-white hover:bg-accent/90">Connect</button>}
        </div>}
        {props.namespace && <label className="mb-2 flex items-center gap-2 text-xs text-text-3">{props.namespaceLabel ?? 'Schema'}
          <select className="min-w-0 flex-1 rounded bg-surface-2 p-1 text-text-1" value={props.namespace} onChange={event => props.onNamespace?.(event.target.value)}>
            {[...new Set([props.namespace, ...(props.namespaces ?? [])])].map(name => <option key={name}>{name}</option>)}
          </select>
        </label>}
        <div className="relative mb-2">
          <Search size={12} className="pointer-events-none absolute left-2.5 top-1/2 -translate-y-1/2 text-text-4" />
          <input
            value={schemaSearch}
            onChange={(e) => onSchemaSearch(e.target.value)}
            placeholder={props.isRedis ? 'Search keys' : isMongo ? 'Search collections' : 'Search tables'}
            className="h-7 w-full rounded-md border border-border-2 bg-surface-2 pl-7 pr-2 text-[11px] text-text-1 outline-none placeholder:text-text-4 focus:border-accent/50"
          />
        </div>

        <div className="min-h-0 flex-1 space-y-0.5 overflow-y-auto">
          {filteredSchema.length === 0 ? (
            <div className="rounded-lg border border-dashed border-border-2 px-3 py-4 text-center text-[11px] text-text-3">
              {schemaLoading ? 'Loading...' : schemaError || (schemaSearch ? 'No matching objects' : 'Refresh to load schema.')}
            </div>
          ) : (
            KIND_ORDER.map(kind => {
              const items = filteredSchema.filter(item => (item.kind ?? (item.view ? 'view' : 'table')) === kind)
              if (!items.length) return null
              const meta = KIND_META[kind]
              const ObjectIcon = meta.icon
              const browsable = kind === 'table' || kind === 'view' || kind === 'collection' || kind === 'key'
              return <details key={kind} open className="db-object-group">
                <summary>{meta.plural} <span>{items.length}</span></summary>
                {items.map((item) => {
                  const columns = schemaColumns[item.name] ?? []
                  const open = columns.length > 0 && isOpen(item.name)
                  const used = inQuery.has(item.name)
                  return (
                    <div key={item.name} className={cn('rounded-md', used && 'bg-accent/5 ring-1 ring-inset ring-accent/25')}>
                      <div className="group flex w-full items-center gap-1 rounded-md pr-2 transition-colors hover:bg-accent/10">
                        {browsable && columns.length > 0 ? (
                          <button
                            type="button"
                            aria-label={open ? `Hide columns of ${item.name}` : `Show columns of ${item.name}`}
                            aria-expanded={open}
                            onClick={() => setToggled((t) => ({ ...t, [item.name]: !open }))}
                            className="grid h-7 w-5 flex-none place-items-center text-text-4 hover:text-text-1"
                          >
                            {open ? <ChevronDown size={12} /> : <ChevronRight size={12} />}
                          </button>
                        ) : <span className="w-5 flex-none" />}
                        <button type="button" onClick={() => onPickCollection(item.name, item.kind)} title={browsable ? `Browse ${item.name}` : `${meta.label} ${item.name}${item.parent ? ` on ${item.parent}` : ''}`} className="flex min-w-0 flex-1 items-center gap-2 py-1.5 text-left">
                          <ObjectIcon size={13} className={cn('flex-none group-hover:text-accent', used ? 'text-accent' : 'text-text-4')} />
                          <span className="min-w-0 flex-1 truncate text-[11.5px] text-text-2 group-hover:text-text-1">{item.name}</span>
                          {item.parent && <span className="flex-none truncate text-[10px] text-text-4">{item.parent}</span>}
                        </button>
                        {used && <span className="flex-none rounded bg-accent/15 px-1.5 py-px text-[10px] font-medium text-accent">in query</span>}
                        {item.count != null && (
                          <span className="flex-none rounded bg-surface-3 px-1.5 py-px text-[10px] tabular-nums text-text-3">{item.count}</span>
                        )}
                      </div>
                      {open && browsable && (
                        <ul className="pb-1.5 pl-7 pr-2">
                          {columns.map((col) => (
                            <li key={col.name} className="flex items-center gap-2 py-0.5 font-mono text-[10.5px]">
                              <span className="min-w-0 flex-1 truncate text-text-2">{col.name}</span>
                              <span className="flex-none truncate text-text-4">{col.type.toLowerCase()}</span>
                            </li>
                          ))}
                        </ul>
                      )}
                    </div>
                  )
                })}
              </details>
            })
          )}
        </div>

        <button onClick={onCreateObject} className="mt-2 flex items-center gap-1.5 text-[11.5px] font-medium text-accent hover:text-accent-light">
          <Plus size={13} /> {props.isRedis ? 'New Key' : isMongo ? 'New Collection' : 'New Table'}
        </button>
      </div>
    </aside>
  )
}
