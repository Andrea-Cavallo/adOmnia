// Pure helpers for editing table data in the results grid (Database Studio §4).
// The backend owns SQL generation: here we only decide what is editable, validate
// typed values and turn the pending edits into a change set.

/** Engines whose results can be edited through /database/apply and filtered through /database/browse. */
export const EDITABLE_DRIVERS = new Set(['postgres', 'mysql', 'sqlite', 'sqlserver', 'oracle'])

export interface TableColumnInfo {
  name: string
  type: string
  nullable: boolean
  default?: string
  primaryKey?: boolean
}

export interface TableInfo {
  schema?: string
  table: string
  columns: TableColumnInfo[]
  primaryKey: string[]
  editable: boolean
  reason?: string
}

export interface TableSource {
  schema?: string
  table: string
}

export type CellValue = string | number | boolean | null

export interface RowChange {
  op: 'update' | 'insert' | 'delete'
  key?: Record<string, unknown>
  original?: Record<string, unknown>
  values?: Record<string, CellValue>
}

const IDENT = String.raw`(?:"(?:[^"]|"")+"|\x60(?:[^\x60]|\x60\x60)+\x60|\[(?:[^\]]|\]\])+\]|[A-Za-z_][\w$#]*)`
const SOURCE_RE = new RegExp(String.raw`^select\s+(?:top\s+\(?\d+\)?\s+)?[\s\S]+?\s+from\s+(${IDENT})(?:\s*\.\s*(${IDENT}))?(?:\s+(?:as\s+)?[A-Za-z_]\w*)?\s*(?:$|\s(?:where|order\s+by|limit|offset|fetch)\b[\s\S]*$)`, 'i')
const NOT_SINGLE_TABLE = /\b(join|group\s+by|union|intersect|except|minus|having|distinct|with|into)\b|\(\s*select\b/i

function unquote(ident: string): string {
  const q = ident[0]
  if (q === '"') return ident.slice(1, -1).replace(/""/g, '"')
  if (q === '`') return ident.slice(1, -1).replace(/``/g, '`')
  if (q === '[') return ident.slice(1, -1).replace(/\]\]/g, ']')
  return ident
}

/** Strips comments and the trailing semicolon, keeping string literals intact. */
function stripComments(sql: string): string {
  return sql.replace(/--[^\n]*|\/\*[\s\S]*?\*\//g, ' ').trim().replace(/;\s*$/, '').trim()
}

/**
 * The table a console query reads, when its rows map 1:1 onto that table's rows:
 * a plain SELECT on one table, no joins, grouping, set operations or subqueries.
 * Oracle stores unquoted names in upper case, so they are folded the same way.
 */
export function editableSource(driver: string, sql: string): TableSource | null {
  if (!EDITABLE_DRIVERS.has(driver)) return null
  const text = stripComments(sql)
  if (!text || text.includes(';') || NOT_SINGLE_TABLE.test(text.replace(/'(?:[^']|'')*'/g, "''"))) return null
  const m = SOURCE_RE.exec(text)
  if (!m) return null
  const fold = (ident: string) => {
    const name = unquote(ident)
    return driver === 'oracle' && ident === name ? name.toUpperCase() : name
  }
  if (m[2]) return { schema: fold(m[1]), table: fold(m[2]) }
  return { table: fold(m[1]) }
}

/** Why a result cannot be edited, or '' when it can. */
export function editBlocker(info: TableInfo | null, columns: string[]): string {
  if (!info) return ''
  if (!info.editable) return info.reason || 'This table cannot be edited.'
  const missing = info.primaryKey.filter((key) => !columns.includes(key))
  if (missing.length) return `Add the primary key (${missing.join(', ')}) to the selected columns to edit these rows.`
  return ''
}

const INTEGER_RE = /\b(int|integer|bigint|smallint|tinyint|mediumint|serial|bigserial|smallserial)\b/i
const DECIMAL_RE = /\b(numeric|decimal|number|float|double|real|money)\b/i
const BOOLEAN_RE = /\b(bool|boolean|bit)\b/i

/** A typed check before the value reaches the server; '' when the value looks valid. */
export function validateCell(column: TableColumnInfo, value: CellValue): string {
  if (value === null) return column.nullable ? '' : `${column.name} cannot be NULL`
  const text = String(value).trim()
  if (INTEGER_RE.test(column.type) && !/^[-+]?\d+$/.test(text)) return `${column.name} expects an integer`
  if (DECIMAL_RE.test(column.type) && !INTEGER_RE.test(column.type) && (text === '' || !Number.isFinite(Number(text)))) return `${column.name} expects a number`
  if (BOOLEAN_RE.test(column.type) && !/^(true|false|t|f|1|0|yes|no)$/i.test(text)) return `${column.name} expects true or false`
  if (/json/i.test(column.type)) {
    try { JSON.parse(text) } catch { return `${column.name} expects valid JSON` }
  }
  return ''
}

export interface PendingEdits {
  /** Loaded row → new values of the changed columns. */
  updates: Map<Record<string, unknown>, Record<string, CellValue>>
  deletes: Set<Record<string, unknown>>
  /** New rows, in the order they were added. */
  inserts: Record<string, CellValue>[]
}

export const emptyEdits = (): PendingEdits => ({ updates: new Map(), deletes: new Set(), inserts: [] })

export function pendingCount(edits: PendingEdits): number {
  let n = edits.deletes.size + edits.inserts.length
  for (const [row] of edits.updates) if (!edits.deletes.has(row)) n += 1
  return n
}

/** Turns the pending edits into the change set the backend applies in one transaction. */
export function buildChanges(info: TableInfo, edits: PendingEdits): RowChange[] {
  const keyOf = (row: Record<string, unknown>) => Object.fromEntries(info.primaryKey.map((k) => [k, row[k]]))
  const changes: RowChange[] = []
  for (const row of edits.deletes) changes.push({ op: 'delete', key: keyOf(row) })
  for (const [row, values] of edits.updates) {
    if (edits.deletes.has(row) || !Object.keys(values).length) continue
    const original = Object.fromEntries(Object.keys(values).map((c) => [c, row[c] ?? null]))
    changes.push({ op: 'update', key: keyOf(row), original, values })
  }
  for (const values of edits.inserts) changes.push({ op: 'insert', values })
  return changes
}

/** Every validation problem of the pending edits, keyed "rowIndex:column" for inserts and loaded rows alike. */
export function validateEdits(info: TableInfo, edits: PendingEdits): string[] {
  const issues: string[] = []
  const check = (values: Record<string, CellValue>, where: string) => {
    for (const [name, value] of Object.entries(values)) {
      const column = info.columns.find((c) => c.name === name)
      const problem = column ? validateCell(column, value) : `${name} is not a column of ${info.table}`
      if (problem) issues.push(`${where}: ${problem}`)
    }
  }
  for (const [row, values] of edits.updates) if (!edits.deletes.has(row)) check(values, `Row ${info.primaryKey.map((k) => String(row[k])).join('/')}`)
  edits.inserts.forEach((values, i) => {
    check(values, `New row ${i + 1}`)
    for (const column of info.columns) {
      if (!column.nullable && column.default == null && !(column.name in values) && !column.primaryKey) issues.push(`New row ${i + 1}: ${column.name} is required`)
    }
  })
  return issues
}

/** Reads what the user typed back into a value: the grid keeps text, NULL is explicit. */
export function cellText(value: unknown): string {
  if (value === null || value === undefined) return ''
  if (typeof value === 'object') return JSON.stringify(value)
  return String(value)
}
