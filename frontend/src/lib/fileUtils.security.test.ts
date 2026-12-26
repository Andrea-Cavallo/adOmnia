import { describe, expect, it, vi } from 'vitest'
import { csvFormulaSafe, MAX_FILE_BYTES, readFileSmart, readTextFileCapped } from './fileUtils'

describe('file utils security regressions', () => {
  it.each([
    { label: 'equals', value: '=1+1' },
    { label: 'plus', value: '+cmd' },
    { label: 'minus', value: '-cmd' },
    { label: 'at', value: '@cmd' },
    { label: 'tab', value: '\tcmd' },
    { label: 'carriage return', value: '\rcmd' },
    { label: 'newline', value: '\ncmd' },
    { label: 'leading whitespace', value: '  =cmd' },
  ])('neutralizes a formula triggered by $label', ({ value }) => {
    expect(csvFormulaSafe(value)).toBe(`'${value}`)
  })

  it('leaves ordinary CSV cells unchanged', () => {
    for (const value of ['plain', '1+1', 'text = 1', '']) {
      expect(csvFormulaSafe(value)).toBe(value)
    }
  })

  it('reads a text file at the limit and refuses a larger file before reading it', async () => {
    await expect(readTextFileCapped(new File(['hello'], 'hello.txt'), 5)).resolves.toBe('hello')
    const text = vi.fn()
    const file = { name: 'huge.txt', size: 1024 * 1024 + 1, text } as unknown as File
    await expect(readTextFileCapped(file, 1024 * 1024)).rejects.toThrow('huge.txt is too large to open (max 1 MiB)')
    expect(text).not.toHaveBeenCalled()
  })

  it('refuses an oversized smart read before allocating its buffer', async () => {
    const arrayBuffer = vi.fn()
    const file = { name: 'huge.bin', size: MAX_FILE_BYTES + 1, arrayBuffer } as unknown as File
    await expect(readFileSmart(file)).rejects.toThrow('huge.bin is too large to open (max 64 MiB)')
    expect(arrayBuffer).not.toHaveBeenCalled()
  })

  it('returns both text and bytes for an allowed smart read', async () => {
    const result = await readFileSmart(new File(['hello'], 'hello.txt'))
    expect(result.text).toBe('hello')
    expect(result.bytes).toEqual(new TextEncoder().encode('hello'))
  })
})
