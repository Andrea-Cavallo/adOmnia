import { describe, expect, it, vi } from 'vitest'
import { MAX_FILE_BYTES } from './fileUtils'
import { routeGlobalDropFile } from './globalFileRouter'

describe('global file router security regressions', () => {
  it('refuses an oversized drop before reading any bytes', async () => {
    const arrayBuffer = vi.fn()
    const text = vi.fn()
    const file = {
      name: 'huge.pdf',
      size: MAX_FILE_BYTES + 1,
      arrayBuffer,
      text,
    } as unknown as File
    await expect(routeGlobalDropFile(file)).rejects.toThrow('huge.pdf is too large to open (max 64 MiB)')
    expect(arrayBuffer).not.toHaveBeenCalled()
    expect(text).not.toHaveBeenCalled()
  })
})
