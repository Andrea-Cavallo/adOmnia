// @vitest-environment happy-dom
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { useCodeStudioDebugStore } from './codeStudioDebug'
import { endDebuggerBehind, startDebuggerBehind } from './codeStudioDebugBehind'
import { useCodeStudioLspStore } from './codeStudioLsp'
import { useCodeStudioStore } from './codeStudio'

vi.hoisted(() => { vi.stubGlobal('fetch', () => new Promise(() => {})) })
vi.mock('@/lib/code-studio-debug-api', async (original) => ({
  ...await original<object>(),
  detectGoIDEDelve: async () => ({ available: true }),
  startGoIDEDebug: async ({ sessionId }: { sessionId: string }) => ({ id: `${sessionId}-debug`, sessionId, state: 'running' }),
}))

const start = (sessionId: string) => useCodeStudioDebugStore.getState().start({ sessionId, mode: 'exec' } as never)
afterEach(() => { expect(useCodeStudioDebugStore.getState().error).toBeNull() })
const shown = () => useCodeStudioLspStore.getState().toolWindow

beforeEach(() => {
  useCodeStudioStore.setState({ saveAllDocuments: async () => true })
  useCodeStudioLspStore.setState({ toolWindow: 'fakerun' })
})

it('an ordinary start opens the debugger', async () => {
  await start('a')
  expect(shown()).toBe('debug')
})

it('a start for another panel leaves it in view, once and only in its project', async () => {
  startDebuggerBehind('a')
  await start('a')
  expect(Object.keys(useCodeStudioDebugStore.getState().debuggers)).toContain('a-debug')
  expect(shown()).toBe('fakerun')
  startDebuggerBehind('a')
  await start('b')
  expect(shown()).toBe('debug')
  useCodeStudioLspStore.setState({ toolWindow: 'fakerun' })
  expect(endDebuggerBehind('a')).toBe(true)
  await start('a')
  expect(shown()).toBe('debug')
})
