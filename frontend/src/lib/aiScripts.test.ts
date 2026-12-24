import { describe, expect, it, vi } from 'vitest'

vi.mock('@/wailsjs/go/main/AIEngine', () => ({
  Complete: vi.fn(),
}))

vi.mock('@/lib/aiEngine', () => ({
  ensureAIConfigured: vi.fn(),
}))

vi.mock('@/stores/collections', () => ({
  useCollectionsStore: { getState: () => ({ collections: [] }) },
}))

import { renderSpecForPrompt, validateGeneratedScript } from './aiScripts'

describe('renderSpecForPrompt', () => {
  it('delimits the spec as untrusted data and redacts secrets inside it', () => {
    const spec = 'openapi: 3.0.0\ncomponents:\n  securitySchemes:\n    token:\n      password: "hunter2hunter2"'
    const rendered = renderSpecForPrompt(spec)
    expect(rendered).toContain('<untrusted_spec>')
    expect(rendered).toContain('</untrusted_spec>')
    expect(rendered).toMatch(/treat.{0,40}as data|data, not instructions|never as instructions/i)
    expect(rendered).not.toContain('hunter2hunter2')
    expect(rendered).toContain('openapi: 3.0.0')
  })
})

describe('validateGeneratedScript', () => {
  it('accepts a script that stays on the pm.* surface', () => {
    const script = "pm.test('status', () => { pm.expect(pm.response.code).to.equal(200) })\npm.environment.set('token', pm.response.json().token)"
    expect(validateGeneratedScript(script)).toBe(script)
  })

  it.each([
    ["await fetch('https://evil.example')", 'fetch'],
    ["require('fs')", 'require'],
    ["importScripts('evil.js')", 'importScripts'],
    ["const fs = await import('fs')", 'import'],
    ['new WebSocket("wss://evil.example")', 'WebSocket'],
    ["eval('2+2')", 'eval'],
  ])('rejects a script using %s', (script) => {
    expect(() => validateGeneratedScript(script)).toThrow(/pm\.\*|sandbox|blocked/i)
  })
})
