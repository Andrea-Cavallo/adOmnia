import { describe, expect, it } from 'vitest'
import { blankConnection } from './dbShared'
import { targetDetails } from './dbNavigation'
import { changesSchema, createSchemaCache } from './schemaCache'

const users = { items: [{ name: 'users', count: null }], columns: {} }

describe('schema cache', () => {
  it('keeps a catalog per connection, schema and variables until it expires', () => {
    let clock = 0
    const cache = createSchemaCache(100, () => clock)
    const key = cache.key('a', 'public', { db: 'dev' })
    cache.set(key, 'a', users)
    expect(cache.get(cache.key('a', 'public', { db: 'dev' }))).toBe(users)
    expect(cache.get(cache.key('a', 'sales', { db: 'dev' }))).toBeUndefined()
    expect(cache.get(cache.key('a', 'public', { db: 'prod' }))).toBeUndefined()
    expect(cache.get(cache.key('b', 'public', { db: 'dev' }))).toBeUndefined()
    clock = 100
    expect(cache.get(key)).toBeUndefined()
  })

  it('drops one connection only, and ignores a read started before the invalidation', () => {
    const cache = createSchemaCache()
    const inFlight = cache.key('a', '', {})
    cache.set(cache.key('b', '', {}), 'b', users)
    cache.invalidate('a')
    cache.set(inFlight, 'a', users)
    expect(cache.get(cache.key('a', '', {}))).toBeUndefined()
    expect(cache.get(cache.key('b', '', {}))).toBe(users)
  })
})

describe('changesSchema', () => {
  it.each([
    ['postgres', 'CREATE TABLE t (id int)'],
    ['mysql', 'SELECT 1; alter table t add c int'],
    ['oracle', "BEGIN EXECUTE IMMEDIATE 'DROP TABLE t'; END;"],
    ['sqlserver', 'SELECT * INTO copy FROM t'],
    ['sqlserver', "EXEC sp_rename 'a', 'b'"],
    ['mongodb', '{"operation":"dropCollection","collection":"t"}'],
    ['mongodb', '{"operation":"aggregate","pipeline":[{"$out":"t"}]}'],
    ['mongodb', '{"operation":"runCommand","command":{"create":"t"}}'],
    ['elasticsearch', '{"method":"PUT","path":"/logs"}'],
    ['redis', '{"command":"FLUSHDB"}'],
  ])('%s: %s', (driver, text) => expect(changesSchema(driver, text)).toBe(true))

  it.each([
    ['postgres', 'SELECT created_at, dropped FROM t'],
    ['postgres', 'UPDATE t SET a = 1 WHERE id = 2'],
    ['mongodb', '{"operation":"find","collection":"t","filter":{}}'],
    ['elasticsearch', '{"method":"POST","path":"/logs/_search"}'],
    ['redis', '{"command":"GET","args":["a"]}'],
  ])('leaves the catalog alone for %s: %s', (driver, text) => expect(changesSchema(driver, text)).toBe(false))
})

describe('targetDetails', () => {
  const values = (...args: Parameters<typeof targetDetails>) => targetDetails(...args).map((detail) => detail.value)
  it('always names connection, database and environment', () => {
    const connection = { ...blankConnection(), driver: 'postgres' as const, name: 'Orders', database: 'orders', dsn: '' }
    expect(values(connection, 'Production')).toEqual(['Orders', 'orders', 'Production'])
    expect(values(connection, 'Production', 'archive')[1]).toBe('archive')
    expect(values({ ...connection, database: '' }, 'Local')[1]).toBe('Server default')
    expect(values({ ...connection, dsn: 'vault:local:v1:x' }, 'Local')[1]).toBe('From the connection string')
    expect(values({ ...connection, driver: 'sqlite', sqlitePath: 'C:\\data\\app.db' }, 'Local')[1]).toBe('C:\\data\\app.db')
  })
})
