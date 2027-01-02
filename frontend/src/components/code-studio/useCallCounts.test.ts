// @vitest-environment happy-dom
import { act, createElement } from 'react'
import { createRoot } from 'react-dom/client'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'

const api = vi.hoisted(() => ({ requestPrepareHierarchy: vi.fn(), requestExpandHierarchy: vi.fn() }))
const events = vi.hoisted(() => new Set<(event: { type: string; sessionId: string }) => void>())
vi.mock('@/lib/code-studio-api', () => ({ subscribeGoIDEEvents: (listener: (event: { type: string; sessionId: string }) => void) => { events.add(listener); return () => events.delete(listener) } }))
vi.mock('@/lib/code-studio-lsp-api', () => api)
vi.mock('./codeStudioLspSync', () => ({ flushCodeStudioDocument: vi.fn(async () => 1) }))

import type { ExplainTarget } from '@/lib/code-studio/explainTarget'
import { callerItemsOf, countLabel, loadCallCounts, useCallCounts, type CallCounts } from './useCallCounts'

const target: ExplainTarget = { name: 'PlaceOrder', kind: 'function', line: 30, column: 6, startLine: 30, endLine: 40, body: 'func PlaceOrder() {}' }
const other: ExplainTarget = { ...target, name: 'Cancel', line: 50, startLine: 50, endLine: 60 }
const items = (count: number) => Array.from({ length: count }, (_, index) => ({ name: `f${index}`, token: `t${index}` }))

beforeEach(() => { vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true) })
afterEach(() => { vi.resetAllMocks(); vi.unstubAllGlobals() })

it('labels counts', () => {
  expect(countLabel(1, 'caller')).toBe('1 caller')
  expect(countLabel(0, 'call')).toBe('0 calls')
  expect(countLabel(200, 'caller')).toBe('200+ callers')
})

it('has no counts without a hierarchy', async () => {
  api.requestPrepareHierarchy.mockResolvedValue([])
  expect(await loadCallCounts('s', 'd', target)).toEqual({ callers: null, calls: null, callerItems: [] })
  // Un server che non conosce il metodo non è una ricerca fallita.
  api.requestPrepareHierarchy.mockRejectedValue(new Error('language server error -32601: Unhandled method'))
  expect(await loadCallCounts('s', 'd', target)).toEqual({ callers: null, calls: null, callerItems: [] })
  api.requestPrepareHierarchy.mockRejectedValue(new Error('server stopped'))
  expect(await loadCallCounts('s', 'd', target)).toEqual({ callers: null, calls: null, callerItems: [], failed: true })
  expect(api.requestExpandHierarchy).not.toHaveBeenCalled()
})

it('keeps one count when the other request fails', async () => {
  api.requestPrepareHierarchy.mockResolvedValue([{ token: 'root' }])
  api.requestExpandHierarchy.mockImplementation(async (_session: string, direction: string) => {
    if (direction === 'outgoing') throw new Error('unsupported')
    return items(2)
  })
  expect(await loadCallCounts('s', 'd', target)).toMatchObject({ callers: 2, calls: null, callerItems: items(2) })
  expect(api.requestPrepareHierarchy).toHaveBeenCalledExactlyOnceWith('s', 'd', 'call', 30, 6)
})

function probe() {
  let counts: CallCounts | undefined
  function Probe(props: { target: ExplainTarget | null; server: 'ready' | 'starting' | 'off' }) {
    counts = useCallCounts('s', 'd', props.target, props.server)
    return null
  }
  const root = createRoot(document.createElement('div'))
  return {
    render: (next: ExplainTarget | null, server: 'ready' | 'starting' | 'off' = 'ready') => act(async () => root.render(createElement(Probe, { target: next, server }))),
    counts: () => counts,
    unmount: () => act(() => root.unmount()),
  }
}

it('ignores the answer of the previous function', async () => {
  let answerFirst = (_roots: { token: string }[]) => {}
  api.requestPrepareHierarchy.mockImplementation((_session: string, _document: string, _kind: string, line: number) =>
    line === target.line ? new Promise((resolve) => { answerFirst = resolve }) : Promise.resolve([{ token: 'other' }]))
  api.requestExpandHierarchy.mockImplementation(async (_session: string, _direction: string, token: string) => items(token === 'other' ? 1 : 9))
  const hook = probe()
  await hook.render(target)
  await hook.render(other)
  expect(hook.counts()?.callers).toBe(1)
  await act(async () => answerFirst([{ token: 'first' }]))
  expect(hook.counts()?.callers).toBe(1)
  // Una funzione senza risposta non eredita i conteggi di quella di prima.
  api.requestPrepareHierarchy.mockReturnValue(new Promise(() => {}))
  await hook.render({ ...target })
  expect(hook.counts()?.callers).toBeNull()
  hook.unmount()
})

it('asks once, and only when the server is ready', async () => {
  api.requestPrepareHierarchy.mockResolvedValue([])
  const hook = probe()
  await hook.render(target, 'starting')
  expect(api.requestPrepareHierarchy).not.toHaveBeenCalled()
  await hook.render(target)
  await hook.render(target)
  expect(api.requestPrepareHierarchy).toHaveBeenCalledTimes(1)
  expect(hook.counts()).toEqual({ callers: null, calls: null, callerItems: [] })
  hook.unmount()
})

it('hands over the callers once the server has started', async () => {
  const shown = { ...target }
  api.requestPrepareHierarchy.mockResolvedValue([{ token: 'root' }])
  api.requestExpandHierarchy.mockResolvedValue(items(2))
  const hook = probe()
  await hook.render(shown, 'starting')
  const callers = callerItemsOf(shown)
  await hook.render(shown)
  await expect(callers).resolves.toHaveLength(2)
  // Il server riparte: la risposta di prima non vale, si aspetta la prossima.
  await hook.render(shown, 'starting')
  const again = callerItemsOf(shown)
  api.requestExpandHierarchy.mockResolvedValue(items(3))
  await hook.render(shown)
  await expect(again).resolves.toHaveLength(3)
  await hook.render(shown, 'off')
  await expect(callerItemsOf(shown)).rejects.toThrow()
  hook.unmount()
})

it('tries again when the caret returns to a function whose lookup failed', async () => {
  api.requestPrepareHierarchy.mockRejectedValueOnce(new Error('context canceled')).mockResolvedValue([{ token: 'root' }])
  api.requestExpandHierarchy.mockResolvedValue(items(2))
  const hook = probe()
  const first = { ...target }
  await hook.render(first)
  expect(hook.counts()?.callers).toBeNull()
  await expect(callerItemsOf(first)).rejects.toThrow()
  await hook.render(null)
  await hook.render({ ...target })
  expect(hook.counts()?.callers).toBe(2)
  expect(api.requestPrepareHierarchy).toHaveBeenCalledTimes(2)
  hook.unmount()
})

it('asks again, once, after the files of the project change on disk', async () => {
  vi.useFakeTimers()
  try {
    api.requestPrepareHierarchy.mockResolvedValue([{ token: 'root' }])
    api.requestExpandHierarchy.mockResolvedValue(items(2))
    const hook = probe()
    await hook.render(target)
    const change = (type: string, sessionId = 's') => act(async () => { events.forEach((listener) => listener({ type, sessionId })); await vi.advanceTimersByTimeAsync(500) })
    api.requestExpandHierarchy.mockResolvedValue(items(5))
    await change('files.changed', 'other')
    await change('run.output')
    await act(async () => { await vi.advanceTimersByTimeAsync(5000) })
    expect(api.requestPrepareHierarchy).toHaveBeenCalledTimes(1)
    await change('files.changed')
    await change('document.saved')
    expect(hook.counts()?.callers).toBe(2)
    await act(async () => { await vi.advanceTimersByTimeAsync(1000) })
    expect(api.requestPrepareHierarchy).toHaveBeenCalledTimes(2)
    expect(hook.counts()?.callers).toBe(5)
    // Un aggiornamento fallito lascia i conteggi che si vedono.
    api.requestPrepareHierarchy.mockRejectedValue(new Error('server stopped'))
    await change('files.changed')
    await act(async () => { await vi.advanceTimersByTimeAsync(1000) })
    expect(hook.counts()?.callers).toBe(5)
    hook.unmount()
    expect(events.size).toBe(0)
  } finally { vi.useRealTimers() }
})
