// Structural changes to one table, as DDL for each dialect (Database Studio §4).
// The statement is opened in the console, never run from here: the console's Safe
// Mode, read-only check and confirmation apply to it like to any typed query.

export type DdlChange =
  | { kind: 'addColumn'; column: string; type: string; nullable: boolean; default?: string }
  | { kind: 'dropColumn'; column: string }
  | { kind: 'renameColumn'; column: string; to: string }
  | { kind: 'alterType'; column: string; type: string; nullable: boolean }
  | { kind: 'setDefault'; column: string; default?: string }
  | { kind: 'setNullable'; column: string; type: string; nullable: boolean }
  | { kind: 'createIndex'; name: string; columns: string[]; unique: boolean }
  | { kind: 'dropIndex'; name: string }
  | { kind: 'addConstraint'; name: string; constraint: 'primary' | 'unique' | 'foreign' | 'check'; columns: string[]; refTable?: string; refColumns?: string[]; check?: string }
  | { kind: 'dropConstraint'; name: string }

export type DdlKind = DdlChange['kind']

export const DDL_LABELS: Record<DdlKind, string> = {
  addColumn: 'Add column',
  dropColumn: 'Drop column',
  renameColumn: 'Rename column',
  alterType: 'Change type',
  setDefault: 'Set or drop default',
  setNullable: 'Allow or forbid NULL',
  createIndex: 'Create index',
  dropIndex: 'Drop index',
  addConstraint: 'Add constraint',
  dropConstraint: 'Drop constraint',
}

/** What each engine cannot do with ALTER TABLE; the dialog disables these with the reason. */
export function ddlUnsupported(driver: string, kind: DdlKind): string {
  if (driver === 'sqlite' && ['alterType', 'setDefault', 'setNullable', 'addConstraint', 'dropConstraint'].includes(kind)) {
    return 'SQLite cannot change a column or a constraint in place: create a new table, copy the rows and rename it.'
  }
  return ''
}

export function quoteIdent(driver: string, name: string): string {
  if (driver === 'mysql') return '`' + name.replace(/`/g, '``') + '`'
  if (driver === 'sqlserver') return '[' + name.replace(/]/g, ']]') + ']'
  return '"' + name.replace(/"/g, '""') + '"'
}

function sqlString(value: string): string {
  return "'" + value.replace(/'/g, "''") + "'"
}

export function ddlFor(driver: string, table: { schema?: string; table: string }, change: DdlChange): string {
  const unsupported = ddlUnsupported(driver, change.kind)
  if (unsupported) throw new Error(unsupported)
  const q = (name: string) => quoteIdent(driver, name)
  const t = (table.schema && driver !== 'sqlite' && driver !== 'mysql' ? q(table.schema) + '.' : '') + q(table.table)
  const alter = `ALTER TABLE ${t}`
  const cols = (names: string[]) => names.map(q).join(', ')
  const nullSpec = (nullable: boolean) => (nullable ? 'NULL' : 'NOT NULL')
  switch (change.kind) {
    case 'addColumn': {
      const def = change.default?.trim() ? ` DEFAULT ${change.default.trim()}` : ''
      const add = driver === 'sqlserver' || driver === 'oracle' ? 'ADD' : 'ADD COLUMN'
      return `${alter} ${add} ${q(change.column)} ${change.type}${def}${change.nullable ? '' : ' NOT NULL'}`
    }
    case 'dropColumn':
      return `${alter} DROP COLUMN ${q(change.column)}`
    case 'renameColumn':
      if (driver === 'sqlserver') {
        const path = [table.schema, table.table, change.column].filter(Boolean).join('.')
        return `EXEC sp_rename ${sqlString(path)}, ${sqlString(change.to)}, 'COLUMN'`
      }
      return `${alter} RENAME COLUMN ${q(change.column)} TO ${q(change.to)}`
    case 'alterType':
      if (driver === 'postgres') return `${alter} ALTER COLUMN ${q(change.column)} TYPE ${change.type}`
      if (driver === 'mysql') return `${alter} MODIFY COLUMN ${q(change.column)} ${change.type} ${nullSpec(change.nullable)}`
      if (driver === 'oracle') return `${alter} MODIFY (${q(change.column)} ${change.type})`
      return `${alter} ALTER COLUMN ${q(change.column)} ${change.type} ${nullSpec(change.nullable)}`
    case 'setDefault': {
      const value = change.default?.trim()
      if (driver === 'oracle') return `${alter} MODIFY (${q(change.column)} DEFAULT ${value || 'NULL'})`
      if (driver === 'sqlserver') {
        if (!value) throw new Error('SQL Server keeps a default in a named constraint: drop it with "Drop constraint" (see sys.default_constraints).')
        return `${alter} ADD CONSTRAINT ${q(`DF_${table.table}_${change.column}`)} DEFAULT ${value} FOR ${q(change.column)}`
      }
      return `${alter} ALTER COLUMN ${q(change.column)} ${value ? `SET DEFAULT ${value}` : 'DROP DEFAULT'}`
    }
    case 'setNullable':
      if (driver === 'postgres') return `${alter} ALTER COLUMN ${q(change.column)} ${change.nullable ? 'DROP' : 'SET'} NOT NULL`
      if (driver === 'oracle') return `${alter} MODIFY (${q(change.column)} ${nullSpec(change.nullable)})`
      if (driver === 'mysql') return `${alter} MODIFY COLUMN ${q(change.column)} ${change.type} ${nullSpec(change.nullable)}`
      return `${alter} ALTER COLUMN ${q(change.column)} ${change.type} ${nullSpec(change.nullable)}`
    case 'createIndex':
      return `CREATE ${change.unique ? 'UNIQUE ' : ''}INDEX ${q(change.name)} ON ${t} (${cols(change.columns)})`
    case 'dropIndex':
      if (driver === 'mysql' || driver === 'sqlserver') return `DROP INDEX ${q(change.name)} ON ${t}`
      return `DROP INDEX ${table.schema && driver === 'postgres' ? q(table.schema) + '.' : ''}${q(change.name)}`
    case 'addConstraint': {
      const body = change.constraint === 'primary' ? `PRIMARY KEY (${cols(change.columns)})`
        : change.constraint === 'unique' ? `UNIQUE (${cols(change.columns)})`
          : change.constraint === 'check' ? `CHECK (${change.check ?? ''})`
            : `FOREIGN KEY (${cols(change.columns)}) REFERENCES ${q(change.refTable ?? '')} (${cols(change.refColumns ?? [])})`
      return `${alter} ADD CONSTRAINT ${q(change.name)} ${body}`
    }
    case 'dropConstraint':
      return `${alter} DROP CONSTRAINT ${q(change.name)}`
  }
}
