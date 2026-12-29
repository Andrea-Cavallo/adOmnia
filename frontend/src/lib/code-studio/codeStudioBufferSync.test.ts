import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushBufferSync, queueBufferSync } from './codeStudioBufferSync'

describe('codeStudioBufferSync', () => {
  beforeEach(() => vi.useFakeTimers())
  afterEach(() => vi.useRealTimers())

  it('applies the snapshot once after a typing pause', () => {
    const apply = vi.fn()
    queueBufferSync('doc-1', apply)
    queueBufferSync('doc-1', apply)
    queueBufferSync('doc-1', apply)
    expect(apply).not.toHaveBeenCalled()
    vi.advanceTimersByTime(199)
    expect(apply).not.toHaveBeenCalled()
    vi.advanceTimersByTime(1)
    expect(apply).toHaveBeenCalledTimes(1)
  })

  it('flushes the pending snapshot immediately', () => {
    const apply = vi.fn()
    queueBufferSync('doc-2', apply)
    flushBufferSync('doc-2')
    expect(apply).toHaveBeenCalledTimes(1)
    // The queued timer must not fire a second time.
    vi.advanceTimersByTime(1000)
    expect(apply).toHaveBeenCalledTimes(1)
  })

  it('keeps documents independent', () => {
    const first = vi.fn()
    const second = vi.fn()
    queueBufferSync('a', first)
    queueBufferSync('b', second)
    flushBufferSync('a')
    expect(first).toHaveBeenCalledTimes(1)
    expect(second).not.toHaveBeenCalled()
    vi.advanceTimersByTime(200)
    expect(second).toHaveBeenCalledTimes(1)
  })

  it('flushing a document without a pending snapshot is a no-op', () => {
    expect(() => flushBufferSync('missing')).not.toThrow()
  })
})
