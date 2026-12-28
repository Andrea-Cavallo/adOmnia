// @vitest-environment happy-dom
import { act, type ReactNode } from 'react'
import { createRoot } from 'react-dom/client'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import type { QueryTab } from './dbShared'
import { WORKSPACE_KEY } from './dbShared'
import { SAVED_QUERIES_KEY } from './savedQueries'
import { useConfirmStore } from '@/lib/confirmDialog'

const h = vi.hoisted(() => ({
  queries: [] as { connectionId: string; query: string; confirm?: boolean }[],
  store: {} as Record<string, string>,
  editor: {} as { onRunScript: (scope: string, text: string) => void; onSelectConnection: (id: string) => void; running: boolean; tabs: QueryTab[]; activeTabId: string; savedTabIds: string[];
    onAddTab: () => void; onCloseTab: (id: string) => void; onCloseAllTabs: () => void;
    onCloseOtherTabs: (id: string) => void; onSaveAll: () => void; onSave: () => void;
    onChangeQuery: (query: string) => void; onRenameTab: (id: string, name: string) => void },
}))

vi.mock('./QueryEditor', () => ({ QueryEditor: (props: typeof h.editor) => { h.editor = props; return null } }))
vi.mock('./mongo/MongoWorkspace', () => ({ MongoWorkspace: ({ connection: target, modeSwitch }: { connection: { id: string }; modeSwitch: ReactNode }) => (
  <div data-mongo-explorer={target.id}>{modeSwitch}</div>
) }))
vi.mock('./dbSecrets', async (original) => ({ ...await original<object>(), sealDatabaseConnection: async (c: unknown) => c }))
vi.mock('@/wailsjs/go/main/App', async (original) => ({ ...await original<object>(), StoragePut: async () => undefined }))
vi.mock('@/lib/wailsStorage', () => ({
  safeStorageGet: async (_: string, key: string) => h.store[key] ?? '',
  safeStoragePut: async (_: string, key: string, value: string) => { h.store[key] = value },
}))
vi.mock('@/lib/useServerPort', () => ({
  useServerPort: () => 1,
  serverUrl: (_: number, path: string) => path,
  sidecarFetch: async (path: string, init?: { body: string }) => {
    if (path === '/database/engines') return Response.json([])
    if (path !== '/database/query') return Response.json({ state: 'connected', latencyMs: 1 })
    const body = JSON.parse(init!.body) as { connectionId: string; query: string; confirm?: boolean }
    h.queries.push(body)
    if (/^UPDATE/i.test(body.query) && !body.confirm) {
      return new Response('Safe Mode: changing data on this connection requires confirmation', { status: 400 })
    }
    return Response.json({ columns: ['name'], rows: [{ name: 'users' }], rowsAffected: 0, durationMs: 1, driver: 'sqlite', statementType: 'X' })
  },
}))

const connection = (id: string, extra = {}) => ({ id, name: id, driver: 'sqlite', sqlitePath: `C:/${id}.db`, ...extra })
const catalogReads = (id: string) => h.queries.filter((q) => q.connectionId === id && /FROM sqlite_(master|schema)/i.test(q.query) && !/pragma_table/i.test(q.query)).length
const settle = () => act(async () => { await new Promise((resolve) => setTimeout(resolve, 30)) })
const acceptConfirmation = async () => {
  const dialog = useConfirmStore.getState()
  expect(dialog.open).toBe(true)
  await act(async () => dialog.settle(true))
  await settle()
}

let root: ReturnType<typeof createRoot>
let host: HTMLElement

beforeEach(async () => {
  vi.stubGlobal('fetch', async () => Response.json(null)) // the Wails runtime has no host here
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  h.queries.length = 0
  h.store = { connections: JSON.stringify([connection('one', { readOnly: true, safeMode: true }), connection('two')]) }
  const { DatabasePanel } = await import('./DatabasePanel')
  host = document.body.appendChild(document.createElement('div'))
  root = createRoot(host)
  await act(async () => { root.render(<DatabasePanel />) })
  await settle()
}, 30_000)

afterEach(async () => { await act(async () => root.unmount()); host.remove() })

it('reuses the catalog when coming back to a connection, and reads it again after a DDL', async () => {
  expect(catalogReads('one')).toBe(1)
  await act(async () => h.editor.onSelectConnection('two'))
  await settle()
  expect(catalogReads('two')).toBe(1)
  await act(async () => h.editor.onSelectConnection('one'))
  await settle()
  expect(catalogReads('one')).toBe(1)

  await act(async () => h.editor.onRunScript('all', 'SELECT 1'))
  await settle()
  expect(catalogReads('one')).toBe(1)
  await act(async () => h.editor.onRunScript('all', 'CREATE TABLE t (id int)'))
  await settle()
  expect(catalogReads('one')).toBe(2)
  expect(catalogReads('two')).toBe(1)
})

it('shows the protections in the top bar and the target in the confirmation', async () => {
  const bar = () => host.querySelector('.db-bar')?.textContent ?? ''
  expect(bar()).toContain('Read-only')
  expect(bar()).toContain('Safe Mode')

  await act(async () => h.editor.onRunScript('all', 'DROP TABLE users'))
  await settle()
  const dialog = useConfirmStore.getState()
  expect(dialog.open).toBe(true)
  expect(dialog.details?.map((d) => d.value)).toEqual(['one', 'C:/one.db', 'Local'])
  await act(async () => dialog.settle(false))
  await settle()
  expect(h.queries.some((q) => q.query.startsWith('DROP'))).toBe(false)

  await act(async () => h.editor.onSelectConnection('two'))
  await settle()
  expect(bar()).not.toContain('Read-only')
  expect(bar()).not.toContain('Safe Mode')
})

it('scopes backend Safe Mode confirmation to the current script statement', async () => {
  await act(async () => h.editor.onRunScript('all', "UPDATE users SET name = 'a' WHERE id = 1; UPDATE users SET name = 'b' WHERE id = 2"))
  await settle()
  await acceptConfirmation()
  await acceptConfirmation()

  const writes = h.queries.filter((q) => /^UPDATE/i.test(q.query))
  expect(writes.map((q) => q.confirm)).toEqual([false, true, false, true])
})

it('asks before each destructive statement in a script', async () => {
  await act(async () => h.editor.onRunScript('all', 'DROP TABLE first_table; DROP TABLE second_table'))
  await settle()
  await acceptConfirmation()
  await acceptConfirmation()

  const writes = h.queries.filter((q) => /^DROP/i.test(q.query))
  expect(writes.map((q) => q.confirm)).toEqual([true, true])
})


it('closes the last query into an empty editable tab', async () => {
  const previous = h.editor.activeTabId
  await act(async () => h.editor.onCloseTab(previous))
  expect(h.editor.tabs).toHaveLength(1)
  expect(h.editor.tabs[0]).toMatchObject({ name: 'Query 1', query: '', connectionId: 'one' })
  expect(h.editor.activeTabId).not.toBe(previous)
})

it('saves all tabs for their own connection, then closes all without losing saved queries', async () => {
  await act(async () => h.editor.onChangeQuery('SELECT 42'))
  const first = h.editor.activeTabId
  await act(async () => h.editor.onSelectConnection('two'))
  await settle()
  await act(async () => h.editor.onAddTab())
  await act(async () => h.editor.onChangeQuery('SELECT 99'))
  await act(async () => h.editor.onRenameTab(h.editor.activeTabId, 'Important query'))
  await act(async () => h.editor.onSaveAll())
  await settle()
  const saved = JSON.parse(h.store[SAVED_QUERIES_KEY]) as { query: string; connectionId: string; name: string }[]
  expect(saved).toEqual(expect.arrayContaining([
    expect.objectContaining({ query: 'SELECT 42', connectionId: 'one' }),
    expect.objectContaining({ query: 'SELECT 99', connectionId: 'two', name: 'Important query' }),
  ]))
  expect(h.editor.savedTabIds).toContain(first)
  await act(async () => h.editor.onCloseAllTabs())
  expect(useConfirmStore.getState().open).toBe(false)
  expect(h.editor.tabs).toHaveLength(1)
  expect(h.editor.tabs[0].query).toBe('')
  expect(JSON.parse(h.store[SAVED_QUERIES_KEY])).toEqual(saved)
})

it('asks once before discarding multiple drafts and supports cancellation', async () => {
  await act(async () => h.editor.onAddTab())
  await act(async () => h.editor.onChangeQuery('SELECT 123'))
  const ids = h.editor.tabs.map((tab) => tab.id)
  await act(async () => h.editor.onCloseAllTabs())
  expect(useConfirmStore.getState().title).toBe('Close unsaved queries?')
  await act(async () => useConfirmStore.getState().settle(false))
  expect(h.editor.tabs.map((tab) => tab.id)).toEqual(ids)
  await act(async () => h.editor.onSaveAll())
  await settle()
  const active = h.editor.activeTabId
  await act(async () => h.editor.onCloseOtherTabs(active))
  expect(h.editor.tabs.map((tab) => tab.id)).toEqual([active])
})


it('keeps the Mongo explorer when switching between databases with existing query tabs', async () => {
  await act(async () => root.unmount())
  h.store = {
    connections: JSON.stringify([connection('mongo-a', { driver: 'mongodb', database: 'alpha' }), connection('mongo-b', { driver: 'mongodb', database: 'beta' })]),
    [WORKSPACE_KEY]: JSON.stringify({ tabs: [
      { id: 'tab-a', name: 'Alpha query', query: '{"operation":"find","collection":"users"}', connectionId: 'mongo-a' },
      { id: 'tab-b', name: 'Beta query', query: '{"operation":"find","collection":"events"}', connectionId: 'mongo-b' },
    ], activeTabId: 'tab-a' }),
  }
  const { DatabasePanel } = await import('./DatabasePanel')
  root = createRoot(host)
  await act(async () => root.render(<DatabasePanel />))
  await settle()
  expect(host.querySelector('[data-mongo-explorer]')?.getAttribute('data-mongo-explorer')).toBe('mongo-a')
  for (const id of ['mongo-b', 'mongo-a', 'mongo-b']) {
    const button = host.querySelector<HTMLButtonElement>(`button[aria-label="${id}"]`)
    expect(button).not.toBeNull()
    await act(async () => button!.click())
    await settle()
    expect(host.querySelector('[data-mongo-explorer]')?.getAttribute('data-mongo-explorer')).toBe(id)
  }
  const raw = host.querySelector<HTMLButtonElement>('button[role="tab"][title="JSON runner"]')!
  await act(async () => raw.click())
  expect(h.editor.activeTabId).toBe('tab-b')
  await act(async () => h.editor.onSelectConnection('mongo-a'))
  await settle()
  expect(host.querySelector('[data-mongo-explorer]')).toBeNull()
  expect(h.editor.activeTabId).toBe('tab-a')
  expect(h.editor.tabs.find((tab) => tab.id === 'tab-b')?.query).toContain('events')
})

it('returns to the Mongo explorer from the sidebar after a query tab of another database', async () => {
  await act(async () => root.unmount())
  h.store = {
    connections: JSON.stringify([connection('mongo', { driver: 'mongodb', database: 'alpha' }), connection('sql')]),
    [WORKSPACE_KEY]: JSON.stringify({ tabs: [
      { id: 'tab-mongo', name: 'Mongo', query: '{"operation":"find","collection":"users"}', connectionId: 'mongo' },
      { id: 'tab-sql', name: 'SQL', query: 'SELECT 1', connectionId: 'sql' },
    ], activeTabId: 'tab-mongo' }),
  }
  const { DatabasePanel } = await import('./DatabasePanel')
  root = createRoot(host)
  await act(async () => root.render(<DatabasePanel />))
  await settle()
  const pick = async (id: string) => {
    await act(async () => host.querySelector<HTMLButtonElement>(`button[aria-label="${id}"]`)!.click())
    await settle()
  }
  await pick('sql')
  await act(async () => (h.editor as unknown as { onSelectTab: (id: string) => void }).onSelectTab('tab-mongo'))
  await settle()
  expect(host.querySelector('[data-mongo-explorer]')).toBeNull()
  await pick('sql')
  await pick('mongo')
  expect(host.querySelector('[data-mongo-explorer]')).not.toBeNull()
})

it('finds the last tab and its result when coming back to a connection', async () => {
  await act(async () => h.editor.onAddTab())
  const last = h.editor.activeTabId
  await act(async () => h.editor.onRunScript('all', 'SELECT 1'))
  await settle()
  expect(host.textContent).not.toContain('No results')
  await act(async () => h.editor.onSelectConnection('two'))
  await settle()
  expect(host.textContent).toContain('No results')
  await act(async () => h.editor.onSelectConnection('one'))
  await settle()
  expect(h.editor.activeTabId).toBe(last)
  expect(host.textContent).not.toContain('No results')
})

it('deletes a connection from its right-click menu', async () => {
  const rail = host.querySelector<HTMLButtonElement>('button[aria-label="two"]')
  const target = rail ?? host.querySelectorAll<HTMLElement>('.dbc-item')[1]
  await act(async () => { target.dispatchEvent(new MouseEvent('contextmenu', { bubbles: true, cancelable: true, clientX: 20, clientY: 20 })) })
  const item = [...document.body.querySelectorAll<HTMLElement>('[role="menuitem"]')].find((node) => node.textContent?.includes('Delete connection'))
  expect(item).toBeDefined()
  expect(host.contains(item!)).toBe(false)
  await act(async () => item!.click())
  await settle()
  expect(JSON.parse(h.store.connections).map((c: { id: string }) => c.id)).toEqual(['one'])
})
