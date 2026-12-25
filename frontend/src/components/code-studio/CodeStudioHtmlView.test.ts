import { describe, expect, it } from 'vitest'
import { htmlPreviewDocument } from './CodeStudioHtmlView'

describe('htmlPreviewDocument', () => {
  it('blocks network resources by default while keeping inline HTML runnable', () => {
    const preview = htmlPreviewDocument('<html><head><title>x</title></head><body><script>window.ok=true</script></body></html>', false)
    expect(preview).toContain("connect-src 'none'")
    expect(preview).toContain("script-src 'unsafe-inline'")
    expect(preview.indexOf('Content-Security-Policy')).toBeLessThan(preview.indexOf('<title>'))
  })

  it('puts the policy in a real head before all attacker-controlled markup', () => {
    const preview = htmlPreviewDocument('<!--<head>--><script>fetch("http://127.0.0.1")</script>', false)
    expect(preview.startsWith('<!doctype html><html><head><meta http-equiv="Content-Security-Policy"')).toBe(true)
    expect(preview).toContain('</head><body><!--<head>-->')
    // nosemgrep: javascript.lang.security.audit.unknown-value-with-script-tag.unknown-value-with-script-tag -- only looks the tag up, to prove the policy comes before the attacker's script
    expect(preview.indexOf('Content-Security-Policy')).toBeLessThan(preview.indexOf('<script>'))
  })

  it('allows web requests only in the explicit network mode', () => {
    const preview = htmlPreviewDocument('<h1>Hello</h1>', true)
    expect(preview).toContain('connect-src http: https: ws: wss:')
    expect(preview).toContain('<body><h1>Hello</h1></body>')
  })
})
