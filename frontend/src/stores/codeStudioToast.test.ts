import { afterEach, describe, expect, it, vi } from 'vitest'
import { studioToast, useStudioToastStore } from './codeStudioToast'

describe('studio toast', () => {
  afterEach(() => { vi.useRealTimers(); useStudioToastStore.setState({ toasts: [] }) })

  it('keeps the last three toasts and auto-dismisses them', () => {
    vi.useFakeTimers()
    for (const m of ['a', 'b', 'c', 'd']) studioToast(m)
    expect(useStudioToastStore.getState().toasts.map((t) => t.message)).toEqual(['b', 'c', 'd'])
    vi.advanceTimersByTime(4000)
    expect(useStudioToastStore.getState().toasts).toEqual([])
  })

  it('keeps a progress toast until its work ends', () => {
    vi.useFakeTimers()
    const done = useStudioToastStore.getState().pushProgress('Finding usages…', vi.fn())
    for (const m of ['a', 'b', 'c']) studioToast(m)
    expect(useStudioToastStore.getState().toasts.map((t) => t.message)).toEqual(['Finding usages…', 'b', 'c'])
    vi.advanceTimersByTime(60_000)
    expect(useStudioToastStore.getState().toasts.map((t) => t.message)).toEqual(['Finding usages…'])
    done()
    expect(useStudioToastStore.getState().toasts).toEqual([])
  })
})
