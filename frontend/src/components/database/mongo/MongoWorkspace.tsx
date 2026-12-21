import { useRowSelection, RowDetails, type Selection } from '../DatabaseTools'
import { useEffect, useMemo, useState, type MouseEvent as ReactMouseEvent, type ReactNode } from 'react'
import { ResizeHandle } from '@/components/ui/ResizeHandle'
import { useResizableSize } from '@/hooks/useResizableSize'
import { Braces, ChevronLeft, ChevronRight, ChevronsDownUp, ChevronsUpDown, Code2, Download, FileJson, Gauge, List, ListTree, Loader2, Maximize2, Minimize2, PencilLine, Plus, RefreshCw, Table2, Trash2, Undo2, Upload, X } from 'lucide-react'
import { confirm } from '@/lib/confirmDialog'
import { cn } from '@/lib/utils'
import { csvEscape, download, type DbConnection } from '../dbShared'
import { AggregationsTab } from './AggregationsTab'
import { bsonDisplay, documentColumns, parseShellDoc, stringifyEditable, toEditable, type BsonDoc } from './bson'
import { validateUpdate } from './bulk'
import { entriesFor, loadHistory, recordQuery, removeEntry, saveHistory, toggleFavorite, type MongoQueryEntry } from './queryHistory'
import type { CodeRequest } from './codegen'
import { CodeExportDialog } from './CodeExportDialog'
import { DocumentCard, InlineValueEditor } from './DocumentCard'
import { DraftRow, newObjectId, valueAtPath, type UndoEntry } from './DocumentGridEditing'
import { DocumentEditor } from './DocumentEditor'
import { ExplainDialog } from './ExplainDialog'
import { documentsToCsv, parseImportFile } from './importExport'
import { IndexesTab } from './IndexesTab'
import { MongoNavigator } from './MongoNavigator'
import { MongoQueryBar } from './MongoQueryBar'
import { PerformanceTab } from './PerformanceTab'
import { SchemaTab } from './SchemaTab'
import { addFilterValue, analyzeSchema } from './schema'
import { EmptyState, ErrorBox, errorText, firstDocument, formatBytes, numberValue } from './ui'
import { findSpec, readOptions, useMongoBrowser, type RunMongo } from './useMongoBrowser'
import { ValidationTab } from './ValidationTab'
import { targetDetails } from '../dbNavigation'
import { ValueCell } from '../ValueCell'
import { ValueInspector, type CellInspectorRequest } from '../ValueInspector'
import { useResultsFullscreen } from '../useResultsFullscreen'
import { flattenRow, normalizeCell } from '../dbValue'
import { useWindowedRows } from '../useWindowedRows'
import { useColumnWidths } from '../useColumnWidths'
import { JsonTree } from '@/components/loginspector/JsonTree'
import type { MongoQueryState } from './MongoQueryBar'
import './mongoExplorer.css'

type ViewMode = 'list' | 'table' | 'json'
type WorkspaceTab = 'documents' | 'aggregations' | 'schema' | 'indexes' | 'validation' | 'performance'

interface MongoWorkspaceProps {
  connection: DbConnection
  environment: string
  runMongo: RunMongo
  reloadToken: number
  modeSwitch: ReactNode
}

const VIEW_MODES: { id: ViewMode; label: string; icon: ReactNode }[] = [
  { id: 'list', label: 'Tree', icon: <List size={13} /> },
  { id: 'json', label: 'JSON', icon: <Braces size={13} /> },
  { id: 'table', label: 'Table', icon: <Table2 size={13} /> },
]

const TABS: { id: WorkspaceTab; label: string }[] = [
  { id: 'documents', label: 'Documents' },
  { id: 'aggregations', label: 'Aggregations' },
  { id: 'schema', label: 'Schema' },
  { id: 'indexes', label: 'Indexes' },
  { id: 'validation', label: 'Validation' },
  { id: 'performance', label: 'Performance' },
]

interface CollectionStats {
  count: number | null
  size: number | null
  avgObjSize: number | null
  nindexes: number | null
  totalIndexSize: number | null
}

function withoutId(doc: BsonDoc): BsonDoc {
  const { _id: _ignored, ...rest } = doc
  return rest
}

function columnType(value: unknown): string {
  if (value == null) return 'empty'
  if (Array.isArray(value)) return 'array'
  if (typeof value !== 'object') return typeof value
  const types: Record<string, string> = { $oid: 'ObjectId', $date: 'date', $numberInt: 'int32', $numberLong: 'int64', $numberDouble: 'double', $numberDecimal: 'decimal', $binary: 'binary' }
  return Object.entries(types).find(([key]) => key in value)?.[1] ?? 'object'
}

export function MongoWorkspace({ connection, environment, runMongo, reloadToken, modeSwitch }: MongoWorkspaceProps) {
  const navigator = useResizableSize({ storageKey: 'adomnia.database.mongoNavigatorWidth', defaultSize: 240, min: 180, maxRatio: 0.35 })
  const m = useMongoBrowser(connection, runMongo, reloadToken)
  const [tab, setTab] = useState<WorkspaceTab>('documents')
  const [view, setView] = useState<ViewMode>('table')
  const [insertText, setInsertText] = useState<string | null>(null)
  const [insertError, setInsertError] = useState('')
  const [notice, setNotice] = useState('')
  const [explainCommand, setExplainCommand] = useState<BsonDoc | null>(null)
  const [codeRequest, setCodeRequest] = useState<CodeRequest | null>(null)
  const [stats, setStats] = useState<CollectionStats | null>(null)
  const [transfer, setTransfer] = useState('')
  const [inspector, setInspector] = useState<CellInspectorRequest | null>(null)
  const [expandNested, setExpandNested] = useState(false)
  // Expand/Collapse all della vista Tree: il numero rimonta le card con il nuovo stato iniziale.
  const [treeOpen, setTreeOpen] = useState({ open: false, n: 0 })
  const [history, setHistory] = useState<MongoQueryEntry[]>(loadHistory)
  const [bulkUpdateText, setBulkUpdateText] = useState<string | null>(null)
  const [bulkError, setBulkError] = useState('')
  const [draftOpen, setDraftOpen] = useState(false)
  // Previous saved versions of the quick edits, per collection, newest last (kept for the app session).
  const [undoStack, setUndoStack] = useState<UndoEntry[]>([])
  // Campi per l'autocomplete: dal campione della pagina corrente, array come path senza `[]`.
  const fieldPaths = useMemo(() => [...new Set(analyzeSchema(m.docs).map((f) => f.path.replace(/\[\]/g, '')))], [m.docs])
  const updateHistory = (next: MongoQueryEntry[]) => { setHistory(next); saveHistory(next) }
  const collectionHistory = useMemo(() => (m.selected ? entriesFor(history, m.selected.db, m.selected.collection) : { favorites: [], recent: [] }), [history, m.selected])
  const { expanded, toggle, containerRef, focusProps } = useResultsFullscreen<HTMLElement>()
  // Virtualizzazione (DB-1.6) e colonne ridimensionabili (DB-1.7) della vista tabella.
  const tableRows = useMemo<Record<string, unknown>[]>(() => {
    if (view !== 'table' || tab !== 'documents') return []
    return expandNested
      ? m.docs.map((doc) => flattenRow(normalizeCell(doc, 'mongodb') as Record<string, unknown>))
      : (m.docs as Record<string, unknown>[])
  }, [view, tab, m.docs, expandNested])
  const selection = useRowSelection(tableRows)
  const windowed = useWindowedRows<Record<string, unknown>>(tableRows, 32, { enabled: tableRows.length > 80 })
  const columnWidths = useColumnWidths()

  const selected = m.selected
  const target = (db = selected?.db) => targetDetails(connection, environment, db)
  const limit = Math.min(1000, Math.max(1, Number(m.query.limit) || 20))
  const from = m.docs.length ? m.page * limit + 1 : 0
  const to = m.page * limit + m.docs.length
  const hasNext = m.total != null ? to < m.total : m.docs.length === limit

  useEffect(() => {
    setStats(null)
    if (!selected) return
    let alive = true
    runMongo({
      operation: 'aggregate', database: selected.db, collection: selected.collection, canonical: true,
      pipeline: [{ $collStats: { storageStats: {} } }, { $project: { 'storageStats.count': 1, 'storageStats.size': 1, 'storageStats.avgObjSize': 1, 'storageStats.nindexes': 1, 'storageStats.totalIndexSize': 1 } }],
    }).then((r) => {
      const s = (firstDocument(r).storageStats ?? {}) as BsonDoc
      if (alive) setStats({ count: numberValue(s.count), size: numberValue(s.size), avgObjSize: numberValue(s.avgObjSize), nindexes: numberValue(s.nindexes), totalIndexSize: numberValue(s.totalIndexSize) })
    }).catch(() => { /* $collStats needs clusterMonitor-like privileges; the header just omits stats */ })
    return () => { alive = false }
  }, [runMongo, selected, m.busy, tab])

  useEffect(() => { if (!notice) return; const t = window.setTimeout(() => setNotice(''), 4000); return () => window.clearTimeout(t) }, [notice])

  const collectionKey = selected ? `${selected.db}.${selected.collection}` : ''
  const undoEntries = undoStack.filter((entry) => entry.key === collectionKey)
  const pushUndo = (label: string, revert: () => Promise<void>) => setUndoStack((stack) => [...stack.slice(-49), { key: collectionKey, label, revert }])
  const restoreVersion = (doc: BsonDoc) => () => m.replaceDocument(doc, stringifyEditable(doc))
  const idText = (doc: BsonDoc) => bsonDisplay(doc._id)

  const setFieldQuick = async (doc: BsonDoc, path: string, value: unknown) => {
    if (!await confirm({ title: 'Update field', details: target(), message: `Set ${path} of document ${idText(doc)}?`, confirmLabel: 'Update' })) return
    await m.updateField(doc, { $set: { [path]: value } })
    pushUndo(`Edit ${path} of ${idText(doc)}`, restoreVersion(doc))
  }

  const deleteQuick = async (doc: BsonDoc) => {
    if (!await confirm({ title: 'Delete document', details: target(), message: `Delete document ${idText(doc)}? You can restore it with Undo.`, confirmLabel: 'Delete', variant: 'danger' })) return
    try {
      await m.deleteDocument(doc)
      pushUndo(`Delete ${idText(doc)}`, () => m.insertDocuments(stringifyEditable(doc)))
    } catch (e) { setNotice(`Delete failed: ${errorText(e)}`) }
  }

  const insertQuick = async (doc: BsonDoc) => {
    const withId: BsonDoc = '_id' in doc ? doc : { _id: { $oid: newObjectId() }, ...doc }
    if (!await confirm({ title: 'Insert document', details: target(), message: `Insert a document with ${Object.keys(doc).length} field(s) into ${selected?.collection}?`, confirmLabel: 'Insert' })) return
    await m.insertDocuments(stringifyEditable(withId))
    setDraftOpen(false)
    pushUndo(`Insert ${idText(withId)}`, () => m.deleteDocument(withId))
  }

  const undoLast = async () => {
    const last = undoEntries[undoEntries.length - 1]
    if (!last) return
    if (!await confirm({ title: 'Undo', details: target(), message: `Undo "${last.label}"? The version saved before it is restored.`, confirmLabel: 'Undo' })) return
    try {
      await last.revert()
      setUndoStack((stack) => stack.filter((entry) => entry !== last))
      setNotice(`Restored: ${last.label}`)
    } catch (e) { setNotice(`Undo failed: ${errorText(e)}`) }
  }

  const openInsert = (doc?: BsonDoc) => { setInsertError(''); setInsertText(doc ? stringifyEditable(doc) : '{\n  \n}') }

  const submitInsert = async (text: string) => {
    setInsertError('')
    try {
      await m.insertDocuments(text)
      setInsertText(null)
    } catch (e) {
      setInsertError(errorText(e))
    }
  }

  const withSpec = (action: (spec: ReturnType<typeof findSpec>) => void) => {
    try { action(findSpec(m.query)) } catch (e) { setNotice(errorText(e)) }
  }

  const importFile = async (file: File) => {
    setInsertError('')
    try {
      const docs = parseImportFile(file.name, await file.text())
      setInsertText(null)
      setTransfer(`Importing 0 / ${docs.length.toLocaleString()}`)
      const done = await m.importDocuments(docs, (n) => setTransfer(`Importing ${n.toLocaleString()} / ${docs.length.toLocaleString()}`))
      setNotice(`${done.toLocaleString()} documents imported from ${file.name}`)
    } catch (e) {
      setInsertError(errorText(e))
      setNotice(`Import failed: ${errorText(e)}`)
    } finally {
      setTransfer('')
    }
  }

  const [exportOpen, setExportOpen] = useState(false)
  const exportCollection = async (format: 'json' | 'csv') => {
    setExportOpen(false)
    if (!selected) return
    try {
      setTransfer('Exporting 0')
      const docs = await m.exportDocuments((n) => setTransfer(`Exporting ${n.toLocaleString()}`))
      const plain = docs.map((doc) => toEditable(doc))
      if (format === 'csv') download(`${selected.db}.${selected.collection}.csv`, documentsToCsv(plain, csvEscape), 'text/csv')
      else download(`${selected.db}.${selected.collection}.json`, JSON.stringify(plain, null, 2), 'application/json')
      setNotice(`${docs.length.toLocaleString()} documents exported`)
    } catch (e) {
      setNotice(`Export failed: ${errorText(e)}`)
    } finally {
      setTransfer('')
    }
  }

  const useSchemaField = (path: string) => {
    const field = path.replace(/\[\]/g, '')
    m.setQuery({ ...m.query, filter: `{ ${/^[A-Za-z_$][\w$]*$/.test(field) ? field : JSON.stringify(field)}: { $exists: true } }` })
    setTab('documents')
  }

  const runFind = (query: MongoQueryState = m.query) => {
    if (selected) updateHistory(recordQuery(history, selected.db, selected.collection, query))
    m.runQuery(query)
  }

  const filterLabel = () => (m.query.filter.trim() ? 'matching the current filter' : 'in the collection (no filter)')

  const submitBulkUpdate = async (text: string) => {
    setBulkError('')
    try {
      const update = validateUpdate(parseShellDoc(text, 'Update'))
      const ok = await confirm({
        title: 'Update documents',
        details: target(),
        message: `Apply this update to ${m.total != null ? m.total.toLocaleString() : 'every'} document(s) ${filterLabel()}?`,
        confirmLabel: 'Update documents',
        variant: 'danger',
      })
      if (!ok) return
      const r = await m.bulkUpdate(update)
      setBulkUpdateText(null)
      setNotice(`${r.matched.toLocaleString()} matched · ${r.modified.toLocaleString()} modified`)
    } catch (e) {
      setBulkError(errorText(e))
    }
  }

  const bulkDelete = async () => {
    const ok = await confirm({
      title: 'Delete documents',
      details: target(),
      message: `Permanently delete ${m.total != null ? m.total.toLocaleString() : 'every'} document(s) ${filterLabel()}? This cannot be undone.`,
      confirmLabel: 'Delete documents',
      variant: 'danger',
    })
    if (!ok) return
    try {
      const n = await m.bulkDelete()
      setNotice(`${n.toLocaleString()} documents deleted`)
    } catch (e) {
      setNotice(`Delete failed: ${errorText(e)}`)
    }
  }

  const useSchemaValue = (path: string, value: unknown) => {
    const nextQuery = { ...m.query, filter: addFilterValue(m.query.filter, path, toEditable(value)) }
    setTab('documents')
    if (selected) updateHistory(recordQuery(history, selected.db, selected.collection, nextQuery))
    m.runQuery(nextQuery)
  }

  let schemaFilter: BsonDoc | null = null
  try { schemaFilter = findSpec(m.query).filter } catch { schemaFilter = null }

  return (
    <div className="relative flex min-h-0 min-w-0 flex-1">
      <MongoNavigator
        target={target}
        width={navigator.size}
        databases={m.databases}
        expanded={m.expanded}
        loading={m.treeLoading}
        error={m.treeError}
        selected={selected}
        onRefresh={() => void m.refreshDatabases()}
        onToggle={m.toggleDb}
        onSelect={(db, collection) => { m.selectCollection(db, collection); setTab('documents') }}
        onCreateCollection={m.createCollection}
        onDropCollection={m.dropCollection}
        onRenameCollection={m.renameCollection}
      />
      <ResizeHandle label="Drag to resize databases" onMouseDown={navigator.startResize} />

      <section
        ref={containerRef}
        onMouseDownCapture={focusProps.onMouseDownCapture}
        className={cn(
          '@container flex min-h-0 min-w-0 flex-1 flex-col bg-surface-0',
          // Schermo intero vero (DB-1.5), come i risultati SQL.
          expanded && 'fixed inset-0 z-[240]',
        )}
      >
        {/* header: breadcrumb, stats, mode switch */}
        <div className="flex h-11 flex-none items-center gap-3 border-b border-border-1 bg-surface-1 px-3">
          {selected ? (
            <div className="flex min-w-0 flex-1 items-baseline gap-1.5 whitespace-nowrap">
              <span className="min-w-0 shrink truncate text-[12px] text-text-3">{selected.db}</span>
              <span className="text-text-4">/</span>
              <span className="min-w-0 truncate text-[13px] font-semibold text-text-1">{selected.collection}</span>
            </div>
          ) : (
            <span className="min-w-0 flex-1 truncate text-[12px] text-text-3">Select a collection</span>
          )}
          {selected && stats && (
            <div className="hidden flex-none items-center gap-3 text-[11px] text-text-3 @4xl:flex">
              <Stat label="documents" value={stats.count?.toLocaleString()} />
              <Stat label="storage" value={formatBytes(stats.size)} />
              <Stat label="avg doc" value={formatBytes(stats.avgObjSize)} />
              <Stat label={stats.nindexes === 1 ? 'index' : 'indexes'} value={stats.nindexes != null ? `${stats.nindexes} · ${formatBytes(stats.totalIndexSize)}` : undefined} />
            </div>
          )}
          <div className="ml-auto flex-none">{modeSwitch}</div>
        </div>

        {selected && (
          <div role="tablist" aria-label="Collection views" className="flex h-9 flex-none items-end gap-1 overflow-x-auto overflow-y-hidden border-b border-border-1 bg-surface-1 px-2 [scrollbar-width:none]">
            {TABS.map((t) => (
              <button
                key={t.id}
                type="button"
                role="tab"
                aria-selected={tab === t.id}
                onClick={() => setTab(t.id)}
                className={cn('relative h-9 flex-none whitespace-nowrap px-3 text-[12px] font-medium transition-colors', tab === t.id ? 'text-text-1' : 'text-text-3 hover:text-text-2')}
              >
                {t.label}
                {tab === t.id && <span className="absolute inset-x-2 bottom-0 h-0.5 rounded-full bg-accent" />}
              </button>
            ))}
          </div>
        )}

        {!selected ? (
          <EmptyState title="Browse your data" text="Pick a collection from the database tree to see, filter and edit its documents." />
        ) : tab === 'aggregations' ? (
          <AggregationsTab target={target()} key={`${selected.db}.${selected.collection}`} runMongo={runMongo} db={selected.db} collection={selected.collection} onExportCode={(pipeline) => setCodeRequest({ kind: 'aggregate', db: selected.db, collection: selected.collection, pipeline })} />
        ) : tab === 'schema' ? (
          <SchemaTab key={`${selected.db}.${selected.collection}`} runMongo={runMongo} db={selected.db} collection={selected.collection} filter={schemaFilter} onUseField={useSchemaField} onUseValue={useSchemaValue} />
        ) : tab === 'indexes' ? (
          <IndexesTab runMongo={runMongo} db={selected.db} collection={selected.collection} />
        ) : tab === 'performance' ? (
          <PerformanceTab target={target('admin')} runMongo={runMongo} db={selected.db} />
        ) : tab === 'validation' ? (
          <ValidationTab runMongo={runMongo} db={selected.db} collection={selected.collection} />
        ) : (
          <>
            <MongoQueryBar
              key={`${selected.db}.${selected.collection}`}
              value={m.query}
              running={m.loading}
              disabled={false}
              onChange={m.setQuery}
              onFind={runFind}
              onReset={m.resetQuery}
              history={collectionHistory}
              onPickHistory={(entry) => { updateHistory(recordQuery(history, entry.db, entry.collection, entry.query)); m.runQuery(entry.query) }}
              onToggleFavorite={(entry) => updateHistory(toggleFavorite(history, entry.id))}
              onRemoveHistory={(entry) => updateHistory(removeEntry(history, entry.id))}
              fields={fieldPaths}
            />

            <div className="flex h-10 flex-none items-center gap-1 overflow-hidden whitespace-nowrap border-b border-border-1 bg-surface-1 px-3">
              <button type="button" onClick={() => openInsert()} title="Add data" className="flex h-7 flex-none items-center gap-1.5 rounded-md bg-accent/15 px-2.5 text-[11.5px] font-semibold text-accent hover:bg-accent/25">
                <Plus size={13} /> <span className="hidden @2xl:inline">Add data</span>
              </button>
              {view === 'table' && <ToolbarButton icon={<Plus size={13} />} label="Insert row" onClick={() => setDraftOpen(true)} disabled={m.busy || draftOpen} title="Add an empty row to fill in; double-click a cell to edit it, Delete removes the focused row" />}
              <ToolbarButton icon={<Undo2 size={13} />} label={undoEntries.length ? `Undo (${undoEntries.length})` : 'Undo'} onClick={() => void undoLast()} disabled={m.busy || undoEntries.length === 0} title={undoEntries.length ? `Restore the version saved before: ${undoEntries[undoEntries.length - 1]?.label}` : 'No quick edit to undo in this collection'} />
              <div className="relative flex-none" onBlur={(e) => { if (!e.currentTarget.contains(e.relatedTarget as Node)) setExportOpen(false) }}>
                <ToolbarButton icon={<Download size={13} />} label="Export" onClick={() => setExportOpen((v) => !v)} disabled={!!transfer} title="Export every document matching the filter" />
                {exportOpen && (
                  <div role="menu" className="fixed z-40 mt-1 w-44 rounded-md border border-border-2 bg-surface-2 py-1 shadow-2xl">
                    <button type="button" role="menuitem" onClick={() => void exportCollection('json')} className="block w-full px-3 py-1.5 text-left text-[11.5px] text-text-1 hover:bg-surface-3">JSON <span className="text-text-4">· full types</span></button>
                    <button type="button" role="menuitem" onClick={() => void exportCollection('csv')} className="block w-full px-3 py-1.5 text-left text-[11.5px] text-text-1 hover:bg-surface-3">CSV <span className="text-text-4">· dotted columns</span></button>
                  </div>
                )}
              </div>
              <ToolbarButton icon={<PencilLine size={13} />} label="Update" onClick={() => { setBulkError(''); setBulkUpdateText('{\n  $set: {\n    \n  }\n}') }} disabled={m.busy || m.docs.length === 0} title="Update every document matching the filter (updateMany)" />
              <ToolbarButton icon={<Trash2 size={13} />} label="Delete" onClick={() => void bulkDelete()} disabled={m.busy || m.docs.length === 0} title="Delete every document matching the filter (deleteMany)" />
              <ToolbarButton icon={<Gauge size={13} />} label="Explain" onClick={() => withSpec((s) => setExplainCommand({ find: selected.collection, filter: s.filter, ...(s.projection ? { projection: s.projection } : {}), ...(s.sort ? { sort: s.sort } : {}), skip: s.skip, limit: s.limit, ...readOptions(s) }))} />
              <ToolbarButton icon={<Code2 size={13} />} label="To code" onClick={() => withSpec((s) => setCodeRequest({ kind: 'find', db: selected.db, collection: selected.collection, ...s }))} />
              {transfer && <span className="ml-2 flex min-w-0 items-center gap-1.5 text-[11px] text-text-3"><Loader2 size={12} className="flex-none animate-spin" /><span className="truncate">{transfer}</span></span>}
              <div className="ml-auto flex min-w-0 items-center gap-1.5">
                {m.loading && <Loader2 size={13} className="animate-spin text-text-4" />}
                <span className="min-w-0 truncate text-[11px] tabular-nums text-text-3">
                  {from}–{to}{m.total != null && <> of <b className="font-semibold text-text-1">{m.total.toLocaleString()}</b></>}
                  {m.durationMs != null && <span className="hidden text-text-4 @3xl:inline"> · {m.durationMs} ms</span>}
                  {m.total != null && m.docs.length < m.total && (
                    // Quanto è caricato davvero (DB-1.5): l'Explorer porta in memoria solo la pagina.
                    <span className="hidden text-warning @5xl:inline" title="Only the current page is loaded. Use the pager to load more."> · only the current page is loaded: {m.docs.length} of {m.total.toLocaleString()}</span>
                  )}
                </span>
                <button type="button" aria-label="Previous page" onClick={() => m.goToPage(m.page - 1)} disabled={m.page === 0 || m.loading} className="grid h-7 w-7 flex-none place-items-center rounded-md text-text-3 hover:bg-surface-2 hover:text-text-1 disabled:opacity-30"><ChevronLeft size={14} /></button>
                <button type="button" aria-label="Next page" onClick={() => m.goToPage(m.page + 1)} disabled={!hasNext || m.loading} className="grid h-7 w-7 flex-none place-items-center rounded-md text-text-3 hover:bg-surface-2 hover:text-text-1 disabled:opacity-30"><ChevronRight size={14} /></button>
                <button type="button" aria-label="Refresh documents" onClick={() => m.goToPage(m.page)} className="grid h-7 w-7 flex-none place-items-center rounded-md text-text-3 hover:bg-surface-2 hover:text-text-1"><RefreshCw size={13} /></button>
                <div role="tablist" aria-label="Document view" className="ml-1 flex flex-none rounded-md border border-border-2 p-0.5">
                  {VIEW_MODES.map((mode) => (
                    <button
                      key={mode.id}
                      type="button"
                      role="tab"
                      aria-selected={view === mode.id}
                      title={mode.label}
                      aria-label={mode.label}
                      onClick={() => setView(mode.id)}
                      className={cn('grid h-6 w-7 place-items-center rounded', view === mode.id ? 'bg-surface-3 text-text-1' : 'text-text-4 hover:text-text-1')}
                    >
                      {mode.icon}
                    </button>
                  ))}
                </div>
                {view === 'list' && (
                  <button type="button" onClick={() => setTreeOpen((s) => ({ open: !s.open, n: s.n + 1 }))} title={treeOpen.open ? 'Collapse all fields' : 'Expand all fields'} aria-label={treeOpen.open ? 'Collapse all fields' : 'Expand all fields'} className="grid h-7 w-7 flex-none place-items-center rounded-md text-text-3 hover:bg-surface-2 hover:text-text-1">
                    {treeOpen.open ? <ChevronsDownUp size={13} /> : <ChevronsUpDown size={13} />}
                  </button>
                )}
                <button type="button" onClick={() => setExpandNested((value) => !value)} aria-pressed={expandNested} title={expandNested ? 'Show nested fields as one cell' : 'Expand nested values into dotted columns'} className={cn('grid h-7 w-7 flex-none place-items-center rounded-md hover:bg-surface-2', expandNested ? 'text-accent' : 'text-text-3 hover:text-text-1')}>
                  <ListTree size={13} />
                </button>
                <button type="button" onClick={toggle} title={expanded ? 'Exit full screen (Esc)' : 'Full screen (Ctrl+Shift+F)'} className="grid h-7 w-7 flex-none place-items-center rounded-md text-text-3 hover:bg-surface-2 hover:text-text-1">
                  {expanded ? <Minimize2 size={13} /> : <Maximize2 size={13} />}
                </button>
              </div>
            </div>

            <div className="db-result-split">
              <div ref={windowed.scrollRef} className="min-h-0 flex-1 overflow-auto">
                <ErrorBox message={m.error} className="m-3" />
                {!m.loading && !m.error && m.docs.length === 0 ? (
                  <EmptyState title="No documents" text="Nothing matches this query. Change the filter or add data." />
                ) : view === 'list' ? (
                  <div className="space-y-2 p-3">
                    {m.docs.map((doc, i) => (
                      <DocumentCard
                        key={`${treeOpen.n}:${JSON.stringify(doc._id ?? i)}`}
                        doc={doc}
                        defaultOpen={treeOpen.open}
                        fieldEdit={{
                          set: async (path, value) => { await m.updateField(doc, { $set: { [path]: value } }); pushUndo(`Edit ${path} of ${idText(doc)}`, restoreVersion(doc)) },
                          unset: async (path) => {
                            if (await confirm({ title: 'Remove field', details: target(), message: `Remove ${path} from this document?`, confirmLabel: 'Remove field', variant: 'danger' })) {
                              try { await m.updateField(doc, { $unset: { [path]: '' } }); pushUndo(`Remove ${path} of ${idText(doc)}`, restoreVersion(doc)) } catch (e) { setNotice(errorText(e)) }
                            }
                          },
                        }}
                        busy={m.busy}
                        onSave={async (text) => { await m.replaceDocument(doc, text); pushUndo(`Edit ${idText(doc)}`, restoreVersion(doc)) }}
                        onDelete={async () => { await m.deleteDocument(doc); pushUndo(`Delete ${idText(doc)}`, () => m.insertDocuments(stringifyEditable(doc))) }}
                        onClone={() => openInsert(withoutId(doc))}
                      />
                    ))}
                  </div>
                ) : view === 'json' ? (
                  // JSON comprimibile (DB-1.8), con i valori Mongo già leggibili.
                  <JsonTree value={m.docs.map((doc) => toEditable(doc))} className="min-h-0 flex-1" startExpanded={1} />
                ) : (
                  <DocumentTable
                    {...selection}
                    allRows={tableRows}
                    rows={windowed.rows}
                    start={windowed.start}
                    paddingTop={windowed.paddingTop}
                    paddingBottom={windowed.paddingBottom}
                    widthOf={columnWidths.widthOf}
                    gripProps={columnWidths.gripProps}
                    rawDocs={m.docs}
                    offset={m.page * limit}
                    expandNested={expandNested}
                    onInspect={setInspector}
                    edit={{ busy: m.busy, draftOpen, setField: setFieldQuick, remove: (doc) => void deleteQuick(doc), insert: insertQuick, closeDraft: () => setDraftOpen(false) }}
                  />
                )}
              </div>
              {selection.selected && <RowDetails row={selection.selected} mongo close={() => selection.select()} />}
            </div>
          </>
        )}
      </section>

      {insertText != null && selected && (
        <div className="fixed inset-0 z-[260] grid place-items-center bg-black/55 p-4" role="presentation" onMouseDown={(e) => { if (e.target === e.currentTarget) setInsertText(null) }}>
          <div role="dialog" aria-modal="true" aria-labelledby="mongo-insert-title" className="w-full max-w-2xl overflow-hidden rounded-md border border-border-2 bg-surface-2 shadow-2xl">
            <div className="flex h-11 items-center gap-2 border-b border-border-1 px-3.5">
              <FileJson size={14} className="text-accent" />
              <h3 id="mongo-insert-title" className="text-[13px] font-semibold text-text-1">Insert into {selected.collection}</h3>
              <label className="ml-auto flex h-7 cursor-pointer items-center gap-1.5 rounded-md border border-border-2 px-2.5 text-[11.5px] text-text-2 hover:bg-surface-3 hover:text-text-1">
                <Upload size={12} /> Import file
                <input type="file" accept=".json,.ndjson,.jsonl,.csv" className="sr-only" onChange={(e) => { const f = e.target.files?.[0]; e.target.value = ''; if (f) void importFile(f) }} />
              </label>
              <button type="button" onClick={() => setInsertText(null)} aria-label="Close insert dialog" className="grid h-7 w-7 place-items-center rounded text-text-3 hover:bg-surface-3 hover:text-text-1"><X size={14} /></button>
            </div>
            <DocumentEditor
              initial={insertText}
              busy={m.busy}
              submitLabel="Insert"
              hint="One document or an array · or import JSON / NDJSON / CSV"
              onCancel={() => setInsertText(null)}
              onSubmit={submitInsert}
            />
            {insertError && <div className="border-t border-error/30 bg-error/10 px-3.5 py-2 text-[11px] text-error">{insertError}</div>}
          </div>
        </div>
      )}

      {bulkUpdateText != null && selected && (
        <div className="fixed inset-0 z-[260] grid place-items-center bg-black/55 p-4" role="presentation" onMouseDown={(e) => { if (e.target === e.currentTarget) setBulkUpdateText(null) }}>
          <div role="dialog" aria-modal="true" aria-labelledby="mongo-bulk-title" className="w-full max-w-2xl overflow-hidden rounded-md border border-border-2 bg-surface-2 shadow-2xl">
            <div className="flex h-11 items-center gap-2 border-b border-border-1 px-3.5">
              <PencilLine size={14} className="text-accent" />
              <h3 id="mongo-bulk-title" className="min-w-0 truncate text-[13px] font-semibold text-text-1">Update documents in {selected.collection}</h3>
              <button type="button" onClick={() => setBulkUpdateText(null)} aria-label="Close update dialog" className="ml-auto grid h-7 w-7 flex-none place-items-center rounded text-text-3 hover:bg-surface-3 hover:text-text-1"><X size={14} /></button>
            </div>
            <div className="border-b border-border-1 bg-surface-1 px-3.5 py-2 text-[11px] text-text-3">
              Filter <code className="font-mono text-text-1">{m.query.filter.trim() || '{}'}</code>
              {m.total != null && <> · <b className="font-semibold text-text-1">{m.total.toLocaleString()}</b> documents</>}
            </div>
            <DocumentEditor
              initial={bulkUpdateText}
              busy={m.busy}
              submitLabel="Update documents"
              hint="Update operators: $set, $unset, $inc, $push… · Ctrl+Enter to apply"
              onCancel={() => setBulkUpdateText(null)}
              onSubmit={submitBulkUpdate}
            />
            {bulkError && <div className="border-t border-error/30 bg-error/10 px-3.5 py-2 text-[11px] text-error">{bulkError}</div>}
          </div>
        </div>
      )}

      {explainCommand && selected && <ExplainDialog runMongo={runMongo} db={selected.db} command={explainCommand} onClose={() => setExplainCommand(null)} />}
      {codeRequest && <CodeExportDialog request={codeRequest} onClose={() => setCodeRequest(null)} />}
      {inspector && <ValueInspector request={inspector} onClose={() => setInspector(null)} />}

      {notice && (
        <div role="status" className="absolute bottom-4 right-4 z-40 max-w-md rounded-lg border border-border-2 bg-surface-2 px-3.5 py-2 text-[11.5px] text-text-1 shadow-xl">{notice}</div>
      )}
    </div>
  )
}

function Stat({ label, value }: { label: string; value: string | undefined }) {
  if (value == null || value === '—') return null
  return <span className="whitespace-nowrap"><b className="font-semibold tabular-nums text-text-2">{value}</b> {label}</span>
}

function ToolbarButton({ icon, label, onClick, disabled, title }: { icon: ReactNode; label: string; onClick: () => void; disabled?: boolean; title?: string }) {
  return (
    <button type="button" onClick={onClick} disabled={disabled} title={title ?? label} aria-label={label} className="flex h-7 flex-none items-center gap-1.5 rounded-md px-2 text-[11.5px] text-text-2 hover:bg-surface-2 hover:text-text-1 disabled:opacity-40">
      {icon} <span className="hidden @3xl:inline">{label}</span>
    </button>
  )
}

interface DocumentTableProps extends Selection {
  /** Tutte le righe della pagina (già piatte in modalità "Expand nested"). */
  allRows: Record<string, unknown>[]
  /** Sole righe da rendere, dalla virtualizzazione. */
  rows: Record<string, unknown>[]
  start: number
  paddingTop: number
  paddingBottom: number
  widthOf: (column: string) => number | undefined
  gripProps: (column: string) => {
    onMouseDown: (event: ReactMouseEvent<HTMLElement>) => void
    onDoubleClick: (event: ReactMouseEvent<HTMLElement>) => void
  }
  /** Documenti grezzi, per la vista documento dell'Inspector. */
  rawDocs: BsonDoc[]
  offset: number
  expandNested: boolean
  onInspect: (request: CellInspectorRequest) => void
  edit: {
    busy: boolean
    draftOpen: boolean
    setField: (doc: BsonDoc, path: string, value: unknown) => Promise<void>
    remove: (doc: BsonDoc) => void
    insert: (doc: BsonDoc) => Promise<void>
    closeDraft: () => void
  }
}

function DocumentTable({ selected, select, allRows, rows, start, paddingTop, paddingBottom, widthOf, gripProps, rawDocs, offset, expandNested, onInspect, edit }: DocumentTableProps) {
  const [editingCell, setEditingCell] = useState<string | null>(null)
  const columns = useMemo(
    () => (expandNested
      ? [...new Set(allRows.flatMap((row) => Object.keys(row)))]
      : documentColumns(rawDocs)),
    [expandNested, allRows, rawDocs],
  )
  return (
    <table className="mongo-document-grid border-separate border-spacing-0 text-left" aria-label="MongoDB documents">
      <colgroup>
        <col style={{ width: 40 }} />
        {columns.map((col) => (
          <col key={col} style={widthOf(col) ? { width: widthOf(col) } : undefined} />
        ))}
      </colgroup>
      <thead className="sticky top-0 z-10">
        <tr>
          <th className="sticky left-0 z-20 w-10 border-b border-r border-border-1 bg-surface-2" />
          {columns.map((col) => (
            <th key={col} className="relative h-8 whitespace-nowrap border-b border-r border-border-1 bg-surface-2 px-3 text-[11.5px] font-semibold text-text-1" style={{ width: widthOf(col) }}>
              <div className="mongo-column-heading"><span>{col}</span><small>{columnType(allRows.find((row) => row[col] != null)?.[col])}</small></div>
              <div {...gripProps(col)} className="absolute right-0 top-0 h-full w-1.5 cursor-col-resize hover:bg-accent/40" aria-hidden="true" />
            </th>
          ))}
        </tr>
      </thead>
      <tbody>
        {edit.draftOpen && <DraftRow columns={columns} busy={edit.busy} onSave={edit.insert} onCancel={edit.closeDraft} />}
        {paddingTop > 0 && <tr role="presentation" style={{ height: paddingTop }}><td colSpan={columns.length + 1} /></tr>}
        {rows.map((row, i) => {
          const raw = rawDocs[start + i]
          return (
            <tr key={JSON.stringify(raw?._id ?? start + i)} className="group db-record" role="row" aria-selected={selected === row}
              onClick={event => { if (!(event.target as Element).closest('button')) select(row) }}
              onKeyDown={event => {
                if (event.target === event.currentTarget && event.key === 'Delete' && raw && '_id' in raw) { event.preventDefault(); edit.remove(raw); return }
                if (event.target !== event.currentTarget || (event.key !== 'Enter' && event.key !== ' ')) return
                event.preventDefault()
                select(row)
              }}
              tabIndex={0}>
              <td className="sticky left-0 border-b border-r border-border-1 bg-surface-1 px-2 text-right font-mono text-[10px] text-text-4 group-hover:bg-surface-2">
                {/* Il numero di riga apre la vista documento (DB-1.4). */}
                <button
                  type="button"
                  onClick={() => onInspect({
                    title: `Document ${offset + start + i + 1}`,
                    value: raw ?? row,
                    kind: 'Document',
                    driver: 'mongodb',
                    document: raw ?? (row as BsonDoc),
                    copyText: JSON.stringify(raw ?? row, null, 2),
                  })}
                  className="rounded px-1 hover:bg-surface-3 hover:text-text-1"
                  title="Open document view"
                >
                  {offset + start + i + 1}
                </button>
                {raw && '_id' in raw && <button type="button" onClick={() => edit.remove(raw)} aria-label="Delete document" title="Delete document (Delete)" className="ml-0.5 hidden rounded px-0.5 align-middle text-text-4 hover:text-error group-hover:inline"><Trash2 size={11} /></button>}
              </td>
              {columns.map((col) => {
                const cellKey = `${start + i}|${col}`
                const editable = !!raw && '_id' in raw && col !== '_id'
                return (
                <td key={col} role="gridcell" tabIndex={-1} className="h-8 max-w-[320px] truncate border-b border-r border-border-1 px-3 text-[11.5px] group-hover:bg-surface-1" style={{ maxWidth: widthOf(col) }}
                  onDoubleClick={editable ? () => setEditingCell(cellKey) : undefined}
                  onKeyDown={editable ? (event) => {
                    if (editingCell === cellKey || (event.key !== 'Enter' && event.key !== 'F2')) return
                    event.preventDefault()
                    event.stopPropagation()
                    setEditingCell(cellKey)
                  } : undefined}
                  title={editable && editingCell !== cellKey ? 'Double-click or F2 to edit' : undefined}>
                  {editingCell === cellKey && raw ? (
                    <InlineValueEditor value={valueAtPath(raw, col)} onCancel={() => setEditingCell(null)} onSave={async (value) => { await edit.setField(raw, col, value); setEditingCell(null) }} />
                  ) : col in row ? (
                    <ValueCell
                      variant={expandNested ? 'sql' : 'mongo'}
                      column={col}
                      value={row[col]}
                      onInspect={(value, kind) => onInspect({ title: `${col} · document ${offset + start + i + 1}`, value, kind, driver: 'mongodb' })}
                    />
                  ) : <span className="text-text-4">—</span>}
                </td>
                )
              })}
            </tr>
          )
        })}
        {paddingBottom > 0 && <tr role="presentation" style={{ height: paddingBottom }}><td colSpan={columns.length + 1} /></tr>}
      </tbody>
    </table>
  )
}
