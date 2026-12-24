import type { ReactNode } from 'react'
import cassandraLogo from './logos/cassandra.png'
import elasticsearchLogo from './logos/elasticsearch.svg'
import oracleLogo from './logos/oracle.png'
import sqlServerLogo from './logos/sqlserver.png'
import { Database } from 'lucide-react'
import { BrandIcon } from '@/components/ui/BrandIcon'
import type { BrandIconSlug } from '@/lib/brandIcons.generated'
import { cn } from '@/lib/utils'
import type { EntityRef } from '@/lib/entities/types'

// ── types ──────────────────────────────────────────────────────────────────
export type DbDriver = 'sqlite' | 'postgres' | 'mysql' | 'sqlserver' | 'oracle' | 'cassandra' | 'db2' | 'mongodb' | 'redis' | 'elasticsearch'
export type SelectableDbDriver = Exclude<DbDriver, 'db2'>

export interface DbConnection {
  id: string
  name: string
  driver: DbDriver
  dsn: string
  host: string
  port: number
  database: string
  collection: string
  user: string
  password: string
  sslMode: string
  sqlitePath: string
  /** Refuse every write in the backend; SQLite also opens with mode=ro + query_only. */
  readOnly?: boolean
  /** Local, Development, Test, Staging or Production; empty = guessed from name and host. */
  environment?: string
  /** Ask before every write; undefined = on for Production. */
  safeMode?: boolean
  /** PEM files: CA bundle, client certificate and key (mutual TLS). */
  tlsCaFile?: string
  tlsCertFile?: string
  tlsKeyFile?: string
  ssh?: DbSshTunnel
  savedInVault?: boolean
  credentialWarning?: string
  autoConnect?: boolean
  extraProtected?: boolean
  idleTimeoutMinutes?: number
  /** Pool size (1-32, default 4) and connect/ping timeout (1000-60000 ms, default 5000). */
  maxOpenConns?: number
  connectTimeoutMs?: number
  /** MongoDB: extra URI options (authSource=admin&tls=true) and SRV lookup. Oracle: sid=ORCL. Cassandra: datacenter=dc1&consistency=LOCAL_QUORUM. */
  options?: string
  srv?: boolean
}

/** SSH tunnel to the database host. Host may be an alias of ~/.ssh/config. Password and passphrase are sealed. */
export interface DbSshTunnel {
  enabled?: boolean
  host?: string
  port?: number
  user?: string
  password?: string
  keyFile?: string
  passphrase?: string
  /** SHA256:… fingerprint, when the server is not in ~/.ssh/known_hosts. */
  hostKey?: string
}

/** One line of the backend operation log (no secrets). */
export interface DbAuditEntry {
  time: string
  source: string
  driver: string
  environment: string
  statement: string
  write: boolean
  irreversible?: boolean
  confirmed?: boolean
  outcome: 'ok' | 'refused' | 'needs-confirmation' | 'cancelled' | 'error'
  error?: string
  rowsAffected?: number
  rows?: number
  durationMs: number
}

export interface DbResult {
  columns: string[]
  rows: Record<string, unknown>[]
  rowsAffected: number
  durationMs: number
  driver: string
  limited: boolean
  destructive: boolean
  statementType: string
  warning?: string
  /** Set when the rows are an execution plan (EXPLAIN / EXPLAIN ANALYZE). */
  explain?: 'plan' | 'analyze'
  /** Ordered canonical Extended JSON documents (Mongo commands sent with canonical: true). */
  documents?: Record<string, unknown>[]
  /** SQL only: native type, nullability and precision per column; binary values arrive as `\x…` hex. */
  columnTypes?: DbColumnType[]
  /** The sets after the first, when a batch or procedure returns several (SQL Server, Oracle). */
  resultSets?: { columns: string[]; rows: Record<string, unknown>[]; limited: boolean; columnTypes?: DbColumnType[] }[]
}

export interface DbColumnType {
  name: string
  type?: string
  nullable?: boolean
  precision?: number
  scale?: number
  binary?: boolean
}

export interface QueryTab {
  connectionId?: string
  id: string
  name: string
  query: string
}

export interface QueryWorkspaceState {
  tabs: QueryTab[]
  activeTabId: string
  limit?: number
  timeoutMs?: number
}

export interface HistoryItem {
  /** Record della cronologia (DB-3.4.1), non più una stringa nuda. */
  id: string
  /** Nome leggibile: la tab di provenienza, altrimenti la query appiattita su una riga. */
  name: string
  /** Categoria dedotta dall'interprete, per filtrare come nei preferiti. */
  category: 'search' | 'insert' | 'update' | 'delete' | 'aggregate' | 'schema'
  driver: string
  /** Valgono per tutte le connessioni dello stesso driver. */
  connectionId: string | null
  query: string
  ts: number
}

export interface SchemaItem {
  view?: boolean
  name: string
  count: number | null
}

export interface SchemaColumn {
  name: string
  type: string
}

// ── storage keys ───────────────────────────────────────────────────────────
export const STORAGE_BUCKET = 'database'
export const CONNECTIONS_KEY = 'connections'
export const HISTORY_KEY = 'history'
export const FAVORITES_KEY = 'favorites'
export const WORKSPACE_KEY = 'query-workspace-v1'

// ── driver metadata ────────────────────────────────────────────────────────
// icon: Simple Icons slug (scripts/generate-brand-icons.mjs); Db2 has none, so it falls back to a generic glyph.
// logo: official brand artwork bundled in ./logos, for brands Simple Icons does not ship.
export const DRIVER_META: Record<DbDriver, { label: string; short: string; port: number; accent: string; icon?: BrandIconSlug; logo?: string }> = {
  sqlite:   { label: 'SQLite',     short: 'SQLite',     port: 0,     accent: '#3FB950', icon: 'sqlite' },
  postgres: { label: 'PostgreSQL', short: 'PostgreSQL', port: 5432,  accent: '#38BDF8', icon: 'postgresql' },
  mysql:    { label: 'MySQL',      short: 'MySQL',      port: 3306,  accent: '#E3B341', icon: 'mysql' },
  sqlserver: { label: 'SQL Server', short: 'SQL Server', port: 1433, accent: '#CC2927', logo: sqlServerLogo },
  elasticsearch: { label: 'Elasticsearch', short: 'Elastic', port: 9200, accent: '#00BFB3', logo: elasticsearchLogo },
  oracle:   { label: 'Oracle Database', short: 'Oracle', port: 1521, accent: '#F80000', logo: oracleLogo },
  cassandra: { label: 'Apache Cassandra', short: 'Cassandra', port: 9042, accent: '#1287B1', logo: cassandraLogo },
  db2:      { label: 'IBM Db2',    short: 'Db2',        port: 50000, accent: '#8B3DFF' },
  mongodb:  { label: 'MongoDB',    short: 'MongoDB',    port: 27017, accent: '#3FB950', icon: 'mongodb' },
  redis:    { label: 'Redis',      short: 'Redis',      port: 6379,  accent: '#FF4438', icon: 'redis' },
}

/** Logo of a database driver, or a generic database glyph when it has no brand icon. */
export function DbDriverIcon({ driver, size = 15, mono = false }: { driver: DbDriver; size?: number; mono?: boolean }) {
  const meta = DRIVER_META[driver]
  if (meta.icon) return <BrandIcon slug={meta.icon} size={size} mono={mono} />
  if (meta.logo) return <img src={meta.logo} alt="" width={size} height={size} draggable={false} className="flex-none object-contain" style={mono ? { filter: 'grayscale(1)' } : undefined} />
  return <Database size={size} style={mono ? undefined : { color: meta.accent }} />
}
export const SELECTABLE_DRIVERS: SelectableDbDriver[] = ['sqlite', 'postgres', 'mysql', 'sqlserver', 'oracle', 'mongodb', 'redis', 'elasticsearch', 'cassandra']
/** Drivers whose backend splits and runs the whole script on one session (T-SQL GO batches, PL/SQL blocks, CQL batches). */
export const SCRIPT_DRIVERS: ReadonlySet<DbDriver> = new Set<DbDriver>(['sqlserver', 'oracle', 'cassandra'])
/** Drivers whose console speaks JSON commands instead of SQL. */
export const JSON_DRIVERS: ReadonlySet<DbDriver> = new Set<DbDriver>(['mongodb', 'redis', 'elasticsearch'])
export const ELASTIC_DEFAULT_QUERY = JSON.stringify({ method: 'GET', path: '/_cat/indices?format=json' }, null, 2)
export const REDIS_DEFAULT_QUERY = JSON.stringify({ command: 'PING', args: [] }, null, 2)

export const MONGO_DEFAULT_QUERY = `{
  "operation": "find",
  "collection": "users",
  "filter": {},
  "sort": { "_id": -1 },
  "limit": 100
}`

export const SQL_DEFAULT_QUERY = 'SELECT 1 AS ok'

export const blankConnection = (): DbConnection => ({
  id: crypto.randomUUID(),
  name: 'Local SQLite',
  driver: 'sqlite',
  dsn: '',
  host: '127.0.0.1',
  port: 0,
  database: '',
  collection: '',
  user: '',
  password: '',
  sslMode: 'disable',
  sqlitePath: '',
  savedInVault: false,
})

export const blankTab = (name = 'Query 1', query = SQL_DEFAULT_QUERY): QueryTab => ({
  id: crypto.randomUUID(),
  name,
  query,
})

export function defaultConnectionName(driver: DbDriver): string {
  return driver === 'sqlite' ? 'Local SQLite' : `${DRIVER_META[driver].short} Connection`
}

/** True while a connection still has only its defaults: switching its type cannot lose anything the user saved. */
export function isPristineConnection(c: DbConnection): boolean {
  const automaticName = c.name === 'Local SQLite' || c.name.replace(/ \d+$/, '') === defaultConnectionName(c.driver)
  const localHost = ['', '127.0.0.1', 'localhost'].includes(c.host)
  return automaticName && localHost && (c.database === '' || c.database === '0')
    && !c.dsn && !c.user && !c.password && !c.sqlitePath && !c.collection && !c.options
    && !c.ssh?.enabled && !c.tlsCaFile && !c.tlsCertFile && !c.tlsKeyFile && !c.savedInVault
}

export function normalizeConnection(value: Partial<DbConnection>): DbConnection {
  const fallback = blankConnection()
  const driver = value.driver && DRIVER_META[value.driver] ? value.driver : fallback.driver
  const currentName = typeof value.name === 'string' ? value.name.trim() : ''
  const mismatchedLegacyName = currentName === 'Local SQLite' && driver !== 'sqlite'
  return {
    ...fallback,
    ...value,
    id: typeof value.id === 'string' && value.id ? value.id : fallback.id,
    driver,
    name: !currentName || mismatchedLegacyName ? defaultConnectionName(driver) : currentName,
    port: Number.isFinite(value.port) ? Number(value.port) : DRIVER_META[driver].port,
  }
}

export function validateConnection(connection: DbConnection): string | null {
  if (connection.driver === 'sqlite') {
    if (!connection.sqlitePath.trim() && !connection.dsn.trim()) return 'Choose or create a local SQLite database first.'
    return null
  }
  if (connection.dsn.trim()) return null
  if (!connection.host.trim()) return 'Host is required.'
  if (!(connection.driver === 'mongodb' && connection.srv) && (!Number.isInteger(connection.port) || connection.port <= 0 || connection.port > 65535)) return 'Port must be between 1 and 65535.'
  if ((connection.driver === 'postgres' || connection.driver === 'mysql') && !connection.database.trim()) return 'Database name is required.'
  if (connection.driver === 'oracle' && !connection.database.trim() && !/(^|&)sid=/i.test(connection.options ?? '')) return 'Service name (or sid=… in Options) is required.'
  if (connection.driver === 'redis' && connection.database.trim() && !/^\d+$/.test(connection.database.trim())) return 'Redis database index must be a non-negative integer.'
  return null
}

export function nextQueryName(tabs: QueryTab[]): string {
  const max = tabs.reduce((current, tab) => {
    const match = tab.name.match(/^Query\s+(\d+)$/i)
    return match ? Math.max(current, Number(match[1])) : current
  }, 0)
  return `Query ${max + 1}`
}

export function parseQueryWorkspace(raw: string): QueryWorkspaceState | null {
  try {
    const parsed = JSON.parse(raw) as Partial<QueryWorkspaceState>
    if (!Array.isArray(parsed.tabs)) return null
    const tabs = parsed.tabs.filter((tab) => tab && typeof tab.id === 'string' && typeof tab.name === 'string' && typeof tab.query === 'string')
    if (!tabs.length) return null
    return {
      tabs,
      activeTabId: tabs.some((tab) => tab.id === parsed.activeTabId) ? parsed.activeTabId! : tabs[0].id,
      ...(Number.isFinite(parsed.limit) ? { limit: Math.max(1, Math.min(5000, Number(parsed.limit))) } : {}),
      ...(Number.isFinite(parsed.timeoutMs) ? { timeoutMs: Math.max(1000, Number(parsed.timeoutMs)) } : {}),
    }
  } catch {
    return null
  }
}

export function isValidDbObjectName(name: string): boolean {
  return /^[A-Za-z_][A-Za-z0-9_]*$/.test(name.trim())
}

export function createObjectQuery(driver: DbDriver, rawName: string, schema?: string): string {
  const name = rawName.trim()
  if (driver === 'redis') {
    if (!name) throw new Error('Enter a Redis key name.')
    return JSON.stringify({ command: 'SET', args: [name, ''] }, null, 2)
  }
  if (!isValidDbObjectName(name)) throw new Error('Use letters, numbers and underscores; the name cannot start with a number.')
  if (driver === 'mongodb') return JSON.stringify({ operation: 'createCollection', collection: name }, null, 2)
  if (driver === 'mysql') return `CREATE TABLE \`${name}\` (\n  id BIGINT AUTO_INCREMENT PRIMARY KEY\n)`
  if (driver === 'oracle') return `CREATE TABLE "${name}" (\n  id NUMBER GENERATED BY DEFAULT AS IDENTITY PRIMARY KEY\n)`
  if (driver === 'cassandra') return `CREATE TABLE ${keyspacePrefix(schema)}"${name}" (\n  id uuid PRIMARY KEY\n)`
  if (driver === 'postgres') return `CREATE TABLE ${schema ? quoteIdent(driver, schema) + '.' : ''}"${name}" (\n  id BIGSERIAL PRIMARY KEY\n)`
  return `CREATE TABLE "${name}" (\n  id INTEGER PRIMARY KEY AUTOINCREMENT\n)`
}

// ── query analysis ─────────────────────────────────────────────────────────
export function substituteVars(input: string, vars: Record<string, string>) {
  return input.replace(/\{\{\s*([\w.-]+)\s*\}\}/g, (_, key) => vars[key] ?? `{{${key}}}`)
}

export function isDangerous(query: string) {
  const upper = query.trim().toUpperCase()
  return upper.startsWith('DROP ') || upper.startsWith('TRUNCATE ') || (upper.startsWith('DELETE ') && !upper.includes(' WHERE ')) || (upper.startsWith('UPDATE ') && !upper.includes(' WHERE '))
}

export function isDangerousMongo(query: string) {
  try {
    const parsed = JSON.parse(query) as { operation?: string }
    const op = parsed.operation?.toLowerCase()
    return op === 'updatemany' || op === 'deletemany' || op === 'deleteone' || op === 'updateone' || op === 'insertone' || op === 'insertmany' || op === 'dropcollection' || op === 'dropdatabase'
  } catch {
    return false
  }
}

export function isDangerousRedis(query: string): boolean {
  try {
    const parsed = JSON.parse(query) as { command?: string; operation?: string }
    if (parsed.operation === 'scan' || parsed.operation === 'inspect') return false
    return !new Set('PING GET MGET EXISTS TYPE TTL PTTL STRLEN GETRANGE HGET HMGET HGETALL HLEN HEXISTS HKEYS HVALS HSCAN LRANGE LLEN LINDEX SMEMBERS SCARD SISMEMBER SSCAN ZRANGE ZREVRANGE ZCARD ZSCORE ZCOUNT ZSCAN XRANGE XREVRANGE XLEN DBSIZE INFO SCAN'.split(' ')).has((parsed.command ?? '').trim().toUpperCase())
  } catch { return false }
}

export function jsonValidity(query: string): { ok: boolean; message: string } {
  try {
    JSON.parse(query)
    return { ok: true, message: 'JSON is valid' }
  } catch (e) {
    return { ok: false, message: e instanceof Error ? e.message.replace(/^JSON\.parse: /, '') : 'Invalid JSON' }
  }
}

export function caretPosition(value: string, caret: number): { line: number; col: number } {
  const upto = value.slice(0, caret)
  const lines = upto.split('\n')
  return { line: lines.length, col: lines[lines.length - 1].length + 1 }
}

// ── introspection ──────────────────────────────────────────────────────────
export function introspectionQuery(driver: DbDriver, schema = 'public'): string {
  switch (driver) {
    case 'redis':    return JSON.stringify({ operation: 'scan', pattern: '*' })
    case 'mongodb':  return JSON.stringify({ operation: 'listCollections' })
    case 'sqlite':   return "SELECT name, type AS object_type FROM sqlite_master WHERE type IN ('table','view') AND name NOT LIKE 'sqlite_%' ORDER BY name"
    case 'postgres': return `SELECT table_name AS name, table_type AS object_type FROM information_schema.tables WHERE table_schema=E'${schema.replace(/\\/g, '\\\\').replace(/'/g, "''")}' ORDER BY table_name`
    case 'mysql':    return "SELECT table_name AS name, table_type AS object_type FROM information_schema.tables WHERE table_schema=DATABASE() ORDER BY table_name"
    case 'sqlserver': return "SELECT TABLE_SCHEMA + '.' + TABLE_NAME AS name, TABLE_TYPE AS object_type FROM INFORMATION_SCHEMA.TABLES ORDER BY TABLE_SCHEMA, TABLE_NAME"
    case 'elasticsearch': return JSON.stringify({ method: 'GET', path: '/_cat/indices?format=json&h=index&s=index' })
    // Current schema; sequences, packages, procedures and triggers are listed with SELECT … FROM user_objects in the console.
    case 'oracle':   return "SELECT object_name AS name, object_type FROM user_objects WHERE object_type IN ('TABLE','VIEW','SYNONYM') ORDER BY object_name"
    case 'cassandra': return schema === 'public' ? '' : `SELECT table_name AS name FROM system_schema.tables WHERE keyspace_name = ${cqlString(schema)}`
    default:         return ''
  }
}

/** Lists the namespaces the schema selector offers: PostgreSQL schemas, Cassandra keyspaces. */
export function namespacesQuery(driver: DbDriver): string {
  if (driver === 'postgres') return "SELECT schema_name AS name FROM information_schema.schemata WHERE schema_name NOT IN ('pg_catalog', 'information_schema') ORDER BY schema_name"
  if (driver === 'cassandra') return 'SELECT keyspace_name AS name FROM system_schema.keyspaces'
  return ''
}

/** One query listing every table column, for schema-aware completion. Empty for Mongo. */
export function columnsQuery(driver: DbDriver, schema = 'public'): string {
  switch (driver) {
    case 'sqlite':   return "SELECT m.name AS table_name, p.name AS column_name, p.type AS data_type FROM sqlite_master m JOIN pragma_table_info(m.name) p WHERE m.type='table' AND m.name NOT LIKE 'sqlite_%' ORDER BY m.name, p.cid"
    case 'postgres': return `SELECT table_name, column_name, data_type FROM information_schema.columns WHERE table_schema=E'${schema.replace(/\\/g, '\\\\').replace(/'/g, "''")}' ORDER BY table_name, ordinal_position`
    case 'mysql':    return "SELECT table_name AS table_name, column_name AS column_name, column_type AS data_type FROM information_schema.columns WHERE table_schema=DATABASE() ORDER BY table_name, ordinal_position"
    case 'sqlserver': return "SELECT TABLE_SCHEMA + '.' + TABLE_NAME AS table_name, COLUMN_NAME AS column_name, DATA_TYPE AS data_type FROM INFORMATION_SCHEMA.COLUMNS ORDER BY TABLE_SCHEMA, TABLE_NAME, ORDINAL_POSITION"
    case 'oracle':   return 'SELECT table_name, column_name, data_type FROM user_tab_columns ORDER BY table_name, column_id'
    case 'cassandra': return schema === 'public' ? '' : `SELECT table_name, column_name, type AS data_type, kind FROM system_schema.columns WHERE keyspace_name = ${cqlString(schema)}`
    default:         return ''
  }
}

export function extractColumns(result: DbResult): Record<string, SchemaColumn[]> {
  const out: Record<string, SchemaColumn[]> = {}
  for (const row of result?.rows ?? []) {
    const table = String(row.table_name ?? row.TABLE_NAME ?? '')
    const name = String(row.column_name ?? row.COLUMN_NAME ?? '')
    const kind = String(row.kind ?? '') // Cassandra: partition_key | clustering | regular | static
    const type = String(row.data_type ?? row.DATA_TYPE ?? '') + (kind && kind !== 'regular' ? ` · ${kind.replace('_', ' ')}` : '')
    if (table && name) out[table] = [...(out[table] ?? []), { name, type }]
  }
  return out
}

/** Quotes a table name by doubling the quote character, so `a"b` still names `a"b`. */
export function quoteIdent(driver: DbDriver, name: string): string {
  if (driver === 'sqlserver') {
    // Introspection lists schema.table: bracket each part, doubling a closing bracket.
    const dot = name.indexOf('.')
    const parts = dot > 0 ? [name.slice(0, dot), name.slice(dot + 1)] : [name]
    return parts.map((part) => `[${part.split(']').join(']]')}]`).join('.')
  }
  const q = driver === 'mysql' ? '`' : '"'
  return q + name.split(q).join(q + q) + q
}

function cqlString(value: string): string {
  return `'${value.split("'").join("''")}'`
}

/** Cassandra tables are named through the keyspace picked in the schema selector. */
function keyspacePrefix(keyspace?: string): string {
  return keyspace && keyspace !== 'public' ? `"${keyspace.split('"').join('""')}".` : ''
}

export function countQuery(driver: DbDriver, name: string, schema?: string): string {
  if (driver === 'redis') return JSON.stringify({ command: 'EXISTS', args: [name] })
  if (driver === 'mongodb') return JSON.stringify({ operation: 'count', collection: name, filter: {} })
  if (driver === 'elasticsearch') return JSON.stringify({ method: 'GET', path: `/${encodeURIComponent(name)}/_count` })
  if (driver === 'sqlserver') return `SELECT COUNT_BIG(*) AS n FROM ${quoteIdent(driver, name)}`
  if (driver === 'cassandra') return `SELECT COUNT(*) AS n FROM ${keyspacePrefix(schema)}${quoteIdent(driver, name)}`
  return `SELECT COUNT(*) AS n FROM ${driver === 'postgres' && schema ? quoteIdent(driver, schema) + '.' : ''}${quoteIdent(driver, name)}`
}

export function browseQuery(driver: DbDriver, name: string, schema?: string): string {
  if (driver === 'redis') return JSON.stringify({ operation: 'inspect', key: name }, null, 2)
  if (driver === 'elasticsearch') {
    return JSON.stringify({ method: 'POST', path: `/${encodeURIComponent(name)}/_search`, body: { query: { match_all: {} }, size: 100, seq_no_primary_term: true } }, null, 2)
  }
  if (driver === 'sqlserver') return `SELECT TOP 100 * FROM ${quoteIdent(driver, name)}`
  if (driver === 'oracle') return `SELECT * FROM ${quoteIdent(driver, name)} FETCH FIRST 100 ROWS ONLY`
  if (driver === 'cassandra') return `SELECT * FROM ${keyspacePrefix(schema)}${quoteIdent(driver, name)} LIMIT 100`
  if (driver === 'mongodb') {
    return JSON.stringify({ operation: 'find', collection: name, filter: {}, sort: { _id: -1 }, limit: 100 }, null, 2)
  }
  return `SELECT * FROM ${driver === 'postgres' && schema ? quoteIdent(driver, schema) + '.' : ''}${quoteIdent(driver, name)} LIMIT 100`
}

export function extractNames(result: DbResult): string[] {
  if (!result?.rows?.length) return []
  const cols = result.columns || []
  const key = cols.find((c) => /^name$/i.test(c)) ?? cols.find((c) => /(table_name|collection)/i.test(c)) ?? cols[0]
  if (!key) return []
  return result.rows.map((r) => String(r[key] ?? '')).filter(Boolean)
}

export function extractCount(result: DbResult): number | null {
  const cell = result?.rows?.[0]
  if (!cell) return null
  const first = Object.values(cell)[0]
  const n = Number(first)
  return Number.isFinite(n) ? n : null
}

// ── export ─────────────────────────────────────────────────────────────────
export function download(filename: string, content: string, type: string) {
  const blob = new Blob([content], { type })
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = filename
  a.click()
  URL.revokeObjectURL(url)
}

export function csvEscape(value: unknown) {
  // Oggetti e array escono come JSON: `String(value)` dava `[object Object]` (DB-1.10).
  const text = value == null ? '' : typeof value === 'object' ? JSON.stringify(value) : String(value)
  // Spreadsheet applications evaluate string cells beginning with formula markers.
  const formula = typeof value === 'string' && /^(?:\s*[=+\-@]|[\t\r\n])/.test(text)
  const safe = formula ? `'${text}` : text
  return /[",\r\n]/.test(safe) ? `"${safe.replace(/"/g, '""')}"` : safe
}

// ── time ───────────────────────────────────────────────────────────────────
export function relativeTime(ts: number): string {
  if (!ts) return 'earlier'
  const diff = Date.now() - ts
  if (diff < 60_000) return 'Just now'
  if (diff < 3_600_000) return `${Math.floor(diff / 60_000)}m ago`
  if (diff < 86_400_000) return `${Math.floor(diff / 3_600_000)}h ago`
  return `${Math.floor(diff / 86_400_000)}d ago`
}

// ── value / column typing ──────────────────────────────────────────────────
export function detectCellType(value: unknown): 'null' | 'num' | 'bool' | 'date' | 'text' {
  if (value == null) return 'null'
  if (typeof value === 'boolean') return 'bool'
  if (typeof value === 'number') return 'num'
  const s = String(value)
  if (/^\d{4}-\d{2}-\d{2}/.test(s)) return 'date'
  if (!Number.isNaN(Number(s)) && s.trim() !== '') return 'num'
  return 'text'
}

export function inferColumnKind(col: string, rows: Record<string, unknown>[]): string {
  if (col === '_id') return 'ObjectId'
  const sample = rows.find((r) => r[col] != null)?.[col]
  if (sample === undefined) return /(_id$|^id$)/i.test(col) ? 'ObjectId' : 'String'
  if (typeof sample === 'boolean') return 'Boolean'
  if (typeof sample === 'number') return 'Number'
  const s = String(sample)
  if (/^\d{4}-\d{2}-\d{2}[T ]/.test(s)) return 'Date'
  if (/^[0-9a-f]{24}$/i.test(s)) return 'ObjectId'
  if (/^-?\d+(\.\d+)?$/.test(s)) return 'Number'
  return 'String'
}

export function CellValue({ value }: { value: unknown }) {
  const type = detectCellType(value)
  if (type === 'null') return <span className="italic text-text-3">null</span>
  if (type === 'bool') {
    const b = value === true || value === 'true'
    return (
      <span className={cn(
        'inline-flex items-center rounded px-1.5 py-px font-mono text-[10.5px] font-medium',
        b ? 'bg-success/12 text-success' : 'bg-surface-3 text-text-3'
      )}>
        {b ? 'true' : 'false'}
      </span>
    )
  }
  const s = String(value)
  if (type === 'date') return <span className="text-info">{s}</span>
  if (type === 'num') return <span className="tabular-nums" style={{ color: SYNTAX.number }}>{s}</span>
  return <span className="text-text-2">{s}</span>
}

// ── syntax highlight ───────────────────────────────────────────────────────
const SQL_KEYWORDS = new Set([
  'SELECT', 'FROM', 'WHERE', 'JOIN', 'LEFT', 'RIGHT', 'INNER', 'OUTER', 'ON', 'GROUP', 'BY', 'ORDER', 'LIMIT',
  'INSERT', 'INTO', 'VALUES', 'UPDATE', 'SET', 'DELETE', 'CREATE', 'ALTER', 'DROP', 'TABLE', 'INDEX',
  'AND', 'OR', 'NOT', 'NULL', 'IS', 'AS', 'DISTINCT', 'COUNT', 'SUM', 'AVG', 'MIN', 'MAX', 'HAVING', 'RETURNING',
  'TRUE', 'FALSE', 'ASC', 'DESC', 'CASE', 'WHEN', 'THEN', 'ELSE', 'END', 'WITH', 'UNION', 'ALL', 'EXISTS', 'LIKE',
])

/** Mixed with the text color, so every token stays readable on light and dark themes. */
const SYNTAX = {
  plain: 'var(--color-text-1)',
  comment: 'var(--color-text-3)',
  keyword: 'color-mix(in srgb, var(--color-info) 60%, var(--color-text-1))',
  key: 'color-mix(in srgb, var(--color-info) 60%, var(--color-text-1))',
  string: 'color-mix(in srgb, var(--color-success) 60%, var(--color-text-1))',
  number: 'color-mix(in srgb, var(--color-warning) 60%, var(--color-text-1))',
} as const

export function highlightedSql(query: string): ReactNode[] {
  let offset = 0
  return query.split(/(\s+|--.*|\/\*[\s\S]*?\*\/|'(?:''|[^'])*'|"(?:\\"|[^"])*"|\b\d+(?:\.\d+)?\b|[(),;=*<>+-])/gm).map((token) => {
    const at = offset
    offset += token.length
    if (!token) return null
    const upper = token.toUpperCase()
    if (/^--|^\/\*/.test(token)) return <span key={at} style={{ color: SYNTAX.comment }}>{token}</span>
    if (/^'.*'$|^".*"$/.test(token)) return <span key={at} style={{ color: SYNTAX.string }}>{token}</span>
    if (/^\d/.test(token)) return <span key={at} style={{ color: SYNTAX.number }}>{token}</span>
    if (SQL_KEYWORDS.has(upper)) return <span key={at} style={{ color: SYNTAX.keyword, fontWeight: 600 }}>{token}</span>
    if (/^[(),;=*<>+-]$/.test(token)) return <span key={at} style={{ color: SYNTAX.comment }}>{token}</span>
    return <span key={at} style={{ color: SYNTAX.plain }}>{token}</span>
  })
}

export function highlightedJson(query: string): ReactNode {
  let offset = 0
  return query.split(/("(?:\\"|[^"])*"\s*:|"(?:\\"|[^"])*"|\btrue\b|\bfalse\b|\bnull\b|-?\d+(?:\.\d+)?)/g).map((token) => {
    const at = offset
    offset += token.length
    if (!token) return null
    if (/^".*"\s*:$/.test(token)) return <span key={at} style={{ color: SYNTAX.key }}>{token}</span>
    if (/^"/.test(token)) return <span key={at} style={{ color: SYNTAX.string }}>{token}</span>
    if (/^(true|false|null)$/.test(token)) return <span key={at} style={{ color: SYNTAX.keyword, fontWeight: 600 }}>{token}</span>
    if (/^-?\d/.test(token)) return <span key={at} style={{ color: SYNTAX.number }}>{token}</span>
    return <span key={at} style={{ color: SYNTAX.plain }}>{token}</span>
  })
}

/** Reuse a connection to the same server/database, or append a new one (no password). */
export function upsertConnectionFromRef(connections: DbConnection[], ref: EntityRef): { connections: DbConnection[]; id: string; created: boolean } {
  const driver = ref.attrs.type as DbDriver
  const host = ref.attrs.host === 'localhost' ? '127.0.0.1' : (ref.attrs.host ?? '127.0.0.1')
  const port = Number(ref.attrs.port) || 0
  const database = ref.attrs.database ?? ''
  const match = connections.find((c) => c.driver === driver && c.port === port && c.database === database && (c.host === host || c.host === ref.attrs.host))
  if (match) return { connections, id: match.id, created: false }
  const conn: DbConnection = { ...blankConnection(), name: ref.label, driver, host, port, database, user: ref.attrs.user ?? '', password: '' }
  return { connections: [...connections, conn], id: conn.id, created: true }
}
