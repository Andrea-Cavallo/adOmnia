import { afterEach, expect, it, vi } from 'vitest'
import { cachedImport, panelIntent, panelLoaders } from './panelIntent'

afterEach(() => {
  vi.useRealTimers()
  vi.restoreAllMocks()
})

it('shares an import in flight and retries after a speculative failure', async () => {
  const request = vi.fn().mockRejectedValueOnce(new Error('offline')).mockResolvedValue('ready')
  const load = cachedImport(request)
  const first = load()
  expect(load()).toBe(first)
  await expect(first).rejects.toThrow('offline')
  expect(await load()).toBe('ready')
  expect(request).toHaveBeenCalledTimes(2)
})

it('skips pointer travel, focus traversal and detached controls', () => {
  vi.useFakeTimers()
  const load = vi.spyOn(panelLoaders, 'collections').mockRejectedValue(new Error('offline'))
  const handlers = panelIntent('collections')
  const event = { currentTarget: { isConnected: true } as HTMLElement }
  handlers.onPointerEnter!(event)
  handlers.onPointerLeave!(event)
  handlers.onFocus!(event)
  handlers.onBlur!(event)
  handlers.onPointerEnter!({ currentTarget: { isConnected: false } as HTMLElement })
  vi.advanceTimersByTime(100)
  expect(load).not.toHaveBeenCalled()
  handlers.onFocus!(event)
  vi.advanceTimersByTime(100)
  expect(load).toHaveBeenCalledTimes(1)
})
