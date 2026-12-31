import { Administration } from './admin/Administration'
import { reports } from './admin/catalog'
import { Columns2, Rows2, PanelTop, Lock, ShieldCheck } from 'lucide-react'
import { readQueryStream } from './queryProgress'
import { QueryStatus } from './QueryStatus'
import { ResultSetTabs, resultSetAt } from './ResultSetTabs'
import { formatJsonViewerContent } from '@/lib/jsonViewer'
import { formatSqlLayout } from './queryEditing'
import { DbPalette, type DbChoice } from './DbPalette'
import { chord, databaseLabel, defaultKeys, environmentOf, moveTab, readPreference, safeModeOf, targetDetails, type DbAction, type DbPreference } from './dbNavigation'
import { OperationLog } from './OperationLog'
import { changesSchema, createSchemaCache } from './schemaCache'

/** DROP, TRUNCATE, Mongo drops, FLUSHDB/FLUSHALL and Elasticsearch DELETE have no undo. */
const IRREVERSIBLE_RE = /\b(DROP|TRUNCATE|dropCollection|dropDatabase|FLUSHDB|FLUSHALL)\b|"method"\s*:\s*"DELETE"/i
import { usePanelActiveRef } from '@/components/layout/PanelActivity'
import { detachedPanelOfThisWindow } from '@/lib/panel-windows-api'
import { openRailItemInWindow } from '@/stores/panelWindows'
import { Search, Table2 } from 'lucide-react'
import { DriverPicker } from './DatabaseTools'
import { DbDriverIcon, type SelectableDbDriver } from './dbShared'
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { DATABASE_PENDING_CONNECTION_KEY, takeDatabaseQueryHandoff } from '@/lib/moduleHandoff'
import { Braces, CheckCircle2, Database, LayoutList, X } from 'lucide-react'
import { cn } from '@/lib/utils'
import { visibleInterval } from '@/lib/visiblePolling'
import { useServerPort, serverUrl, sidecarFetch } from '@/lib/useServerPort'
import { confirm } from '@/lib/confirmDialog'
import { EnvironmentBadge } from '../environment/EnvironmentBadge'
import { useResolvedVars } from '@/stores/environments'
import { useAppStore } from '@/stores/app'
import { safeStorageGet, safeStoragePut } from '@/lib/wailsStorage'
import { StoragePut } from '@/wailsjs/go/main/App'
import { ConnectionsSidebar } from './ConnectionsSidebar'
import { QueryEditor, type RunScope, type SnippetRequest } from './QueryEditor'
import { QueryConsole, literalBody } from './QueryConsole'
import { ResultsView } from './ResultsView'
import { useTableEditing } from './edit/useTableEditing'
import { EDITABLE_DRIVERS } from './edit/tableEdit'
import { ValueSearchDialog } from './edit/ValueSearchDialog'
import { ExportDialog, type ExportSource } from './transfer/ExportDialog'
import { ImportDialog } from './transfer/ImportDialog'
import { SyncDialog } from './transfer/SyncDialog'
import { BackupDialog } from './transfer/BackupDialog'
import { sqlAliases, sqlFunctions } from './sqlComplete'
import { countRewrite, interpret, splitStatements, type DbKind, type QueryInterpretation } from './queryInterpreter'
import { useDbSchema } from './useDbSchema'
import { useDbEngines } from './dbEngines'
import { AiQueryAssistant } from './AiQueryAssistant'
import type { AiSchemaTable } from './aiQuerySuggest'
import { isAICompanionAvailable } from '@/lib/aiAvailability'
import { useSettingsStore } from '@/stores/settings'
import {
  SAVED_QUERIES_KEY, addSavedQuery, createHistoryRecord, createSavedQuery, exportSavedQueries, filterSavedQueries, importSavedQueries,
  MAX_HISTORY, mergeSavedQueries, migrateFavorites, migrateHistory, normalizeSavedQueries, queryFamily, removeSavedQuery, renameSavedQuery, setPersonal,
  type SavedQuery,
} from './savedQueries'
import { RightRail } from './RightRail'
import { MongoWorkspace } from './mongo/MongoWorkspace'
import { toEditable } from './mongo/bson'
import { ResizeHandle } from '@/components/ui/ResizeHandle'
import { useResizableSize } from '@/hooks/useResizableSize'
import {
  CONNECTIONS_KEY, DRIVER_META, FAVORITES_KEY, HISTORY_KEY, MONGO_DEFAULT_QUERY,
  SQL_DEFAULT_QUERY, REDIS_DEFAULT_QUERY, ELASTIC_DEFAULT_QUERY, isDangerousRedis, STORAGE_BUCKET, WORKSPACE_KEY,
  blankConnection, blankTab, browseQuery, columnsQuery, countQuery, csvEscape, download,
  createObjectQuery, defaultConnectionName, isPristineConnection, SCRIPT_DRIVERS, extractColumns, extractCount, extractNames, extractSchemaItems, introspectionQuery, namespacesQuery,
  isDangerous, isDangerousMongo, nextQueryName, normalizeConnection, parseQueryWorkspace, substituteVars, validateConnection,
  type DbConnection, type DbResult, type HistoryItem, type QueryTab, type QueryWorkspaceState, type SchemaColumn, type SchemaItem, type SchemaObjectKind,
  upsertConnectionFromRef,
} from './dbShared'
import { connectionForDatasource } from './datasourceMatch'
import {
  clearDatabaseConnectionSecrets,
  hydrateDatabaseConnections,
  protectDatabaseConnection,
  serializeDatabaseConnections,
  sealDatabaseConnection,
} from './dbSecrets'
import { DATABASE_ACTIVITY_INTENT, useEntityHandoff } from '@/lib/entities/dispatch'
import { useSessionViewState } from '@/lib/sessionViewState'
import { showEntityNotice } from '@/lib/entities/notice'

function useSharedDatabase() {
  const [connections, setConnections] = useState<DbConnection[]>([])
  const connectionDrafts = useRef<DbConnection[]>([])
  const saveQueue = useRef<Promise<void>>(Promise.resolve())
  const saveGeneration = useRef(0)
  const [statuses, setStatuses] = useState<Record<string, { state: string; latencyMs: number; error?: string }>>({})
  const [history, setHistory] = useState<HistoryItem[]>([])
  const [saved, setSaved] = useState<SavedQuery[]>([])
  const [preferences, setPreferences] = useState(() => readPreference<Record<string, DbPreference>>('preferences', {}))
  const [bindings, setBindings] = useState(() => readPreference('bindings', defaultKeys))
  const historyQueue = useRef(Promise.resolve())
  const saveHistory = (next: HistoryItem[]) => {
    historyQueue.current = historyQueue.current.catch(() => undefined).then(() => safeStoragePut(STORAGE_BUCKET, HISTORY_KEY, JSON.stringify(next)))
  }
  const latestHistory = useRef<HistoryItem[]>([])
  const replaceHistory = (items: HistoryItem[]) => {
    latestHistory.current = items
    setHistory(items)
  }
  // Shared by both panes: a DDL run in one refreshes the other when it shows the same connection.
  const [schemaCache] = useState(() => createSchemaCache())
  const [schemaToken, setSchemaToken] = useState(0)
  return { schemaCache, schemaToken, setSchemaToken, connections, setConnections, connectionDrafts, saveQueue, saveGeneration, statuses, setStatuses, history, setHistory, saved, setSaved, preferences, setPreferences, bindings, setBindings, latestHistory, replaceHistory, saveHistory }
}

const KIND_LABELS: Record<SchemaObjectKind, string> = {
  table: 'Table', view: 'View', index: 'Index', foreign_key: 'Foreign key',
  procedure: 'Procedure', function: 'Function', trigger: 'Trigger',
  sequence: 'Sequence', package: 'Package', synonym: 'Synonym',
  collection: 'Collection', key: 'Key',
}

/** The database a Mongo command names, '' when it uses the connection's own. */
function mongoDatabase(text: string): string {
  try {
    const { database } = JSON.parse(text) as { database?: unknown }
    return typeof database === 'string' ? database : ''
  } catch { return '' }
}

type QueryLayout = 'single' | 'vertical' | 'horizontal'

export function DatabasePanel() {
  const shared = useSharedDatabase()
  const [layout, setLayout] = useState<QueryLayout>('single')
  const [focused, setFocused] = useState(0)
  const [seed, setSeed] = useState<QueryTab>()
  const [busy, setBusy] = useState(false)
  const change = (next: QueryLayout, tab: QueryTab) => {
    if (layout === 'single') setSeed(tab)
    if (next === 'single') setFocused(0)
    setLayout(next)
  }
  return <div className="db-panes" data-layout={layout}>
    <DatabasePane shared={shared} focused={focused === 0} focus={() => setFocused(0)} layout={layout} change={change} busy={busy} />
    {layout !== 'single' && <DatabasePane secondary seed={seed} shared={shared} focused={focused === 1} focus={() => setFocused(1)} layout={layout} change={change} busy={busy} onBusy={setBusy} />}
  </div>
}

function DatabasePane({ shared, secondary, focused, focus, layout, change, seed, busy, onBusy }: {
  shared: ReturnType<typeof useSharedDatabase>
  secondary?: boolean
  focused: boolean
  focus: () => void
  layout: QueryLayout
  change: (next: QueryLayout, tab: QueryTab) => void
  seed?: QueryTab
  busy: boolean
  onBusy?: (value: boolean) => void
}) {
  const { schemaCache, schemaToken, setSchemaToken, connections, setConnections, connectionDrafts, saveQueue, saveGeneration, statuses, setStatuses, history, saved, setSaved, preferences, setPreferences, bindings, setBindings, latestHistory, replaceHistory, saveHistory } = shared
  const workspaceKey = secondary ? WORKSPACE_KEY + '-compare' : WORKSPACE_KEY
  const split = layout !== 'single'
  const [adminOpen, setAdminOpen] = useState(false)
  const [library, setLibrary] = useState<'Log' | null>(null)
  const [started, setStarted] = useState(0)
  const [progress, setProgress] = useState('')

  const connectionsPane = useResizableSize({ storageKey: 'adomnia.database.connectionsWidth', defaultSize: 284, min: 260, maxRatio: 0.4 })
  const rightPane = useResizableSize({ storageKey: 'adomnia.database.sideWidth', defaultSize: 246, min: 210, maxRatio: 0.4 })
  const editorPane = useResizableSize({ storageKey: 'adomnia.database.editorHeight', defaultSize: 360, min: 260, maxRatio: 0.7, axis: 'y' })
  const port = useServerPort()
  const vars = useResolvedVars()

  const [activeId, setActiveId] = useState('')
  const pendingWorkspace = useRef<(() => Promise<void>) | null>(null)
  useEffect(() => {
    const flush = () => { void pendingWorkspace.current?.() }
    window.addEventListener('pagehide', flush)
    return () => { window.removeEventListener('pagehide', flush); flush() }
  }, [])
  const [tabs, setTabs] = useState<QueryTab[]>([blankTab('Query 1')])
  const [activeTabId, setActiveTabId] = useState(tabs[0].id)
  const [limit, setLimit] = useState(200)
  const [timeoutMs, setTimeoutMs] = useState(30000)
  const [result, setResult] = useState<DbResult | null>(null)
  const [resultSetIndex, setResultSetIndex] = useState(0)
  /** The SQL behind the result on screen, so the grid can tell which table it edits. */
  const [resultQuery, setResultQuery] = useState('')
  const [valueSearch, setValueSearch] = useState(false)
  const [transfer, setTransfer] = useState<{ mode: 'export'; source: ExportSource } | { mode: 'import'; table?: string } | { mode: 'sync' } | { mode: 'backup' } | null>(null)
  useEffect(() => { if (!result) setResultSetIndex(0) }, [result])
  const [message, setMessage] = useState('')
  const [error, setError] = useState('')
  const [running, setRunning] = useState(false)
  const runAbort = useRef<AbortController | null>(null)
  const engines = useDbEngines(port)
  useEffect(() => { onBusy?.(running) }, [running, onBusy])
  useEffect(() => () => runAbort.current?.abort(), [])
  const [logs, setLogs] = useState<string[]>([])
  const [hydrated, setHydrated] = useState(false)
  const [focusToken, setFocusToken] = useState(0)
  const [mongoView, setMongoView] = useState<'documents' | 'raw'>('documents')
  const [mongoReload, setMongoReload] = useState(0)

  const [schemaItems, setSchemaItems] = useState<SchemaItem[]>([])
  const [schemaColumns, setSchemaColumns] = useState<Record<string, SchemaColumn[]>>({})
  const panelActive = usePanelActiveRef()
  const [palette, setPalette] = useState(false)
  useEffect(() => {
    try {
      localStorage.setItem('adomnia.database.preferences', JSON.stringify(preferences))
      localStorage.setItem('adomnia.database.bindings', JSON.stringify(bindings))
    } catch { setError('Database preferences could not be saved') }
  }, [preferences, bindings])
  const schemaVersion = useRef(0)
  const [namespaces, setNamespaces] = useState<string[]>([])
  const [schemaDb, setSchemaDb] = useState('')
  const [schemaLoading, setSchemaLoading] = useState(false)
  const [schemaError, setSchemaError] = useState('')
  const [schemaSearch, setSchemaSearch] = useSessionViewState('database.schemaSearch', '')
  const [createObjectOpen, setCreateObjectOpen] = useState(false)
  const [createObjectName, setCreateObjectName] = useState('')
  const [createObjectError, setCreateObjectError] = useState('')
  const [consoleOpen, setConsoleOpen] = useState(false)
  const [consoleTarget, setConsoleTarget] = useState('')
  const [snippetRequest, setSnippetRequest] = useState<SnippetRequest | null>(null)
  const [aiOpen, setAiOpen] = useState(false)
  const aiSettings = useSettingsStore((s) => s.settings.ai)
  const aiAvailable = isAICompanionAvailable(aiSettings)
  const runMongoRef = useRef<(command: Record<string, unknown>, options?: { confirm?: boolean }) => Promise<DbResult>>(() => Promise.reject(new Error('Backend not ready')))

  // Stable until the connections load: a new id on every render makes useDbSchema reset its scope during render, forever (React #301).
  const [placeholderConnection] = useState(blankConnection)
  const active = connections.find((c) => c.id === activeId) ?? connections[0] ?? placeholderConnection
  const activeTab = tabs.find((t) => t.id === activeTabId) ?? tabs[0]
  const environment = environmentOf(active, preferences[active.id])
  // Cassandra's namespace is the keyspace: the connection's default until one is picked.
  const namespace = preferences[active.id]?.schema || (active.driver === 'cassandra' ? active.database.trim() : '') || 'public'
  const unbound = !!activeTab?.connectionId && activeTab.connectionId !== active.id
  const query = activeTab?.query ?? ''
  const isMongo = active.driver === 'mongodb'
  const isRedis = active.driver === 'redis'
  const isElastic = active.driver === 'elasticsearch'
  const renderedQuery = useMemo(() => substituteVars(query, vars), [query, vars])
  // Db2 has no interpreter dialect; the backend still classifies and gates its statements.
  const queryKind: DbKind | null = active.driver === 'db2' ? null : active.driver
  const connected = statuses[active.id]?.state === 'connected'
  const [connectionsCollapsed, setConnectionsCollapsed] = useState(() => {
    try { return localStorage.getItem('adomnia.database.connectionsCollapsed') === '1' } catch { return false }
  })
  const setCollapsed = (next: boolean) => {
    setConnectionsCollapsed(next)
    try { localStorage.setItem('adomnia.database.connectionsCollapsed', next ? '1' : '0') } catch { /* storage unavailable: state stays per-session */ }
  }
  // Once the link is up the form has done its job: give the room to the explorer and the editor.
  const wasConnected = useRef(false)
  useEffect(() => {
    if (connected && !wasConnected.current) setCollapsed(true)
    wasConnected.current = connected
  }, [connected])
  const dbSchema = useDbSchema({
    driver: active.driver, connectionId: active.id, connected, schemaItems, schemaColumns, runMongo: (command) => runMongoRef.current(command),
  })
  const { completionSchema } = dbSchema
  const interpretation = useMemo(
    () => (queryKind && renderedQuery.trim() ? interpret(queryKind, renderedQuery, dbSchema.querySchema) : null),
    [queryKind, renderedQuery, dbSchema.querySchema],
  )
  // The interpreter drives the confirmation; the legacy checks stay as a floor so nothing that asked before stops asking.
  const dangerous = interpretation?.risk === 'destructive'
    || (isRedis ? isDangerousRedis(renderedQuery) : isMongo ? isDangerousMongo(renderedQuery) : isDangerous(renderedQuery))
  // Names only: this is all "Ask AI" ever sends about the database.
  const aiSchema = useMemo<AiSchemaTable[]>(() => {
    if (isRedis) return []
    if (isMongo) return schemaItems.map((t) => ({ name: t.name, columns: (dbSchema.jsonContext?.fields[t.name] ?? []).map((name) => ({ name })) }))
    return schemaItems.map((t) => ({ name: t.name, columns: (schemaColumns[t.name] ?? []).map((c) => ({ name: c.name, type: c.type })) }))
  }, [isMongo, isRedis, schemaItems, schemaColumns, dbSchema.jsonContext])
  const visibleSaved = useMemo(
    () => filterSavedQueries(saved, { family: queryFamily(active.driver), connectionId: active.id }),
    [saved, active.driver, active.id],
  )
  const savedTabIds = useMemo(() => tabs.filter((tab) => {
    const owner = connections.find((connection) => connection.id === (tab.connectionId || active.id))
    return !!owner && saved.some((entry) => entry.query === tab.query
      && entry.family === queryFamily(owner.driver)
      && (entry.connectionId === null || entry.connectionId === owner.id))
  }).map((tab) => tab.id), [tabs, saved, connections, active.id])
  const queryTables = useMemo(
    () => (isMongo || isRedis ? [] : [...new Set(sqlAliases(renderedQuery, completionSchema).values())]),
    [isMongo, isRedis, renderedQuery, completionSchema],
  )

  // A Mongo query that names a collection samples its fields once, so completion and "unknown column" checks have data.
  const namedCollection = isMongo ? /"collection"\s*:\s*"([^"]+)"/.exec(query)?.[1] ?? '' : ''
  useEffect(() => { if (namedCollection) dbSchema.ensureSample(namedCollection) }, [namedCollection, dbSchema.ensureSample])
  const consoleColumns = useMemo(() => {
    if (!consoleTarget) return []
    return isMongo ? (dbSchema.jsonContext?.fields[consoleTarget] ?? []) : (completionSchema[consoleTarget] ?? [])
  }, [consoleTarget, isMongo, dbSchema.jsonContext, completionSchema])
  useEffect(() => { if (isMongo && consoleTarget) dbSchema.ensureSample(consoleTarget) }, [isMongo, consoleTarget, dbSchema.ensureSample])
  useEffect(() => { setConsoleTarget('') }, [active.id])

  // ── auto-dismiss success toast ────────────────────────────────────────────
  useEffect(() => {
    if (!message) return
    const t = setTimeout(() => setMessage(''), 4000)
    return () => clearTimeout(t)
  }, [message])

  // ── load persisted state ──────────────────────────────────────────────────
  useEffect(() => {
    const load = async () => {
      if (secondary) {
        const previous = parseQueryWorkspace(await safeStorageGet(STORAGE_BUCKET, workspaceKey))
        const initial = { ...blankTab('Compare', seed?.query ?? ''), connectionId: seed?.connectionId ?? connections[0]?.id }
        const list = previous?.tabs ?? [initial]
        const selected = list.find(t => t.id === previous?.activeTabId) ?? list[0]
        setTabs(list)
        setActiveId(connections.find(c => c.id === selected.connectionId)?.id ?? connections[0]?.id ?? '')
        setActiveTabId(selected.id)
        setLimit(previous?.limit ?? 200)
        setTimeoutMs(previous?.timeoutMs ?? 30000)
        setMongoView('raw')
        setHydrated(true)
        return
      }
      const [rawConnections, rawHistory, rawFavorites, rawWorkspace, rawSaved] = await Promise.all([
        safeStorageGet(STORAGE_BUCKET, CONNECTIONS_KEY),
        safeStorageGet(STORAGE_BUCKET, HISTORY_KEY),
        safeStorageGet(STORAGE_BUCKET, FAVORITES_KEY),
        safeStorageGet(STORAGE_BUCKET, WORKSPACE_KEY),
        safeStorageGet(STORAGE_BUCKET, SAVED_QUERIES_KEY),
      ])
      let nextConnections = [blankConnection()]
      let connectionsWritable = true
      if (rawConnections) {
        try {
          const loaded = JSON.parse(rawConnections) as Partial<DbConnection>[]
          if (Array.isArray(loaded) && loaded.length) {
            nextConnections = hydrateDatabaseConnections(loaded.map(normalizeConnection))

          }
        } catch {
          connectionsWritable = false
          setError('Saved database credentials could not be migrated. Unlock the Vault/keychain and reopen this panel; existing stored data has been preserved.')
        }
      }
      const pendingRaw = sessionStorage.getItem(DATABASE_PENDING_CONNECTION_KEY)
        ?? localStorage.getItem(DATABASE_PENDING_CONNECTION_KEY)
      if (pendingRaw && connectionsWritable) {
        try {
          const pending = JSON.parse(pendingRaw) as Partial<DbConnection>
          const pendingConn = normalizeConnection({ ...pending, id: crypto.randomUUID() })
          // Aprire due volte lo stesso contesto riusa la connessione già creata invece di duplicarla.
          const existing = nextConnections.find((connection) => connection.name === pendingConn.name && connection.driver === pendingConn.driver)
          nextConnections = existing
            ? [existing, ...nextConnections.filter((connection) => connection.id !== existing.id)]
            : [pendingConn, ...nextConnections]
          setMessage(existing ? `Connection "${existing.name}" selected` : `Connection "${pendingConn.name}" added`)
        } catch {
          setError('Could not import the database connection')
        } finally {
          sessionStorage.removeItem(DATABASE_PENDING_CONNECTION_KEY)
          localStorage.removeItem(DATABASE_PENDING_CONNECTION_KEY)
        }
      }
      if (connectionsWritable) {
        try { nextConnections = await Promise.all(nextConnections.map((c) => sealDatabaseConnection(c))); await StoragePut(STORAGE_BUCKET, CONNECTIONS_KEY, serializeDatabaseConnections(nextConnections)); await safeStoragePut(STORAGE_BUCKET, CONNECTIONS_KEY, serializeDatabaseConnections(nextConnections)) } catch (e) { setError(e instanceof Error ? e.message : 'Could not save credentials') }
      }
      setConnections(nextConnections)
      connectionDrafts.current = nextConnections
      setActiveId(nextConnections[0]?.id ?? '')
      // Saved queries are records now; the old bare-string favorites migrate once and stay in place for a rollback.
      let loadedSaved: SavedQuery[] = []
      try {
        if (rawSaved) loadedSaved = normalizeSavedQueries(JSON.parse(rawSaved))
        else if (rawFavorites) {
          loadedSaved = migrateFavorites(JSON.parse(rawFavorites))
          if (loadedSaved.length) void safeStoragePut(STORAGE_BUCKET, SAVED_QUERIES_KEY, JSON.stringify(loadedSaved))
        }
      } catch { loadedSaved = [] }
      setSaved(loadedSaved)
      // Cronologia come record (DB-3.4.1): stringhe e `{query, ts, label}` vecchie migrate una volta.
      if (rawHistory) {
        try {
          replaceHistory(migrateHistory(JSON.parse(rawHistory), nextConnections[0]?.driver ?? ''))
        } catch { replaceHistory([]) }
      }
      const first = nextConnections[0]
      let restored = false
      if (rawWorkspace) {
        const workspace = parseQueryWorkspace(rawWorkspace)
        if (workspace) {
          const restoredTabs = workspace.tabs.map(t => ({ ...t, connectionId: t.connectionId || first.id }))
          const owner = restoredTabs.find(t => t.id === workspace.activeTabId)?.connectionId
          if (!pendingRaw && owner && nextConnections.some(c => c.id === owner)) setActiveId(owner)
          setTabs(restoredTabs)
          setActiveTabId(workspace.activeTabId)
          if (workspace.limit !== undefined) setLimit(workspace.limit)
          if (workspace.timeoutMs !== undefined) setTimeoutMs(workspace.timeoutMs)
          restored = true
        }
      }
      if (!restored || pendingRaw) {
        const tab = blankTab('Query 1', first.driver === 'mongodb' ? MONGO_DEFAULT_QUERY : first.driver === 'redis' ? REDIS_DEFAULT_QUERY : first.driver === 'elasticsearch' ? ELASTIC_DEFAULT_QUERY : SQL_DEFAULT_QUERY)
        tab.connectionId = first.id
        setTabs(current => restored ? [...current, tab] : [tab])
        setActiveTabId(tab.id)
      }
      // Una query inviata da Code Studio si apre in una nuova scheda, mai al posto del lavoro in corso.
      const handedQuery = takeDatabaseQueryHandoff()
      if (handedQuery) {
        const tab = blankTab('Code Studio', handedQuery)
        tab.connectionId = first.id
        setActiveId(first.id)
        setTabs((current) => [...current, tab])
        setActiveTabId(tab.id)
      }
      setHydrated(true)
    }
    void load()
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  useEffect(() => {
    if (!hydrated) return
    const save = () => {
      pendingWorkspace.current = null
      return safeStoragePut(STORAGE_BUCKET, workspaceKey, JSON.stringify({ tabs, activeTabId, limit, timeoutMs } satisfies QueryWorkspaceState))
    }
    pendingWorkspace.current = save
    const timer = window.setTimeout(save, 200)
    return () => window.clearTimeout(timer)
  }, [activeTabId, hydrated, limit, tabs, timeoutMs])

  useEffect(() => { if (tabs[0]) setActiveTabId((id) => (tabs.some((t) => t.id === id) ? id : tabs[0].id)) }, [tabs])

  // ── persistence helpers ─────────────────────────────────────────────────
  const persistConnections = async (next: DbConnection[]) => {
    connectionDrafts.current = next
    setConnections(next)
    const generation = ++saveGeneration.current
    const save = saveQueue.current.catch(() => undefined).then(async () => {
      const sealed = await Promise.all(next.map((c) => sealDatabaseConnection(c)))
      await StoragePut(STORAGE_BUCKET, CONNECTIONS_KEY, serializeDatabaseConnections(sealed))
      await safeStoragePut(STORAGE_BUCKET, CONNECTIONS_KEY, serializeDatabaseConnections(sealed))
      if (generation === saveGeneration.current) { connectionDrafts.current = sealed; setConnections(sealed) }
    })
    saveQueue.current = save
    try { await save } catch (e) { setError(e instanceof Error ? e.message : 'Could not save database credentials'); throw e }
  }

  const updateActive = (patch: Partial<DbConnection>) => {
    schemaCache.invalidate(active.id)
    if (['driver', 'database', 'host', 'port', 'sqlitePath', 'dsn'].some(field => field in patch)) {
      schemaVersion.current++
      setSchemaLoading(false)
      setSchemaItems([])
      setSchemaColumns({})
      setSchemaDb('')
      setNamespaces([])
      setResult(null)
      setPreferences(current => current[active.id]?.schema
        ? { ...current, [active.id]: { ...current[active.id], schema: undefined } }
        : current)
    }
    void persistConnections(connectionDrafts.current.map((c) => c.id === active.id ? { ...c, ...patch } : c)).catch(() => undefined)
  }

  const setQuery = (q: string) => {
    setTabs((prev) => prev.map((t) => t.id === activeTabId ? { ...t, query: q } : t))
  }

  const setDriver = (driver: SelectableDbDriver) => {
    if (driver === active.driver) return
    // A configured connection is never rewritten into another engine: the type buttons open a new one instead.
    if (!isPristineConnection(active)) { addConnection(driver); return }
    updateActive({ driver, port: DRIVER_META[driver].port, database: driver === 'redis' ? '0' : '', name: defaultConnectionName(driver) })
    setResult(null)
    setError('')
    setSchemaError('')
    setSchemaItems([])
    setSchemaColumns({})
    if (driver === 'elasticsearch') setQuery(ELASTIC_DEFAULT_QUERY)
    else if (driver === 'redis') setQuery(REDIS_DEFAULT_QUERY)
    else if (driver === 'mongodb' && (!query.trim().startsWith('{') || isRedis)) setQuery(MONGO_DEFAULT_QUERY)
    else if (driver !== 'mongodb' && query.trim().startsWith('{')) setQuery(SQL_DEFAULT_QUERY)
  }

  /** Where each connection was left: coming back finds the same tab and its last result, not an empty page. */
  const leftAt = useRef(new Map<string, { tabId: string; result: DbResult | null; resultQuery: string }>())
  const switchContext = (id: string) => {
    if (id === activeId) return
    if (activeTab?.connectionId === activeId) leftAt.current.set(activeId, { tabId: activeTab.id, result, resultQuery })
    schemaVersion.current++
    setSchemaLoading(false)
    setNamespaces([])
    setSchemaSearch('')
    setSchemaDb('')
    setLogs([])
    setActiveId(id)
    setSnippetRequest(null)
    setConsoleTarget('')
    setMessage('')
    if (connections.find((c) => c.id === id)?.autoConnect) { void saveQueue.current.then(() => api('/database/connect', { connectionId: id })).catch((e) => setError(String(e))) }
    setResult(null)
    setError('')
    setSchemaItems([])
    setSchemaColumns({})
    setSchemaError('')
  }

  const selectConnection = (id: string) => {
    if (running) return
    if (id === activeId && !unbound) return
    switchContext(id)
    const left = leftAt.current.get(id)
    const lastTab = tabs.find(t => t.id === left?.tabId && t.connectionId === id)
    if (left && lastTab) {
      setActiveTabId(lastTab.id)
      setResult(left.result)
      setResultQuery(left.resultQuery)
      setResultSetIndex(0)
      return
    }
    const existing = tabs.find(t => t.connectionId === id)
    if (existing) { setActiveTabId(existing.id); return }
    const driver = connectionDrafts.current.find(c => c.id === id)?.driver
    const tab = blankTab(nextQueryName(tabs), driver === 'mongodb' ? MONGO_DEFAULT_QUERY : driver === 'redis' ? REDIS_DEFAULT_QUERY : '')
    tab.connectionId = id
    setTabs(current => [...current, tab])
    setActiveTabId(tab.id)
  }

  /** Picking a database (sidebar, Open Anything) opens its home view: for MongoDB the Explorer, even after a query tab. */
  const openConnection = (id: string) => {
    if (running) return
    setMongoView('documents')
    selectConnection(id)
  }

  const [choosing, setChoosing] = useState(false)
  const [showExplorer, setShowExplorer] = useState(true)
  const workspace = useRef<HTMLDivElement>(null)
  const [size, setSize] = useState({ width: 0, height: 0 })
  useEffect(() => {
    const observer = new ResizeObserver(([entry]) => {
      setSize({ width: entry.contentRect.width, height: entry.contentRect.height })
    })
    if (workspace.current) observer.observe(workspace.current)
    return () => observer.disconnect()
  }, [])
  const documents = !split && isMongo && mongoView === 'documents'
  const explorer = !split && showExplorer && (connectionsCollapsed || size.width >= 1250)
  const addConnection = (driver: SelectableDbDriver) => {
    const conn = { ...blankConnection(), driver, name: defaultConnectionName(driver) + ' ' + (connections.length + 1),
      port: DRIVER_META[driver].port, database: driver === 'redis' ? '0' : '' }
    void persistConnections([...connections, conn])
    switchContext(conn.id)
    const tab = blankTab(DRIVER_META[driver].short, driver === 'mongodb' ? MONGO_DEFAULT_QUERY : driver === 'redis' ? REDIS_DEFAULT_QUERY : driver === 'elasticsearch' ? ELASTIC_DEFAULT_QUERY : SQL_DEFAULT_QUERY)
    tab.connectionId = conn.id
    setTabs(current => [...current, tab])
    setActiveTabId(tab.id)
    setMongoView('documents')
    setCollapsed(false)
    setChoosing(false)
  }

  useEntityHandoff('database', (ref, intent, payload) => {
    if (secondary || !hydrated) return false // never persist before saved connections are loaded
    if (intent === 'connect') {
      const next = upsertConnectionFromRef(connections, ref)
      if (next.created) void persistConnections(next.connections)
      selectConnection(next.id)
      showEntityNotice(next.created
        ? `Connection "${ref.label}" added. Enter the password or load it from the Vault, then connect.`
        : `Switched to the existing connection for ${ref.label}.`)
      return true
    }
    if (intent === 'sql' && typeof payload.sql === 'string') {
      // A statement seen at runtime: opened, never executed, with the way back to its request.
      const known = connectionForDatasource(connections, typeof payload.datasource === 'string' ? payload.datasource : undefined)
      const tab = blankTab(ref.label, payload.sql)
      tab.connectionId = known?.id ?? active.id
      setTabs((current) => [...current, tab])
      setActiveTabId(tab.id)
      const back = payload.back as { label: string; run: () => void } | undefined
      // The capture proxy knows which server the statement went to: reuse the saved connection to it.
      if (known) switchContext(known.id)
      showEntityNotice(known
        ? `Query from ${ref.label} on "${known.name}". Review it, then run it.`
        : `Query from ${ref.label}. Pick the service's connection, then run it.`, back)
      return true
    }
    if (intent === DATABASE_ACTIVITY_INTENT && typeof payload.sql === 'string') {
      const owner = connections.find((c) => c.id === payload.connectionId) ?? active
      // The tab already showing this query is brought back instead of adding a copy.
      const shown = tabs.find((t) => t.query === payload.sql && t.connectionId === owner.id)
      const tab = shown ?? { ...blankTab(ref.label, payload.sql), connectionId: owner.id }
      if (!shown) setTabs((current) => [...current, tab])
      if (owner.id !== active.id) switchContext(owner.id)
      setActiveTabId(tab.id)
      showEntityNotice(`Query of ${ref.label} on "${owner.name}". It was not run again.`)
      return true
    }
    if (intent === 'query') {
      const tab = blankTab(ref.label, `SELECT * FROM ${ref.label} LIMIT 100`)
      tab.connectionId = active.id
      setTabs((current) => [...current, tab])
      setActiveTabId(tab.id)
      if (!active || active.driver === 'sqlite' || active.driver === 'duckdb') showEntityNotice(`Pick the connection that owns table ${ref.label}, then run the query.`)
      return true
    }
    return true
  })

  const deleteConnection = (id: string) => {
    if (running || connections.length <= 1) return
    const next = connections.filter((c) => c.id !== id)
    void persistConnections(next)
    void api('/database/disconnect', { connectionId: id }).catch(() => undefined)
    clearDatabaseConnectionSecrets(id)
    schemaCache.invalidate(id)
    if (activeId === id) openConnection(next[0].id)
    leftAt.current.delete(id)
    setPreferences(current => {
      const updated = { ...current }
      delete updated[id]
      return updated
    })
  }

  // ── tabs ──────────────────────────────────────────────────────────────────
  const addTab = () => {
    if (running) return
    const tab = blankTab(nextQueryName(tabs), '')
    tab.connectionId = active.id
    setTabs((prev) => [...prev, tab])
    setActiveTabId(tab.id)
    setResult(null)
    setError('')
    setLogs([])
    setMessage(`${tab.name} opened`)
    setFocusToken((token) => token + 1)
  }

  // A .sql dropped anywhere in the app opens here as a new query tab (see useFileDrop / globalFileRouter).
  const consumeFileImport = useAppStore((s) => s.consumeFileImport)
  const pendingFileImport = useAppStore((s) => s.pendingFileImport)
  useEffect(() => {
    if (secondary) return
    const routed = consumeFileImport('sql')
    if (routed?.kind !== 'sql') return
    const tab = blankTab(routed.name.replace(/\.sql$/i, '') || nextQueryName(tabs), routed.text)
    tab.connectionId = active.id
    setTabs((prev) => [...prev, tab])
    setActiveTabId(tab.id)
    setResult(null)
    setError('')
    setLogs([])
    setMessage(`${routed.name} imported`)
    setFocusToken((token) => token + 1)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [consumeFileImport, pendingFileImport])

  const selectTab = (id: string) => {
    if (running) return
    if (id === activeTabId) { setMongoView('raw'); return }
    const owner = tabs.find(t => t.id === id)?.connectionId
    if (owner && connections.some(c => c.id === owner)) switchContext(owner)
    setMongoView('raw')
    setActiveTabId(id)
    setResult(null)
    setError('')
    setLogs([])
    setFocusToken((token) => token + 1)
  }

  const closeTabs = async (ids: string[]) => {
    if (running) return
    const closing = new Set(ids)
    const unsaved = tabs.filter((tab) => closing.has(tab.id) && tab.query.trim() && !savedTabIds.includes(tab.id))
    if (ids.length > 1 && unsaved.length > 0 && !await confirm({
      title: 'Close unsaved queries?',
      message: `${unsaved.length} queries have not been saved in Query console. Use Save all queries to keep them before closing.`,
      confirmLabel: 'Close without saving',
      cancelLabel: 'Keep queries open',
      variant: 'danger',
    })) return
    let next = tabs.filter((tab) => !closing.has(tab.id))
    if (!next.length) next = [{ ...blankTab('Query 1', ''), connectionId: active.id }]
    setTabs(next)
    if (closing.has(activeTabId)) {
      const idx = tabs.findIndex((tab) => tab.id === activeTabId)
      const target = next[Math.min(Math.max(0, idx - 1), next.length - 1)]
      if (target.connectionId && connections.some((connection) => connection.id === target.connectionId)) switchContext(target.connectionId)
      setActiveTabId(target.id)
      setResult(null)
      setError('')
      setLogs([])
      setMongoView('raw')
      setFocusToken((token) => token + 1)
    }
  }
  const closeTab = (id: string) => { void closeTabs([id]) }

  // ── backend ───────────────────────────────────────────────────────────────
  const api = async (path: string, body: unknown, signal?: AbortSignal, stream = false) => {
    const url = serverUrl(port, path)
    if (!url) throw new Error('Backend not ready')
    const res = await sidecarFetch(url, { method: 'POST', headers: { 'Content-Type': 'application/json', ...(stream ? { Accept: 'application/x-ndjson' } : {}) }, body: JSON.stringify(body), signal })
    if (stream && res.ok && res.body && res.headers.get('content-type')?.includes('application/x-ndjson')) {
      return readQueryStream(res.body, setResult)
    }
    const text = await res.text()
    if (!res.ok) throw new Error(text.trim() || res.statusText)
    return text ? JSON.parse(text) : {}
  }

  /** Long transfer jobs (export/import) stream NDJSON; the dialogs read the raw response. */
  const postRaw = async (path: string, body: Record<string, unknown>, signal?: AbortSignal) => {
    const url = serverUrl(port, path)
    if (!url) throw new Error('Backend not ready')
    return sidecarFetch(url, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body), signal })
  }
  const postJob = async (path: string, body: Record<string, unknown>, signal?: AbortSignal) =>
    postRaw(path, { ...await queryConnection(active), ...body }, signal)
  const canTransfer = EDITABLE_DRIVERS.has(active.driver)
  const exportResult = () => {
    const columns = result?.columns ?? []
    if (editing.table && editing.browsing) {
      setTransfer({ mode: 'export', source: { schema: editing.table.schema, table: editing.table.table, columns: editing.table.columns.map((c) => c.name) } })
    } else if (resultQuery.trim()) {
      setTransfer({ mode: 'export', source: { query: resultQuery, columns } })
    }
  }

  const queryConnection = async (target: DbConnection) => {
    await saveQueue.current
    const current = connectionDrafts.current.find((c) => c.id === target.id) ?? target
    // Non-secret environment substitutions still work; opaque credentials stay in Go.
    return { connectionId: current.id, variables: vars }
  }

  const connectActive = async (disconnect = false) => {
    setRunning(true); setError('')
    try {
      await saveQueue.current
      const status = await api(disconnect ? '/database/disconnect' : '/database/connect', { connectionId: active.id, variables: vars })
      schemaCache.invalidate(active.id)
      setStatuses((previous) => ({ ...previous, [active.id]: status }))
      if (!disconnect) setMongoReload(n => n + 1)
    } catch (e) { setError(e instanceof Error ? e.message : String(e)) } finally { setRunning(false) }
  }

  useEffect(() => {
    if (secondary || !hydrated || !port) return
    let cancelled = false
    const poll = async () => {
      const updates = await Promise.all(connections.map(async (c) => {
        try { return [c.id, await api('/database/status', { connectionId: c.id })] as const } catch { return null }
      }))
      if (!cancelled) setStatuses(Object.fromEntries(updates.filter((u) => u !== null)))
    }
    void poll()
    const stop = visibleInterval(() => void poll(), 3000, { scope: "database", kind: "live" })
    return () => { cancelled = true; stop() }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [hydrated, port, connections])

  /** How many rows/documents a write would touch, via a read-only count; null when it cannot be told safely. */
  const estimateImpact = async (kind: DbKind, text: string): Promise<number | null> => {
    const rewrite = countRewrite(kind, text)
    if (!rewrite) return null
    try {
      const data = await api('/database/query', { ...await queryConnection(active), query: rewrite, limit: 1, timeoutMs: Math.min(timeoutMs, 8000), explain: false, confirm: false }) as DbResult
      return extractCount(data)
    } catch { return null }
  }

  /** Plain-language reason for the confirmation, with the issues and the estimate when there is one. */
  const confirmationMessage = (interp: QueryInterpretation | null, estimate: number | null, text = ''): string => {
    const unit = isMongo ? 'document' : 'row'
    const lines = [interp?.summary ?? 'This query changes data on the selected connection.']
    if (estimate !== null) lines.push(`It will affect ${estimate.toLocaleString()} ${unit}${estimate === 1 ? '' : 's'}.`)
    else if (interp?.writes && interp.issues.includes('no filter')) lines.push('There is no filter, so every record is affected.')
    const notes = (interp?.issues ?? []).filter((issue) => issue !== 'no filter')
    if (notes.length) lines.push(`Notes: ${notes.join('; ')}.`)
    if (IRREVERSIBLE_RE.test(text)) lines.push('This cannot be undone: there is no rollback for it.')
    if (safeModeOf(active, preferences[active.id])) lines.push(`Safe Mode is on for this ${environment} connection.`)
    lines.push('Continue?')
    return lines.join('\n')
  }

  /** The connection, database and environment an operation is about to touch. */
  const confirmTarget = (database = '') => targetDetails({ ...active, database: substituteVars(active.database, vars), sqlitePath: substituteVars(active.sqlitePath, vars) }, environment, database)

  /** Drops the cached catalog; the pane showing that connection reads it again. */
  const schemaChanged = (...ids: string[]) => {
    ids.forEach((id) => schemaCache.invalidate(id))
    setSchemaToken((token) => token + 1)
  }

  /** Asks before a destructive run; false when the user declines. */
  const confirmRun = async (kind: DbKind | null, text: string, interp: QueryInterpretation | null, estimate = true): Promise<boolean> => {
    const count = estimate && kind ? await estimateImpact(kind, text) : null
    return confirm({
      title: isMongo || isRedis ? 'Confirm write operation' : 'Confirm dangerous query',
      message: confirmationMessage(interp, count, text),
      details: confirmTarget(isMongo ? mongoDatabase(text) : ''),
      confirmLabel: 'Run query',
      variant: 'danger',
    })
  }

  const runQuery = async (explain = false, confirmed = false, analyze = false, override?: string) => {
    if (running || runAbort.current) return
    if (unbound) { setError('Assign this query to a connection before running it.'); return }
    setError('')
    const connectionError = validateConnection(active)
    if (connectionError) { setError(connectionError); return }
    const source = override ?? query
    const text = override === undefined ? renderedQuery : substituteVars(override, vars)
    if (!text.trim()) { setError('Write a query before running it.'); return }
    if (isMongo || isRedis || isElastic) {
      try { JSON.parse(text) } catch { setError(`${DRIVER_META[active.driver].label} queries must be valid JSON.`); return }
    }
    const interp = override === undefined ? interpretation : queryKind ? interpret(queryKind, text, dbSchema.querySchema) : null
    const needsConfirm = override === undefined
      ? dangerous
      : interp?.risk === 'destructive' || (isRedis ? isDangerousRedis(text) : isMongo ? isDangerousMongo(text) : isDangerous(text))
    if (needsConfirm && !confirmed) {
      if (!await confirmRun(queryKind, text, interp)) return
      confirmed = true
    }
    setRunning(true)
    const abort = new AbortController()
    runAbort.current = abort
    setResult(null)
    setLogs([])
    setStarted(Date.now())
    setProgress('')
    try {
      const data = await api('/database/query', { ...await queryConnection(active), query: text, limit, timeoutMs, explain, analyze, confirm: confirmed }, abort.signal, true) as DbResult
      setResult(data)
      setResultQuery(text)
      const item = createHistoryRecord({ query: source, driver: active.driver, connectionId: active.id, name: activeTab?.name })
      const nextHistory = [item, ...latestHistory.current.filter(h => h.query !== source || h.connectionId !== active.id)].slice(0, MAX_HISTORY)
      replaceHistory(nextHistory)
      saveHistory(nextHistory)
      setLogs([
        `[${new Date().toLocaleTimeString()}] ${analyze ? 'EXPLAIN ANALYZE ' : explain ? 'EXPLAIN ' : ''}${data.statementType || 'query'} on ${data.driver}`,
        `→ ${data.columns?.length ? `${data.rows.length} rows` : `${data.rowsAffected} affected`} in ${data.durationMs} ms${data.limited ? ` (auto-limited to ${limit})` : ''}`,
      ])
    } catch (e) {
      const reason = abort.signal.aborted ? 'Query cancelled.' : e instanceof Error ? e.message : String(e)
      // The backend classifies statements too (T-SQL, Elasticsearch, anything the editor missed): ask, then resend.
      if (!confirmed && !abort.signal.aborted && reason.endsWith('requires confirmation') && await confirmRun(queryKind, text, interp, false)) {
        runAbort.current = null
        setRunning(false)
        await runQuery(explain, true, analyze, override)
        return
      }
      setError(reason)
      setLogs([`[${new Date().toLocaleTimeString()}] ${abort.signal.aborted ? 'cancelled' : `error: ${reason}`}`])
    } finally {
      runAbort.current = null
      setRunning(false)
    }
    // After a failure too: a batch may have changed something before it stopped.
    if ((!explain || analyze) && changesSchema(active.driver, text)) schemaChanged(active.id)
  }

  /** Runs part of a SQL script: one statement/selection, or every statement in turn, stopping at the first error. */
  const runScript = async (scope: RunScope, text: string) => {
    if (running || runAbort.current) return
    if (unbound) { setError('Assign this query to a connection before running it.'); return }
    // T-SQL batches (GO), PL/SQL blocks (/) and CQL batches run as one script on one session: the backend splits them.
    if (scope !== 'all' || SCRIPT_DRIVERS.has(active.driver)) { await runQuery(false, false, false, text); return }
    setError('')
    const connectionError = validateConnection(active)
    if (connectionError) { setError(connectionError); return }
    const statements = splitStatements(substituteVars(text, vars))
    if (!statements.length) { setError('Write a query before running it.'); return }
    // Backend-driven confirmation is scoped to one statement; the next statement starts unconfirmed.
    let confirmedStatement = -1
    setRunning(true)
    const abort = new AbortController()
    runAbort.current = abort
    setResult(null)
    setLogs([])
    setStarted(Date.now())
    setProgress('')
    const lines: string[] = []
    try {
      let last: DbResult | null = null
      for (let i = 0; i < statements.length; i += 1) {
        const label = `${i + 1}/${statements.length}`
        setProgress(label)
        const interp = queryKind ? interpret(queryKind, statements[i], dbSchema.querySchema) : null
        let confirmed = confirmedStatement === i
        // Same floor as runQuery, applied to this statement rather than the whole script.
        const needsConfirm = interp?.risk === 'destructive' || isDangerous(statements[i])
        if (!confirmed && needsConfirm) {
          if (!await confirmRun(queryKind, statements[i], interp, false)) break
          confirmed = true
        }
        try {
          last = await api('/database/query', { ...await queryConnection(active), query: statements[i], limit, timeoutMs, explain: false, analyze: false, confirm: confirmed }, abort.signal, true) as DbResult
          confirmedStatement = -1
          setResult(last)
          setResultQuery(statements[i])
          lines.push(`[${label}] ${last.statementType || 'query'}: ${last.columns?.length ? `${last.rows.length} rows` : `${last.rowsAffected} affected`} in ${last.durationMs} ms`)
          setLogs([...lines])
        } catch (e) {
          const reason = abort.signal.aborted ? 'cancelled' : e instanceof Error ? e.message : String(e)
          // Safe Mode or a backend-only check asked: confirm this statement, then retry only it.
          if (!confirmed && !abort.signal.aborted && reason.endsWith('requires confirmation') && await confirmRun(queryKind, statements[i], interp, false)) {
            confirmedStatement = i
            i -= 1
            continue
          }
          lines.push(`[${label}] error: ${reason}`)
          setError(`Statement ${label} failed: ${reason}`)
          break
        }
      }
      if (last) setResult(last)
      setLogs(lines)
    } finally {
      runAbort.current = null
      setRunning(false)
    }
    if (statements.some((statement) => changesSchema(active.driver, statement))) schemaChanged(active.id)
  }

  const editing = useTableEditing({
    driver: active.driver,
    result: resultSetIndex === 0 ? result : null,
    sourceQuery: resultQuery,
    connection: () => queryConnection(active),
    target: confirmTarget(),
    api: (path, body) => api(path, body),
    timeoutMs,
    limit,
    onResult: setResult,
    onRerun: () => void runQuery(false, false, false, resultQuery),
    onMessage: setMessage,
  })

  /** Puts a console template in the editor, or in a new tab when the current one already has content. */
  const insertTemplate = (body: string, newTab: boolean) => {
    if (newTab || query.trim()) {
      const tab = blankTab(nextQueryName(tabs), '')
      tab.connectionId = active.id
      setTabs((prev) => [...prev, tab])
      setActiveTabId(tab.id)
      setResult(null)
      setError('')
      setLogs([])
    }
    setSnippetRequest({ token: Date.now(), body })
  }

  const testConnection = async () => {
    setError('')
    const connectionError = validateConnection(active)
    if (connectionError) { setError(connectionError); return }
    setRunning(true)
    try {
      await saveQueue.current
      const data = await api('/database/test', { id: active.id }) as { driver: string; durationMs: number }
      setMessage(`Test passed: ${data.driver} in ${data.durationMs} ms`)
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
    } finally {
      setRunning(false)
    }
  }

  // A restored pool is already connected. Load its catalog without counting every table.
  useEffect(() => {
    if (connected && hydrated && port && !documents) void refreshSchema(active, namespace, false)
    // Only on context changes and after a DDL. Refresh and the schema selector explicitly request the catalog.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [active.id, connected, hydrated, port, documents, schemaToken])

  /** Reads the catalog. Automatic loads (no counts) reuse the cache; an explicit refresh always goes to the server. */
  const refreshSchema = async (target = active, schema = namespace, includeCounts = true) => {
    const version = ++schemaVersion.current
    setSchemaLoading(false)
    if (includeCounts) schemaCache.invalidate(target.id)
    const cacheKey = schemaCache.key(target.id, schema, vars)
    const databaseName = target.database || ((target.driver === 'sqlite' || target.driver === 'duckdb') ? target.sqlitePath.split(/[\\/]/).pop() || DRIVER_META[target.driver].short : DRIVER_META[target.driver].short)
    const connectionError = validateConnection(target)
    if (connectionError) { setSchemaError(connectionError); setSchemaItems([]); return }
    const introspection = introspectionQuery(target.driver, schema)
    const listNamespaces = namespacesQuery(target.driver)
    if (listNamespaces) {
      void queryConnection(target)
        .then(runtime => api('/database/query', { ...runtime, query: listNamespaces, limit: 1000, timeoutMs }))
        .then(r => { if (version === schemaVersion.current) setNamespaces(extractNames(r as DbResult)) }).catch(() => undefined)
    }
    if (!introspection) { setSchemaItems([]); return }
    const cached = schemaCache.get(cacheKey)
    if (cached) {
      setSchemaError('')
      setSchemaItems(cached.items)
      setSchemaColumns(cached.columns)
      setSchemaDb(databaseName)
      return
    }
    setSchemaLoading(true)
    setSchemaError('')
    try {
      const runtimeConnection = await queryConnection(target)
      const data = await api('/database/query', { ...runtimeConnection, query: introspection, limit: 1000, timeoutMs, explain: false, confirm: false }) as DbResult
      if (schemaVersion.current !== version) return
      const baseItems = extractSchemaItems(data)
      setSchemaItems(baseItems)
      const colQuery = columnsQuery(target.driver, schema)
      // Column names only feed editor completion: a failure here must not hide the table list.
      if (colQuery) {
        api('/database/query', { ...runtimeConnection, query: colQuery, limit: 20000, timeoutMs, explain: false, confirm: false })
          .then(r => {
            const columns = extractColumns(r as DbResult)
            schemaCache.set(cacheKey, target.id, { items: baseItems, columns })
            if (version === schemaVersion.current) setSchemaColumns(columns)
          })
          .catch(() => { if (version === schemaVersion.current) setSchemaColumns({}) })
      } else schemaCache.set(cacheKey, target.id, { items: baseItems, columns: {} })
      setSchemaDb(databaseName)
      if (!includeCounts || target.driver === 'redis') return
      // Only count rows for browsable objects (tables, views, collections).
      const countable = baseItems.filter((item) => !item.kind || item.kind === 'table' || item.kind === 'view')
      const capped = countable.slice(0, 30)
      const counts = await Promise.allSettled(
        capped.map((item) => api('/database/query', { ...runtimeConnection, query: countQuery(target.driver, item.name, schema), limit: 1, timeoutMs, explain: false, confirm: false }) as Promise<DbResult>)
      )
      if (schemaVersion.current !== version) return
      const countMap = new Map(capped.map((item, idx) => {
        const r = counts[idx]
        return [item.name, r && r.status === 'fulfilled' ? extractCount(r.value) : null]
      }))
      setSchemaItems(baseItems.map((item) => ({ ...item, count: countMap.get(item.name) ?? item.count })))
    } catch (e) {
      if (version !== schemaVersion.current) return
      setSchemaItems([])
      setSchemaColumns({})
      setSchemaError(e instanceof Error ? e.message : String(e))
    } finally {
      if (version === schemaVersion.current) setSchemaLoading(false)
    }
  }

  const runMongo = useCallback(async (command: Record<string, unknown>, options?: { confirm?: boolean }) => {
    const url = serverUrl(port, '/database/query')
    if (!url) throw new Error('Backend not ready')
    const res = await sidecarFetch(url, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ ...await queryConnection(active), query: JSON.stringify(command), limit: 1000, timeoutMs, explain: false, confirm: options?.confirm ?? false }),
    })
    const text = await res.text()
    if (!res.ok && !options?.confirm && text.trim().endsWith('requires confirmation') &&
      await confirm({ title: 'Confirm write operation', message: `${text.trim()}.\nContinue?`, details: confirmTarget(typeof command.database === 'string' ? command.database : ''), confirmLabel: 'Run', variant: 'danger' })) {
      return runMongoRef.current(command, { confirm: true })
    }
    if (!res.ok) throw new Error(text.trim() || res.statusText)
    if (changesSchema('mongodb', JSON.stringify(command))) schemaChanged(active.id)
    return JSON.parse(text) as DbResult
  }, [active, environment, port, timeoutMs])
  runMongoRef.current = runMongo

  const backupSQLite = async () => {
    setError('')
    setRunning(true)
    try {
      const endpoint = active.driver === 'duckdb' ? '/database/duckdb/backup' : '/database/sqlite/backup'
      const done = await api(endpoint, { connectionId: active.id }) as { path: string }
      setMessage(`Backup written: ${done.path}`)
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
    } finally {
      setRunning(false)
    }
  }

  const createLocalSQLite = async () => {
    setError('')
    setRunning(true)
    try {
      const isDuck = active.driver === 'duckdb'
      const endpoint = isDuck ? '/database/duckdb/create-local' : '/database/sqlite/create-local'
      const defaultName = isDuck ? 'Local DuckDB' : 'Local SQLite'
      // A typed path (.db/.sqlite/.sqlite3/.duckdb) is created there; otherwise in adOmnia's own folder.
      const created = await api(endpoint, { name: `adomnia-${active.id.slice(0, 8)}`, path: active.sqlitePath.trim() }) as { path: string }
      const nextActive: DbConnection = {
        ...active,
        driver: isDuck ? 'duckdb' : 'sqlite',
        name: active.name.trim() && active.name !== defaultName ? active.name : defaultName,
        port: 0,
        dsn: '',
        sqlitePath: created.path,
      }
      await persistConnections(connections.map((connection) => connection.id === active.id ? nextActive : connection))
      setMessage(`Local database ready: ${created.path}`)
      await refreshSchema(nextActive)
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
    } finally {
      setRunning(false)
    }
  }

  const createSchemaObject = async () => {
    setCreateObjectError('')
    let statement = ''
    try {
      statement = createObjectQuery(active.driver, createObjectName, namespace)
    } catch (e) {
      setCreateObjectError(e instanceof Error ? e.message : String(e))
      return
    }
    const connectionError = validateConnection(active)
    if (connectionError) { setCreateObjectError(connectionError); return }
    if (isRedis) {
      const ok = await confirm({ title: 'Create Redis key', details: confirmTarget(), message: `SET will create or overwrite ${createObjectName} with an empty value. Continue?`, confirmLabel: 'Create key', variant: 'danger' })
      if (!ok) return
    }
    setRunning(true)
    try {
      await api('/database/query', { ...await queryConnection(active), query: statement, limit: 1, timeoutMs, explain: false, confirm: isRedis })
      setCreateObjectOpen(false)
      setCreateObjectName('')
      setMessage(`${isRedis ? 'Key' : active.driver === 'mongodb' ? 'Collection' : 'Table'} created`)
      await refreshSchema(active)
    } catch (e) {
      setCreateObjectError(e instanceof Error ? e.message : String(e))
    } finally {
      setRunning(false)
    }
  }

  const formatQuery = () => {
    if (isMongo || isRedis || isElastic) {
      try { setQuery(formatJsonViewerContent(query)) } catch { /* leave invalid JSON untouched */ }
    } else {
      setQuery(formatSqlLayout(query))
    }
  }

  const persistSaved = (next: SavedQuery[]) => {
    setSaved(next)
    void safeStoragePut(STORAGE_BUCKET, SAVED_QUERIES_KEY, JSON.stringify(next))
  }

  const saveTabs = async (ids: string[]) => {
    let next = saved
    let count = 0
    for (const tab of tabs) {
      if (!ids.includes(tab.id) || !tab.query.trim()) continue
      const owner = connections.find((connection) => connection.id === (tab.connectionId || active.id))
      if (!owner) { setError(`The connection for ${tab.name} is unavailable`); return }
      if (savedTabIds.includes(tab.id)) continue
      next = addSavedQuery(next, createSavedQuery({ query: tab.query, driver: owner.driver, connectionId: owner.id, name: tab.name }))
      count++
    }
    if (!count) { setMessage('No unsaved queries'); return }
    try {
      await safeStoragePut(STORAGE_BUCKET, SAVED_QUERIES_KEY, JSON.stringify(next))
      setSaved(next)
      setMessage(`${count === 1 ? 'Query' : `${count} queries`} saved in Query console → Saved`)
      setError('')
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Could not save queries')
    }
  }
  const saveQuery = () => { void saveTabs([activeTabId]) }
  const saveAllQueries = () => { void saveTabs(tabs.map((tab) => tab.id)) }

  const exportSaved = () => {
    download('adomnia-saved-queries.json', exportSavedQueries(saved), 'application/json')
    setMessage('Saved queries exported (secret-looking values redacted)')
  }

  const importSaved = (text: string) => {
    try {
      const incoming = importSavedQueries(text)
      persistSaved(mergeSavedQueries(saved, incoming))
      setMessage(`${incoming.length} saved ${incoming.length === 1 ? 'query' : 'queries'} imported`)
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
    }
  }

  const clearHistory = () => {
    const remaining = latestHistory.current.filter(h => h.connectionId && h.connectionId !== active.id)
    replaceHistory(remaining)
    saveHistory(remaining)
  }

  const protectConnectionSecrets = async (passphrase: string) => {
    setError('')
    try {
      const protectedConnection = await protectDatabaseConnection(active, passphrase)
      await persistConnections(connections.map((connection) => connection.id === active.id ? protectedConnection : connection))
      setMessage(`${active.name} credentials replaced with encrypted Vault references`)
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
      throw e
    }
  }

  const exportJson = () => {
    if (!result) return
    // toEditable: i valori canonici Mongo ($numberInt, $date…) escono leggibili
    // ma tipizzati, senza perdere $oid e compagni (DB-1.10).
    const rows = result.rows.map((row) => toEditable(row))
    download('database-result.json', JSON.stringify({ columns: result.columns, rows, durationMs: result.durationMs }, null, 2), 'application/json')
  }

  const exportCsv = () => {
    if (!result) return
    const lines = [result.columns.map(csvEscape).join(','), ...result.rows.map((row) => result.columns.map((col) => csvEscape(row[col])).join(','))]
    download('database-result.csv', lines.join('\n'), 'text/csv')
  }

  // ── render ──────────────────────────────────────────────────────────────
  const openObject = (name: string, kind?: SchemaObjectKind) => {
    if (running) return
    const tab = blankTab(name, browseQuery(active.driver, name, namespace, kind))
    tab.connectionId = active.id
    setTabs(current => [...current, tab])
    setActiveTabId(tab.id)
    setMongoView('raw')
    setResult(null)
    setError('')
    setLogs([])
  }
  const cycle = (direction: number) => selectTab(tabs[(tabs.indexOf(activeTab) + tabs.length + direction) % tabs.length].id)
  const actions: Record<DbAction, () => void> = {
    open: () => setPalette(true),
    add: () => { setMongoView('raw'); addTab() },
    refresh: () => { if (documents) setMongoReload(n => n + 1); else void refreshSchema() },
    next: () => cycle(1),
    previous: () => cycle(-1),
    test: () => void testConnection(),
  }
  useEffect(() => {
    const handle = (event: KeyboardEvent) => {
      if (!focused || !panelActive.current || !hydrated || palette || choosing || event.defaultPrevented || event.isComposing || document.querySelector('dialog[open], [role="dialog"][aria-modal="true"]')) return
      const key = chord(event)
      if (!documents && ['Mod+S', 'Mod+Shift+S', 'Mod+W', 'Mod+Shift+W'].includes(key)) {
        event.preventDefault()
        event.stopPropagation()
        if (running || event.repeat) return
        if (key === 'Mod+S') saveQuery()
        else if (key === 'Mod+Shift+S') saveAllQueries()
        else if (key === 'Mod+W') closeTab(activeTabId)
        else void closeTabs(tabs.map((tab) => tab.id))
        return
      }
      const action = (Object.keys(bindings) as DbAction[]).find(id => bindings[id] === key)
      if (!action || !actions[action]) return
      event.preventDefault()
      event.stopPropagation()
      if (!running && !event.repeat) actions[action]()
    }
    window.addEventListener('keydown', handle, true)
    return () => window.removeEventListener('keydown', handle, true)
  })
  const commands: DbChoice[] = palette ? [
    ...visibleSaved.map(savedQuery => ({ label: savedQuery.name || savedQuery.query.slice(0, 60), group: 'Saved query', run: () => {
      const tab = blankTab(savedQuery.name || nextQueryName(tabs), savedQuery.query)
      tab.connectionId = active.id
      setTabs(current => [...current, tab])
      setActiveTabId(tab.id)
      setMongoView('raw')
      setResult(null)
      setLogs([])
      setError('')
    } })),
    ...connections.map(c => ({ label: c.name, group: DRIVER_META[c.driver].short + ' · ' + environmentOf(c, preferences[c.id]), icon: <DbDriverIcon driver={c.driver} size={15} />, run: () => openConnection(c.id) })),
    ...tabs.map(t => ({ label: t.name, group: 'Tab · ' + (connections.find(c => c.id === t.connectionId)?.name ?? 'Unassigned'), run: () => selectTab(t.id) })),
    ...schemaItems.map(item => ({ label: item.name, group: isMongo ? 'Collection' : isRedis ? 'Key' : item.kind ? KIND_LABELS[item.kind] ?? 'Object' : item.view ? 'View' : 'Table', icon: <Table2 size={14} />, run: () => openObject(item.name, item.kind) })),
  ] : []
  const mongoModeSwitch = (
    <div role="tablist" aria-label="MongoDB mode" className="flex rounded-md border border-border-2 p-0.5">
      {([['documents', 'Explorer', <LayoutList key="i" size={12} />], ['raw', 'JSON runner', <Braces key="i" size={12} />]] as const).map(([id, label, icon]) => (
        <button
          key={id}
          type="button"
          role="tab"
          aria-selected={mongoView === id}
          onClick={() => setMongoView(id)}
          title={label} className={cn('flex h-6 items-center gap-1.5 whitespace-nowrap rounded px-2 text-[11px] font-medium', mongoView === id ? 'bg-surface-3 text-text-1' : 'text-text-3 hover:text-text-1')}
        >
          {icon} <span className="hidden @xl:inline">{label}</span>
        </button>
      ))}
    </div>
  )

  return (
    <div className="db-studio" data-focused={focused} onFocusCapture={focus} onMouseDownCapture={focus}>
      {palette && <DbPalette close={() => setPalette(false)} bindings={bindings} change={setBindings} choices={[
        ...(['open', 'add', 'refresh', 'next', 'previous', 'test'] as const).map((action, i) => ({
          label: ['Open Anything', 'New query', 'Refresh objects', 'Next tab', 'Previous tab', 'Test connection'][i], action, group: 'Command', run: actions[action],
        })),
        ...(!split ? [{ label: 'New connection', group: 'Command', run: () => setChoosing(true) },
        { label: 'Edit connection', group: 'Command', run: () => setCollapsed(false) }] : []),
        ...(!split && !detachedPanelOfThisWindow() ? [{ label: 'Open Database Studio in separate window', group: 'Window', run: async () => { await pendingWorkspace.current?.(); openRailItemInWindow('database', 'Database Studio') } }] : []),
        ...(EDITABLE_DRIVERS.has(active.driver) && schemaItems.length ? [{ label: 'Search data in tables…', group: 'Command', run: () => setValueSearch(true) },
          { label: 'Import data (CSV, JSON, SQL)…', group: 'Command', run: () => setTransfer({ mode: 'import', table: editing.table?.table }) },
          { label: 'Sync to another database…', group: 'Command', run: () => setTransfer({ mode: 'sync' }) }] : []),
        { label: 'Backup & restore…', group: 'Command', run: () => setTransfer({ mode: 'backup' }) },
        ...commands,
      ]} />}
      {transfer?.mode === 'backup' && (
        <BackupDialog connection={{ id: active.id, name: active.name, environment }} driver={active.driver} sqlEngine={canTransfer}
          call={(path, body) => api(path, { variables: vars, ...body })} onClose={() => { setTransfer(null); schemaChanged(active.id) }} />
      )}
      {transfer?.mode === 'sync' && (
        <SyncDialog
          source={{ id: active.id, name: active.name, database: databaseLabel(active), environment }}
          targets={connections.filter((c) => c.id !== active.id && c.driver === active.driver).map((c) => ({ id: c.id, name: c.name, database: databaseLabel(c), environment: environmentOf(c, preferences[c.id]) }))}
          tables={schemaItems.filter((item) => !item.view).map((item) => item.name)}
          defaultSchema={active.driver === 'postgres' ? namespace : ''}
          connectionBody={async (id) => queryConnection(connections.find((c) => c.id === id) ?? active)}
          post={postRaw}
          onClose={() => { setTransfer(null); schemaChanged(...connections.map((c) => c.id)) }}
        />
      )}
      {transfer?.mode === 'export' && <ExportDialog source={transfer.source} post={postJob} onClose={() => setTransfer(null)} />}
      {transfer?.mode === 'import' && (
        <ImportDialog
          target={confirmTarget().map((detail) => detail.value).join(' / ')}
          tables={schemaItems.filter((item) => !item.view).map((item) => item.name)}
          initialTable={transfer.table}
          schema={active.driver === 'postgres' ? namespace : undefined}
          post={postJob}
          onClose={() => { setTransfer(null); schemaChanged(active.id) }}
          onImported={() => { if (editing.table) void editing.runBrowse(editing.browse) }}
        />
      )}
      {valueSearch && (
        <ValueSearchDialog
          tables={schemaItems.filter((item) => !item.view).map((item) => item.name)}
          search={async (body, signal) => api('/database/search', { ...await queryConnection(active), schema: active.driver === 'postgres' ? namespace : '', timeoutMs, ...body }, signal)}
          onOpen={(table, columns, term) => {
            setValueSearch(false)
            void editing.openTable({ schema: active.driver === 'postgres' ? namespace : undefined, table }, {
              match: 'or', filters: columns.map((column) => ({ column, op: 'contains' as const, value: term })),
            })
          }}
          onClose={() => setValueSearch(false)}
        />
      )}
      {adminOpen && reports[active.driver] && <Administration key={active.id} connection={active} environment={environment}
        close={() => setAdminOpen(false)}
        execute={async (statement, confirmed) => api('/database/query', {
          ...await queryConnection(active), query: statement, confirm: confirmed, limit: 500, timeoutMs,
        }) as Promise<DbResult>} />}
      <header className="db-bar">
        {reports[active.driver] && <button disabled={running || !hydrated} onClick={() => setAdminOpen(true)}>Administration</button>}
        <button disabled={running || !hydrated} className="db-open-anything" title={'Open Anything · ' + bindings.open} aria-label="Open Anything" onClick={actions.open}><Search size={14} /><span>Open Anything</span></button>
        {!split && <button disabled={running || !hydrated} onClick={() => setChoosing(true)}>+ New</button>}
        {!secondary && <div className="db-layout">
          {([['vertical', 'Split side by side', Columns2], ['horizontal', 'Split top and bottom', Rows2], ['single', 'Single editor', PanelTop]] as const).map(([id, label, Icon]) =>
            <button type="button" title={label} aria-label={label} aria-pressed={layout === id} disabled={!hydrated || (busy && id === 'single')} key={id} onClick={() => change(id, activeTab)}><Icon size={14} /></button>)}
        </div>}
        {!split && !documents && <button aria-pressed={explorer} onClick={() => {
          if (!explorer && size.width < 1250) setCollapsed(true)
          setShowExplorer(!explorer)
        }}>Explorer</button>}
        <EnvironmentBadge name={environment} />
        {active.readOnly && <span className="db-environment" title="Every write on this connection is blocked"><Lock size={12} aria-hidden="true" /> Read-only</span>}
        {safeModeOf(active, preferences[active.id]) && <span className="db-environment" title="Every write on this connection asks for confirmation"><ShieldCheck size={12} aria-hidden="true" /> Safe Mode</span>}
        <div className="db-location" data-live={connected}>
          <DbDriverIcon driver={active.driver} size={16} />
          <span>{DRIVER_META[active.driver].label}　/　{active.name}{active.database && '　/　' + active.database}　/　{documents ? 'Documents' : activeTab?.name}</span>
          <b>{connected ? statuses[active.id].latencyMs + ' ms' : statuses[active.id]?.state ?? 'Offline'}</b>
        </div>
        <button disabled={running || !hydrated || !connections.length} onClick={() => void connectActive(connected)}>{connected ? 'Disconnect' : 'Connect'}</button>
      </header>
      {unbound && <div className="db-unbound" role="alert">Original connection unavailable. <button onClick={() => setTabs(current => current.map(t => t.id === activeTab.id ? { ...t, connectionId: active.id } : t))}>Assign to {active.name}</button></div>}
      {choosing && <DriverPicker create={addConnection} close={() => setChoosing(false)} />}
      <div ref={workspace} className="relative flex min-h-0 flex-1 overflow-hidden bg-surface-0">
      {!split && <ConnectionsSidebar
        preferences={preferences}
        onPreference={(id, patch) => setPreferences(current => ({ ...current, [id]: { ...current[id], ...patch } }))}
        width={Math.min(connectionsPane.size, Math.max(260, size.width * 0.29))}
        collapsed={connectionsCollapsed}
        onToggleCollapsed={() => setCollapsed(!connectionsCollapsed)}
        connections={connections}
        active={active}
        running={running}
        onSelect={openConnection}
        onDelete={deleteConnection}
        onRename={(id, name) => { void persistConnections(connectionDrafts.current.map((connection) => connection.id === id ? { ...connection, name } : connection)) }}
        onUpdate={updateActive}
        onSetDriver={setDriver}
        onTest={testConnection}
        statuses={statuses}
        onConnect={() => void connectActive()}
        onDisconnect={() => void connectActive(true)}
        onVault={protectConnectionSecrets}
        onCreateLocalSQLite={() => void createLocalSQLite()}
        onBackupSQLite={() => void backupSQLite()}
      />}
      {!split && !connectionsCollapsed && <ResizeHandle label="Drag to resize connections" onMouseDown={connectionsPane.startResize} />}

      {!documents && explorer && <>
      <RightRail
        key={active.id}
        connectionName={active.name}
        namespace={namespacesQuery(active.driver) ? namespace : undefined}
        namespaceLabel={active.driver === 'cassandra' ? 'Keyspace' : 'Schema'}
        namespaces={namespaces}
        onNamespace={name => {
          setPreferences(current => ({ ...current, [active.id]: { ...current[active.id], schema: name } }))
          setSchemaItems([])
          setSchemaColumns({})
          void refreshSchema(active, name, false)
        }}
        width={Math.min(rightPane.size, Math.max(210, size.width * 0.23))}
        isMongo={isMongo}
        isRedis={isRedis}
        offline={!connected}
        onConnect={() => void connectActive()}
        schemaItems={schemaItems}
        schemaDb={schemaDb}
        schemaLoading={schemaLoading}
        schemaError={schemaError}
        schemaSearch={schemaSearch}
        schemaColumns={schemaColumns}
        queryTables={queryTables}
        onRefreshSchema={() => void refreshSchema()}
        onSchemaSearch={setSchemaSearch}
        onPickCollection={openObject}
        onCreateObject={() => { setCreateObjectName(''); setCreateObjectError(''); setCreateObjectOpen(true) }}
        onImport={canTransfer ? () => setTransfer({ mode: 'import' }) : undefined}
        onSync={canTransfer ? () => setTransfer({ mode: 'sync' }) : undefined}
        onBackup={() => setTransfer({ mode: 'backup' })}
      />
      <ResizeHandle label="Drag to resize schema explorer" onMouseDown={rightPane.startResize} />
      </>}
      {documents ? (
        <MongoWorkspace key={active.id} connection={active} environment={environment} runMongo={runMongo} reloadToken={mongoReload} modeSwitch={mongoModeSwitch} />
      ) : (<>
      <section className="flex min-h-0 min-w-0 flex-1 flex-col">
        {!split && isMongo && <div className="@container flex h-9 items-center justify-end border-b border-border-1 bg-surface-1 px-3">{mongoModeSwitch}</div>}
        <div className="flex min-h-0 flex-none" style={{ height: Math.min(editorPane.size, Math.max(260, layout === 'horizontal' ? size.height * 0.5 : Math.min(size.height * 0.6, size.height - 200))) }}>
        {consoleOpen && (
          <QueryConsole
            key={active.id}
            driver={active.driver}
            targets={schemaItems.map((item) => item.name)}
            target={consoleTarget}
            onTarget={setConsoleTarget}
            columns={consoleColumns}
            database={isMongo ? active.database : ''}
            recent={history.filter(h => !h.connectionId || h.connectionId === active.id).map(h => h.query)}
            onClearHistory={clearHistory}
            saved={visibleSaved}
            currentQuery={query}
            onSaveCurrent={(name, personal) => {
              if (!query.trim()) return
              persistSaved(addSavedQuery(saved, createSavedQuery({ query, driver: active.driver, connectionId: personal ? null : active.id, name, personal })))
              setMessage(personal ? 'Saved as a personal template' : 'Query saved')
            }}
            onRenameSaved={(id, name) => persistSaved(renameSavedQuery(saved, id, name))}
            onRemoveSaved={(id) => persistSaved(removeSavedQuery(saved, id))}
            onTogglePersonal={(id, personal) => persistSaved(setPersonal(saved, id, personal))}
            onExportSaved={exportSaved}
            onImportSaved={importSaved}
            onInsert={insertTemplate}
            onRun={(text) => void runQuery(false, false, false, text)}
            onPickQuery={value => { insertTemplate(literalBody(value), true); setConsoleOpen(false) }}
            onClose={() => setConsoleOpen(false)}
          />
        )}
        <div key={active.id} className="flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden">
        {aiAvailable && aiOpen && queryKind && (
          <AiQueryAssistant
            driver={queryKind}
            provider={aiSettings.provider}
            currentQuery={query}
            schema={aiSchema}
            onInsert={(text) => { setQuery(text); setFocusToken((token) => token + 1) }}
            onClose={() => setAiOpen(false)}
          />
        )}
        {library === 'Log' && port && <OperationLog port={port} connectionId={active.id} onClose={() => setLibrary(null)} />}
        <QueryEditor
          connectionId={active.id}
          onSelectConnection={selectConnection}
          library={library}
          onLibrary={setLibrary}
          tabs={tabs}
          activeTabId={activeTabId}
          query={query}
          isMongo={isMongo}
          isRedis={isRedis}
          isElastic={isElastic}
          dangerous={dangerous}
          varsCount={Object.keys(vars).length}
          limit={limit}
          timeoutMs={timeoutMs}
          running={running}
          onStop={() => runAbort.current?.abort()}
          focusToken={focusToken}
          schema={completionSchema}
          connectionNames={Object.fromEntries(connections.map(c => [c.id, c.name]))}
          onMoveTab={(from, to) => setTabs(current => moveTab(current, from, to))}
          onSelectTab={selectTab}
          onAddTab={addTab}
          onCloseTab={closeTab}
          onCloseOtherTabs={(id) => { void closeTabs(tabs.filter((tab) => tab.id !== id).map((tab) => tab.id)) }}
          onCloseAllTabs={() => { void closeTabs(tabs.map((tab) => tab.id)) }}
          onSaveAll={saveAllQueries}
          onRenameTab={(id, name) => setTabs((current) => current.map((tab) => tab.id === id ? { ...tab, name } : tab))}
          savedTabIds={savedTabIds}
          onChangeQuery={setQuery}
          onSetLimit={setLimit}
          onSetTimeout={setTimeoutMs}
          onRun={(explain, analyze) => void runQuery(explain, false, analyze)}
          canAnalyze={engines[active.driver]?.capabilities.analyze ?? (active.driver === 'postgres' || active.driver === 'mysql' || active.driver === 'duckdb')}
          onFormat={formatQuery}
          onSave={saveQuery}
          driver={queryKind ?? 'sqlite'}
          interpretation={interpretation}
          jsonContext={dbSchema.jsonContext}
          columnTypes={dbSchema.columnTypes}
          completionContext={{ namespaces, namespace: namespacesQuery(active.driver) ? namespace : undefined, functions: sqlFunctions(active.driver) }}
          snippetRequest={snippetRequest}
          onSnippetApplied={() => setSnippetRequest(null)}
          consoleOpen={consoleOpen}
          onToggleConsole={() => setConsoleOpen((open) => !open)}
          aiAvailable={aiAvailable}
          aiOpen={aiOpen}
          onToggleAi={() => setAiOpen((open) => !open)}
          onRunScript={(scope, text) => void runScript(scope, text)}
        />
        </div>
        </div>
        <ResizeHandle orientation="horizontal" withLine={false} label="Drag to resize editor and results" onMouseDown={editorPane.startResize} />
        <QueryStatus started={started} running={running && !!runAbort.current} result={result} error={error} progress={progress} />
        <ResultSetTabs result={result} index={resultSetIndex} onSelect={setResultSetIndex} />
        <ResultsView
          result={resultSetAt(result, resultSetIndex)}
          isMongo={isMongo}
          error={error}
          logs={logs}
          limit={limit}
          onExportJson={exportJson}
          onExportCsv={exportCsv}
          onRerun={() => void runQuery(false)}
          editing={resultSetIndex === 0 ? editing : undefined}
          onOpenSql={(sql) => insertTemplate(sql, true)}
          onExportFile={canTransfer ? exportResult : undefined}
          onImportFile={canTransfer ? () => setTransfer({ mode: 'import', table: editing.table?.table }) : undefined}
        />
      </section>

      </>)}

      {createObjectOpen && (
        <div role="presentation" className="fixed inset-0 z-[260] grid place-items-center bg-black/55 p-4" onMouseDown={(event) => { if (event.target === event.currentTarget) setCreateObjectOpen(false) }}>
          <div role="dialog" aria-modal="true" aria-labelledby="database-create-title" className="w-full max-w-sm rounded-md border border-border-2 bg-surface-2 shadow-2xl">
            <div className="flex h-11 items-center gap-2 border-b border-border-1 px-3.5">
              <Database size={14} className="text-accent" />
              <h3 id="database-create-title" className="text-[13px] font-semibold text-text-1">Create {isRedis ? 'key' : isMongo ? 'collection' : 'table'}</h3>
              <button onClick={() => setCreateObjectOpen(false)} className="ml-auto grid h-7 w-7 place-items-center rounded text-text-3 hover:bg-surface-3 hover:text-text-1" aria-label="Close create database object dialog"><X size={14} /></button>
            </div>
            <div className="space-y-3 p-3.5">
              <label className="block text-[11px] font-medium text-text-2">
                Name
                <input
                  autoFocus
                  value={createObjectName}
                  onChange={(event) => { setCreateObjectName(event.target.value); setCreateObjectError('') }}
                  onKeyDown={(event) => { if (event.key === 'Enter') void createSchemaObject(); if (event.key === 'Escape') setCreateObjectOpen(false) }}
                  placeholder={isMongo ? 'audit_events' : 'users'}
                  className="mt-1.5 h-8 w-full rounded-md border border-border-2 bg-surface-0 px-2.5 font-mono text-[12px] text-text-1 outline-none focus:border-accent"
                />
              </label>
              <p className="text-[10.5px] leading-4 text-text-4">A minimal {isRedis ? 'string key with an empty value' : isMongo ? 'collection' : 'table with a primary key'} will be created on the active connection.</p>
              {createObjectError && <div className="rounded border border-error/30 bg-error/10 px-2.5 py-2 text-[11px] text-error">{createObjectError}</div>}
            </div>
            <div className="flex justify-end gap-2 border-t border-border-1 px-3.5 py-3">
              <button onClick={() => setCreateObjectOpen(false)} className="h-8 rounded-md border border-border-2 px-3 text-[11.5px] text-text-2 hover:bg-surface-3">Cancel</button>
              <button onClick={() => void createSchemaObject()} disabled={running || !createObjectName.trim()} className="h-8 rounded-md bg-accent px-3 text-[11.5px] font-semibold text-white hover:bg-accent-hover disabled:opacity-40">Create</button>
            </div>
          </div>
        </div>
      )}

      </div>
      {/* success toast */}
      {message && !error && (
        <div className="absolute bottom-4 left-[352px] z-40 flex items-center gap-2 rounded-lg border border-success/30 bg-surface-2 px-3.5 py-2 text-[11.5px] text-success shadow-xl">
          <CheckCircle2 size={14} /> {message}
        </div>
      )}
    </div>
  )
}
