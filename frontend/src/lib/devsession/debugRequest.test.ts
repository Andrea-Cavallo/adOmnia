// @vitest-environment happy-dom
import { afterEach, beforeEach, expect, it, vi } from 'vitest'

const mocks = vi.hoisted(() => ({ stop: vi.fn(), started: [] as string[] }))
// The Wails runtime calls its server when it is imported: there is none here.
vi.hoisted(() => { vi.stubGlobal('fetch', () => new Promise(() => {})) })
vi.mock('@/lib/devsession-api', () => ({ stopLiveSession: mocks.stop, waitLiveReady: vi.fn(), serviceNameFor: vi.fn(), CORRELATION_HEADER: '' }))

import { useConfirmStore } from '@/lib/confirmDialog'
import type { LiveSession } from '@/lib/devsession-api'
import { useDevSessionStore } from '@/stores/devSession'
import { ensureDebugSession } from './debugRequest'

const session = (changes: Partial<LiveSession> = {}): LiveSession => ({ id: 'run', goSessionId: 's', service: 'shop', projectRoot: '/shop', kind: 'run', resourceId: 'r', title: 'go run .', port: 8080, state: 'running', startedAt: '2027-01-02T10:00:00Z', ...changes })
const showDebugSession = () => {
  const debug = session({ id: 'debug', goSessionId: 'mine', kind: 'debug', startedAt: new Date().toISOString() })
  useDevSessionStore.setState({ sessions: { debug }, order: ['debug'] })
}
const onStart = (event: Event) => {
  const { detail } = event as CustomEvent<{ goSessionId: string; handled: boolean; done: () => void }>
  mocks.started.push(detail.goSessionId)
  detail.handled = true
  showDebugSession()
  detail.done()
}

beforeEach(() => { document.addEventListener('adomnia:go-debug-start', onStart) })
afterEach(() => {
  document.removeEventListener('adomnia:go-debug-start', onStart)
  useDevSessionStore.setState({ sessions: {}, order: [] })
  mocks.started.length = 0
  vi.clearAllMocks()
})

it('starts the project it was given when no service runs', async () => {
  await expect(ensureDebugSession(null, null, undefined, 'mine')).resolves.toMatchObject({ id: 'debug' })
  expect(mocks.started).toEqual(['mine'])
})

it('accepting the restart after the caller gave up neither stops nor starts anything', async () => {
  const controller = new AbortController()
  const ensured = ensureDebugSession(session(), 'shop', undefined, 's', controller.signal)
  expect(useConfirmStore.getState().open).toBe(true)
  controller.abort()
  useConfirmStore.getState().settle(true)
  await expect(ensured).rejects.toThrow('Debug cancelled.')
  expect(mocks.stop).not.toHaveBeenCalled()
  expect(mocks.started).toEqual([])
})
