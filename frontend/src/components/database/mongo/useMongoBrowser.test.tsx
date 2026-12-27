// @vitest-environment happy-dom
import { act, useLayoutEffect } from 'react'
import { createRoot } from 'react-dom/client'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { blankConnection, type DbConnection, type DbResult } from '../dbShared'
import { EMPTY_MONGO_QUERY } from './MongoQueryBar'
import { useMongoBrowser, type RunMongo } from './useMongoBrowser'

function result(names: string[] = [], documents?: Record<string, unknown>[]): DbResult {
  return { columns: ['name'], rows: names.map((name) => ({ name })), documents,
    rowsAffected: 0, durationMs: 7, driver: 'mongodb', limited: false, destructive: false, statementType: 'find' }
}
function deferred() {
  let resolve!: (value: DbResult) => void
  const promise = new Promise<DbResult>((done) => { resolve = done })
  return { promise, resolve }
}
let root: ReturnType<typeof createRoot>
let host: HTMLElement
let browser: ReturnType<typeof useMongoBrowser>
const a: DbConnection = { ...blankConnection(), id: 'mongo-a', driver: 'mongodb', database: '' }
const b: DbConnection = { ...a, id: 'mongo-b' }
function Harness({ connection, run, reload = 0 }: { connection: DbConnection; run: RunMongo; reload?: number }) {
  const current = useMongoBrowser(connection, run, reload)
  useLayoutEffect(() => { browser = current })
  return null
}
const render = (connection: DbConnection, run: RunMongo, reload = 0) => act(async () => root.render(<Harness connection={connection} run={run} reload={reload} />))
beforeEach(() => {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  host = document.body.appendChild(document.createElement('div'))
  root = createRoot(host)
})
afterEach(async () => { await act(async () => root.unmount()); host.remove() })

it('ignores a previous connection database list that finishes after the new connection', async () => {
  const slow = deferred()
  const oldRun: RunMongo = (command) => command.operation === 'listDatabases' ? slow.promise : Promise.resolve(result())
  const newRun: RunMongo = async (command) => result(command.operation === 'listDatabases' ? ['beta'] : [])
  await render(a, oldRun)
  await render(b, newRun)
  expect(browser.databases.map((db) => db.name)).toEqual(['beta'])
  await act(async () => slow.resolve(result(['alpha'])))
  expect(browser.databases.map((db) => db.name)).toEqual(['beta'])
  expect(browser.expanded).toEqual(['beta'])
})

it('ignores stale collection lists on servers with the same database name', async () => {
  const slow = deferred()
  const oldRun: RunMongo = async (command) => command.operation === 'listDatabases' ? result(['shared']) : slow.promise
  const newRun: RunMongo = async (command) => result(command.operation === 'listDatabases' ? ['shared'] : command.operation === 'listCollections' ? ['new_collection'] : [])
  await render(a, oldRun)
  await render(b, newRun)
  expect(browser.databases[0].collections?.map((collection) => collection.name)).toEqual(['new_collection'])
  await act(async () => slow.resolve(result(['old_collection'])))
  expect(browser.databases[0].collections?.map((collection) => collection.name)).toEqual(['new_collection'])
})

it('clears rows while switching databases and refuses an older find result', async () => {
  const slow = deferred()
  const run: RunMongo = async (command) => {
    if (command.operation === 'find') {
      if (command.database === 'beta') return slow.promise
      return result([], [{ _id: 'alpha-user' }])
    }
    return result()
  }
  await render(a, run)
  await act(async () => browser.selectCollection('alpha', 'users'))
  expect(browser.docs).toEqual([{ _id: 'alpha-user' }])
  await act(async () => browser.selectCollection('beta', 'users'))
  expect(browser.selected).toEqual({ db: 'beta', collection: 'users' })
  expect(browser.docs).toEqual([])
  expect(browser.total).toBeNull()
  expect(browser.durationMs).toBeNull()
  expect(browser.loading).toBe(true)
  await act(async () => browser.selectCollection('alpha', 'users'))
  await act(async () => slow.resolve(result([], [{ _id: 'beta-user' }])))
  expect(browser.docs).toEqual([{ _id: 'alpha-user' }])
})

it('resets filter, pagination and timing when the connection changes or reconnects', async () => {
  const run: RunMongo = async () => result()
  await render(a, run)
  await act(async () => { browser.setQuery({ ...EMPTY_MONGO_QUERY, filter: '{ status: "late" }' }); browser.goToPage(3) })
  await render(b, run)
  expect(browser.query).toEqual(EMPTY_MONGO_QUERY)
  expect(browser.page).toBe(0)
  await act(async () => { browser.setQuery({ ...EMPTY_MONGO_QUERY, sort: '{ _id: -1 }' }); browser.goToPage(2) })
  await render(b, run, 1)
  expect(browser.query).toEqual(EMPTY_MONGO_QUERY)
  expect(browser.page).toBe(0)
  expect(browser.durationMs).toBeNull()
})
