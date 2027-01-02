// @vitest-environment happy-dom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

const fixture = vi.hoisted(() => ({
  requests: [] as { resolve: (value: unknown[]) => void, reject: (error: Error) => void, cancel: ReturnType<typeof vi.fn> }[],
  state: { activeSessionId: 's', activeDocumentBySession: { s: 'doc' } as Record<string, string | null> },
  listeners: new Set<() => void>(),
  edits: new Set<() => void>(),
}))
vi.mock('@/lib/code-studio-lsp-api', () => ({
  requestLocations: () => {
    let resolve: (value: unknown[]) => void = () => {}
    let reject: (error: Error) => void = () => {}
    const promise = new Promise<unknown[]>((onResolve, onReject) => { resolve = onResolve; reject = onReject })
    const cancel = vi.fn(() => reject(new Error('cancelled')))
    fixture.requests.push({ resolve, reject, cancel })
    return Object.assign(promise, { cancel })
  },
}))
vi.mock('@/stores/codeStudio', () => ({
  useCodeStudioStore: {
    getState: () => fixture.state,
    subscribe: (listener: () => void) => { fixture.listeners.add(listener); return () => fixture.listeners.delete(listener) },
  },
}))
vi.mock('@/lib/monacoRef', () => ({
  monaco: { editor: { getModels: () => [{ onDidChangeContent: (run: () => void) => { fixture.edits.add(run); return { dispose: () => fixture.edits.delete(run) } } }] } },
}))
vi.mock('./codeStudioLanguageFeatures', () => ({ documentForModel: () => ({ document: { id: 'doc' } }) }))
import { useStudioToastStore } from '@/stores/codeStudioToast'
import { findLocations } from './codeStudioLocationSearch'

const query = { sessionId: 's', documentId: 'doc', kind: 'references', line: 1, column: 1 } as const
const messages = () => useStudioToastStore.getState().toasts.map((toast) => toast.message)

beforeEach(() => {
  vi.useFakeTimers()
  fixture.requests.length = 0
  fixture.state.activeDocumentBySession.s = 'doc'
  useStudioToastStore.setState({ toasts: [] })
})
afterEach(() => vi.useRealTimers())

function expectNothingLeft() {
  vi.advanceTimersByTime(5_000)
  expect(messages()).toEqual([])
  expect(fixture.listeners.size + fixture.edits.size).toBe(0)
}

describe('findLocations', () => {
  it('shows a notice only when the answer takes a while', async () => {
    const quick = findLocations(query)
    fixture.requests[0].resolve(['a'])
    expect(await quick).toEqual(['a'])
    expectNothingLeft()

    const slow = findLocations(query)
    vi.advanceTimersByTime(1_000)
    expect(messages()).toEqual(['Finding usages…'])
    fixture.requests[1].resolve(['b'])
    expect(await slow).toEqual(['b'])
    expectNothingLeft()
  })

  it.each<[string, () => void]>([
    ['its button', () => useStudioToastStore.getState().toasts[0].onCancel?.()],
    ['Escape', () => window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }))],
    ['an edit', () => { for (const edit of fixture.edits) edit() }],
    ['another file', () => { fixture.state.activeDocumentBySession.s = 'other'; for (const listener of fixture.listeners) listener() }],
  ])('is cancelled by %s', async (_name, act) => {
    const search = findLocations(query)
    vi.advanceTimersByTime(1_000)
    act()
    expect(fixture.requests[0].cancel).toHaveBeenCalledOnce()
    expect(await search).toBeNull()
    expectNothingLeft()
  })

  it('replaces the search before it and ignores its late answer', async () => {
    const first = findLocations(query)
    fixture.requests[0].cancel.mockImplementation(() => {})
    const second = findLocations(query)
    expect(fixture.requests[0].cancel).toHaveBeenCalledOnce()
    fixture.requests[0].resolve(['late'])
    expect(await first).toBeNull()
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }))
    expect(await second).toBeNull()
  })

  it('reports an error, and is over after it', async () => {
    const search = findLocations(query)
    fixture.requests[0].reject(new Error('src/a.blood:1:1: bad'))
    await expect(search).rejects.toThrow('src/a.blood:1:1: bad')
    expectNothingLeft()
  })
})
