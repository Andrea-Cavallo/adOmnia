import { describe, expect, it } from 'vitest'
import { browseQuery, countQuery, isPristineConnection, extractColumns, introspectionQuery, namespacesQuery, quoteIdent, upsertConnectionFromRef, type DbResult } from './dbShared'
import type { EntityRef } from '@/lib/entities/types'
import {
  blankConnection,
  createObjectQuery,
  csvEscape,
  nextQueryName,
  normalizeConnection,
  parseQueryWorkspace,
  validateConnection,
  type QueryTab,
} from './dbShared'

describe('csvEscape', () => {
  it('writes objects and arrays as JSON instead of [object Object]', () => {
    expect(csvEscape({ street: 'Via Roma' })).toBe('"{""street"":""Via Roma""}"')
    expect(csvEscape([1, 2])).toBe('"[1,2]"')
    expect(csvEscape('plain')).toBe('plain')
    expect(csvEscape(7)).toBe('7')
    expect(csvEscape(null)).toBe('')
  })

  it('neutralizes spreadsheet formulas without changing numeric cells', () => {
    expect(csvEscape('=1+1')).toBe("'=1+1")
    expect(csvEscape('+cmd')).toBe("'+cmd")
    expect(csvEscape('-2+3')).toBe("'-2+3")
    expect(csvEscape('@SUM(A1:A2)')).toBe("'@SUM(A1:A2)")
    expect(csvEscape(' \t=1+1')).toBe("' \t=1+1")
    expect(csvEscape('\r=1+1')).toBe("\"'\r=1+1\"")
    expect(csvEscape(-7)).toBe('-7')
    expect(csvEscape(7)).toBe('7')
  })

  it('quotes carriage returns as well as commas and line feeds', () => {
    expect(csvEscape('left\rright')).toBe('"left\rright"')
  })
})

describe('Database Studio model helpers', () => {
  it('repairs the legacy Local SQLite label when the saved driver is different', () => {
    const connection = normalizeConnection({ ...blankConnection(), driver: 'postgres', name: 'Local SQLite', port: 5432 })
    expect(connection.name).toBe('PostgreSQL Connection')
    expect(connection.driver).toBe('postgres')
  })

  it('creates a new query name without reusing a closed tab number', () => {
    const tabs = [
      { id: 'a', name: 'Query 1', query: '' },
      { id: 'b', name: 'Query 4', query: '' },
    ] satisfies QueryTab[]
    expect(nextQueryName(tabs)).toBe('Query 5')
  })

  it('validates incomplete connections before contacting the backend', () => {
    expect(validateConnection(blankConnection())).toContain('SQLite')
    expect(validateConnection({ ...blankConnection(), sqlitePath: 'C:\\data\\app.db' })).toBeNull()
    expect(validateConnection({ ...blankConnection(), driver: 'postgres', port: 5432, database: '' })).toContain('Database name')
  })

  it('builds safe minimal create statements for SQL and MongoDB', () => {
    expect(createObjectQuery('sqlite', 'audit_events')).toContain('CREATE TABLE "audit_events"')
    expect(JSON.parse(createObjectQuery('mongodb', 'audit_events'))).toEqual({ operation: 'createCollection', collection: 'audit_events' })
    expect(() => createObjectQuery('sqlite', 'bad name')).toThrow(/letters, numbers and underscores/)
  })

  it('restores query tabs and rejects corrupt workspace data', () => {
    const workspace = parseQueryWorkspace(JSON.stringify({
      tabs: [{ id: 'one', name: 'Query 1', query: 'SELECT 1' }, { id: 'two', name: 'Query 2', query: 'SELECT 2' }],
      activeTabId: 'two',
      limit: 9000,
      timeoutMs: 20,
    }))
    expect(workspace).toMatchObject({ activeTabId: 'two', limit: 5000, timeoutMs: 1000 })
    expect(workspace?.tabs).toHaveLength(2)
    expect(parseQueryWorkspace('{broken')).toBeNull()
  })
})

describe('upsertConnectionFromRef', () => {
  const ref: EntityRef = {
    kind: 'datasource', id: 'datasource:postgres@localhost:5432/payments', label: 'postgres@localhost:5432/payments',
    attrs: { type: 'postgres', host: 'localhost', port: '5432', user: 'app', database: 'payments' },
  }

  it('creates a connection without password and keeps existing ones', () => {
    const existing = [{ ...blankConnection(), name: 'Local SQLite' }]
    const { connections, id, created } = upsertConnectionFromRef(existing, ref)
    expect(created).toBe(true)
    expect(connections).toHaveLength(2)
    expect(connections[0]).toBe(existing[0])
    expect(connections[1]).toMatchObject({ id, driver: 'postgres', host: '127.0.0.1', port: 5432, user: 'app', database: 'payments', password: '' })
  })

  it('reuses a matching connection instead of duplicating it', () => {
    const first = upsertConnectionFromRef([], ref)
    const second = upsertConnectionFromRef(first.connections, ref)
    expect(second.created).toBe(false)
    expect(second.id).toBe(first.id)
    expect(second.connections).toBe(first.connections)
  })
})

describe('quoteIdent', () => {
  it('doubles the quote instead of dropping it', () => {
    expect(quoteIdent('postgres', 'a"b')).toBe('"a""b"')
    expect(quoteIdent('mysql', 'a`b')).toBe('`a``b`')
    expect(countQuery('sqlite', 'weird"name')).toBe('SELECT COUNT(*) AS n FROM "weird""name"')
  })
})

describe('SQL Server and Elasticsearch queries', () => {
  it('brackets schema-qualified T-SQL names and pages with TOP', () => {
    expect(quoteIdent('sqlserver', 'dbo.Or]ders')).toBe('[dbo].[Or]]ders]')
    expect(browseQuery('sqlserver', 'sales.Orders')).toBe('SELECT TOP 100 * FROM [sales].[Orders]')
    expect(countQuery('sqlserver', 'dbo.T')).toBe('SELECT COUNT_BIG(*) AS n FROM [dbo].[T]')
  })
  it('builds Elasticsearch REST commands with an encoded index', () => {
    expect(JSON.parse(countQuery('elasticsearch', 'logs 2026'))).toEqual({ method: 'GET', path: '/logs%202026/_count' })
    expect(JSON.parse(browseQuery('elasticsearch', 'logs')).body.size).toBe(100)
  })
})

describe('Oracle and Cassandra helpers', () => {
  it('builds Oracle browse, count and create statements without LIMIT', () => {
    expect(browseQuery('oracle', 'ORDERS')).toBe('SELECT * FROM "ORDERS" FETCH FIRST 100 ROWS ONLY')
    expect(countQuery('oracle', 'ORDERS')).toBe('SELECT COUNT(*) AS n FROM "ORDERS"')
    expect(createObjectQuery('oracle', 'items')).toContain('GENERATED BY DEFAULT AS IDENTITY')
    expect(validateConnection({ ...blankConnection(), driver: 'oracle', host: 'db', port: 1521, database: '', options: 'sid=ORCL' })).toBeNull()
    expect(validateConnection({ ...blankConnection(), driver: 'oracle', host: 'db', port: 1521, database: '' })).toMatch(/Service name/)
  })

  it('names Cassandra tables through the selected keyspace and marks key columns', () => {
    expect(introspectionQuery('cassandra')).toBe('')
    expect(introspectionQuery('cassandra', "shop'x")).toBe("SELECT table_name AS name, 'TABLE' AS object_type, null AS parent_name FROM system_schema.tables WHERE keyspace_name = 'shop''x'")
    expect(browseQuery('cassandra', 'orders', 'shop')).toBe('SELECT * FROM "shop"."orders" LIMIT 100')
    expect(namespacesQuery('cassandra')).toContain('system_schema.keyspaces')
    const columns = extractColumns({ columns: [], rows: [{ table_name: 'orders', column_name: 'customer', data_type: 'text', kind: 'partition_key' }, { table_name: 'orders', column_name: 'note', data_type: 'text', kind: 'regular' }] } as unknown as DbResult)
    expect(columns.orders).toEqual([{ name: 'customer', type: 'text · partition key' }, { name: 'note', type: 'text' }])
  })
})

describe('isPristineConnection', () => {
  it('treats a fresh connection as pristine, a configured one as saved work', () => {
    const fresh = { ...blankConnection(), driver: 'mongodb' as const, name: 'MongoDB Connection 2', port: 27017 }
    expect(isPristineConnection(blankConnection())).toBe(true)
    expect(isPristineConnection(fresh)).toBe(true)
    expect(isPristineConnection({ ...fresh, host: 'mongo.internal' })).toBe(false)
    expect(isPristineConnection({ ...fresh, database: 'orders' })).toBe(false)
    expect(isPristineConnection({ ...fresh, name: 'Orders Mongo' })).toBe(false)
    expect(isPristineConnection({ ...fresh, user: 'app' })).toBe(false)
    expect(isPristineConnection({ ...fresh, dsn: 'mongodb://x' })).toBe(false)
  })
})
