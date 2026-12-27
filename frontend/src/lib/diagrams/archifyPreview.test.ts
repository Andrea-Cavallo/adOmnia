import { describe, expect, it } from 'vitest'
import { archifyPreviewDocument } from './archifyPreview'

describe('archifyPreviewDocument', () => {
  const doc = '<!doctype html>\n<html lang="en">\n<head><meta charset="utf-8"><title>t</title></head>\n<body>hi</body>\n</html>'

  it('injects the CSP as the first child of head, keeping the document intact', () => {
    const out = archifyPreviewDocument(doc, false)
    expect(out.startsWith('<!doctype html>')).toBe(true)
    expect(out).toContain('<head><meta http-equiv="Content-Security-Policy"')
    expect(out.indexOf('Content-Security-Policy')).toBeLessThan(out.indexOf('<meta charset'))
    expect(out).toContain('<body>hi</body>')
    expect(out).toContain("connect-src 'none'")
  })

  it('switches to the network policy when allowed', () => {
    const out = archifyPreviewDocument(doc, true)
    expect(out).toContain('connect-src http: https: ws: wss:')
    expect(out).not.toContain("connect-src 'none'")
  })

  it('handles a head with attributes', () => {
    const out = archifyPreviewDocument('<html><head data-x="1"><title>t</title></head><body></body></html>', false)
    expect(out).toContain('<head data-x="1"><meta http-equiv="Content-Security-Policy"')
  })

  it('prepends the meta when there is no head', () => {
    const out = archifyPreviewDocument('<p>fragment</p>', false)
    expect(out.startsWith('<meta http-equiv="Content-Security-Policy"')).toBe(true)
    expect(out).toContain('<p>fragment</p>')
  })
})
