import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { openExternal, webUrlOrNull } from './openExternal'

const h = vi.hoisted(() => ({ browser: vi.fn(), open: vi.fn() }))
vi.mock('@/wailsjs/runtime/runtime', () => ({ BrowserOpenURL: h.browser }))

beforeEach(() => {
  h.browser.mockReset().mockResolvedValue(undefined)
  h.open.mockReset()
  vi.stubGlobal('window', { open: h.open })
})

afterEach(() => vi.unstubAllGlobals())

const flush = () => new Promise((resolve) => setTimeout(resolve, 0))

describe('openExternal', () => {
  it.each(['https://example.com/docs?x=1', 'http://127.0.0.1:8080/health'])('opens web URL %s in the browser', async (url) => {
    openExternal(url)
    await vi.waitFor(() => expect(h.browser).toHaveBeenCalledWith(url))
    expect(h.open).not.toHaveBeenCalled()
  })

  it.each([
    'file:///etc/passwd',
    'data:text/html,<script>alert(1)</script>',
    'javascript:alert(1)',
    'custom-protocol://action',
    'not a URL',
  ])('rejects unsafe URL %s', async (url) => {
    openExternal(url)
    await flush()
    expect(h.browser).not.toHaveBeenCalled()
    expect(h.open).not.toHaveBeenCalled()
  })

  it('keeps the window.open fallback for web URLs', async () => {
    h.browser.mockRejectedValueOnce(new Error('Wails unavailable'))
    openExternal('https://example.com/docs')
    await vi.waitFor(() => expect(h.open).toHaveBeenCalledWith('https://example.com/docs', '_blank', 'noopener,noreferrer'))
  })
})

// Security regression: advisory references are remote data; only http(s) URLs may become links.
describe('webUrlOrNull', () => {
  it('accepts http(s) URLs and rejects everything else', () => {
    expect(webUrlOrNull('https://example.com/a?x=1')).toBe('https://example.com/a?x=1')
    expect(webUrlOrNull('http://example.com')).toBe('http://example.com/')
    expect(webUrlOrNull('javascript:alert(1)')).toBeNull()
    expect(webUrlOrNull('data:text/html,<script>alert(1)</script>')).toBeNull()
    expect(webUrlOrNull('file:///etc/passwd')).toBeNull()
    expect(webUrlOrNull('custom-protocol://action')).toBeNull()
    expect(webUrlOrNull('not a URL')).toBeNull()
  })
})
