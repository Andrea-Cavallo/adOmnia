import { expect, it } from 'vitest'
import { createAIRedactor } from '@/lib/aiRedaction'
import { redactContext, redactHttp, redactInputs, redactNamed, restoreHttp } from './fakeRunRedact'

it('hides a value because of its name, and restores it', () => {
  const { redact, restore } = createAIRedactor()
  for (const value of ['"hunter2222"', '"hun\\"ter"', '[]byte("hunter")', '`hunter\nsecond`', 'hunter']) {
    const sent = redactNamed(redact, 'dbPassword', value)
    expect(sent).not.toMatch(/hunter|hun\\|second/)
    expect(restore(sent)).toBe(value)
  }
  for (const value of ['nil', '""', '']) expect(redactNamed(redact, 'token', value)).toBe(value)
  expect(redactNamed(redact, 'customer', '"Ada"')).toBe('"Ada"')
  expect(redactInputs(redact, [{ name: 'password', type: 'string', value: '"hunter"' }])[0].value).toContain('ADOMNIA_REDACTED_')
})

it('hides the secrets of a request', () => {
  const { redact, restore } = createAIRedactor()
  const http = { method: 'POST', path: '/pay?id=7&api_key=s3cr3t', headers: { Authorization: 'Bearer s3cr3t', Cookie: 'sid=s3cr3t', 'X-Api-Key': 's3cr3t', Accept: 'json' }, body: '{"password":"s3cr3t","user":"Ada"}' }
  const sent = redactHttp(redact, http)
  expect(JSON.stringify(sent)).not.toContain('s3cr3t')
  expect(JSON.stringify(sent)).toContain('Ada')
  expect(sent.path).toMatch(/^\/pay\?id=7&api_key=/)
  expect(restoreHttp(restore, sent)).toEqual(http)
  expect(redactHttp(redact, { ...http, body: 'user=Ada&password=s3cr3t' }).body).toMatch(/^user=Ada&password=ADOMNIA_REDACTED_\d+$/)
})

it('keeps the line numbers after a secret on several lines', () => {
  const { redact } = createAIRedactor()
  const code = 'func F() {\n\tk := `-----BEGIN PRIVATE KEY-----\nMIIabc\n-----END PRIVATE KEY-----`\n\treturn k\n}'
  const source = { path: 'a.go', name: 'F', startLine: 1, code }
  const sent = redactContext(redact, { language: 'go', target: source, called: [source], unread: [] })
  for (const item of [sent.target, sent.called[0]]) {
    expect(item.code).not.toContain('MIIabc')
    expect(item.code.split('\n').indexOf('\treturn k')).toBe(4)
  }
})
