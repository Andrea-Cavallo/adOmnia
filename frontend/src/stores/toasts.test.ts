import { afterEach, describe, expect, it, vi } from 'vitest'
import { studioToast, useStudioToastStore } from './toasts'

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

  it('keeps an error toast until the user closes it', () => {
    vi.useFakeTimers()
    const id = useStudioToastStore.getState().push('Docker daemon unreachable', 'error')
    vi.advanceTimersByTime(60_000)
    expect(useStudioToastStore.getState().toasts.map((t) => t.message)).toEqual(['Docker daemon unreachable'])
    useStudioToastStore.getState().dismiss(id)
    expect(useStudioToastStore.getState().toasts).toEqual([])
  })

  it('shares one error toast between owners and removes it when nobody reports it anymore', () => {
    const store = useStudioToastStore.getState()
    const first = store.push('save failed', 'error', { owner: 1, onDismiss: vi.fn() })
    const second = store.push('save failed', 'error', { owner: 2, onDismiss: vi.fn() })
    expect(second).toBe(first)
    expect(useStudioToastStore.getState().toasts).toHaveLength(1)
    store.release(first, 1)
    expect(useStudioToastStore.getState().toasts).toHaveLength(1)
    store.release(first, 2)
    expect(useStudioToastStore.getState().toasts).toEqual([])
  })

  it('runs every owner onDismiss when the user closes a shared error toast', () => {
    const store = useStudioToastStore.getState()
    const onFirst = vi.fn()
    const onSecond = vi.fn()
    const id = store.push('save failed', 'error', { owner: 1, onDismiss: onFirst })
    store.push('save failed', 'error', { owner: 2, onDismiss: onSecond })
    store.dismiss(id)
    expect(onFirst).toHaveBeenCalledOnce()
    expect(onSecond).toHaveBeenCalledOnce()
    expect(useStudioToastStore.getState().toasts).toEqual([])
  })

  it('lets transient feedback yield to errors instead of dropping them', () => {
    const store = useStudioToastStore.getState()
    store.push('error one', 'error', { owner: 1, onDismiss: vi.fn() })
    store.push('error two', 'error', { owner: 2, onDismiss: vi.fn() })
    for (const m of ['a', 'b', 'c']) studioToast(m)
    expect(useStudioToastStore.getState().toasts.map((t) => t.message)).toEqual(['error one', 'error two', 'c'])
  })
})
