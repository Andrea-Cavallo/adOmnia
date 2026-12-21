// @vitest-environment happy-dom
import { act } from 'react'
import { createRoot } from 'react-dom/client'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { useConfirmStore } from '@/lib/confirmDialog'

const h = vi.hoisted(() => ({
  queries: [] as { connectionId: string; query: string }[],
  store: {} as Record<string, string>,
  editor: {} as { onRunScript: (scope: string, text: string) => void; onSelectConnection: (id: string) => void; running: boolean },
}))

vi.mock('./QueryEditor', () => ({ QueryEditor: (props: typeof h.editor) => { h.editor = props; return null } }))
vi.mock('./dbSecrets', async (original) => ({ ...await original<object>(), sealDatabaseConnection: async (c: unknown) => c }))
vi.mock('@/wailsjs/go/main/App', async (original) => ({ ...await original<object>(), StoragePut: async () => undefined }))
vi.mock('@/lib/wailsStorage', () => ({
  safeStorageGet: async (_: string, key: string) => h.store[key] ?? '',
  safeStoragePut: async () => undefined,
}))
vi.mock('@/lib/useServerPort', () => ({
  useServerPort: () => 1,
  serverUrl: (_: number, path: string) => path,
  sidecarFetch: async (path: string, init?: { body: string }) => {
    if (path === '/database/engines') return Response.json([])
    if (path !== '/database/query') return Response.json({ state: 'connected', latencyMs: 1 })
    h.queries.push(JSON.parse(init!.body))
    return Response.json({ columns: ['name'], rows: [{ name: 'users' }], rowsAffected: 0, durationMs: 1, driver: 'sqlite', statementType: 'X' })
  },
}))

const connection = (id: string, extra = {}) => ({ id, name: id, driver: 'sqlite', sqlitePath: `C:/${id}.db`, ...extra })
const catalogReads = (id: string) => h.queries.filter((q) => q.connectionId === id && /FROM sqlite_(master|schema)/i.test(q.query) && !/pragma_table/i.test(q.query)).length
const settle = () => act(async () => { await new Promise((resolve) => setTimeout(resolve, 30)) })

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
