// @vitest-environment happy-dom
import { act } from 'react'
import { createRoot } from 'react-dom/client'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { CodeStudioLanguageLintStatus } from './CodeStudioLanguageLintStatus'
import { useLanguageLintStore } from './codeStudioLanguageLint'

vi.mock('@/lib/monacoRef', () => ({ monaco: {} }))
;(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true

afterEach(() => vi.useRealTimers())

describe('a running lint', () => {
  it('counts the time next to Stop, and starts again with the next run', () => {
    vi.useFakeTimers()
    const start = () => act(() => useLanguageLintStore.setState({ status: { s1: { rust: { running: 'fix', startedAt: Date.now(), error: null, notice: null } } } }))
    start()
    const host = document.createElement('div')
    const root = createRoot(host)
    act(() => root.render(<CodeStudioLanguageLintStatus sessionId="s1" />))
    const elapsed = () => host.querySelector('[aria-label="Elapsed time"]')?.textContent
    expect(elapsed()).toBe('0:00')
    act(() => { vi.advanceTimersByTime(67_000) })
    expect(elapsed()).toBe('1:07')
    expect(host.textContent).toContain('Stop')
    start()
    expect(elapsed()).toBe('0:00')
    act(() => root.unmount())
    expect(vi.getTimerCount()).toBe(0)
  })
})
