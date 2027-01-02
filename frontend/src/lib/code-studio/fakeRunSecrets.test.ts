import { describe, expect, it } from 'vitest'
import { createAIRedactor } from '@/lib/aiRedaction'
import { buildInputsPrompt, buildTracePrompt } from './fakeRunPrompt'
import { redactHttp, redactInputs, redactKnown, redactNamed, redactText, secretsIn, type FakeRunRedact } from './fakeRunRedact'
import type { FakeRunContext, HttpInput } from './fakeRunTypes'

/** Un redattore di Fake Run che non conosce ancora nessun segreto. */
const unawareRedactor = () => {
  const { redact, restore } = createAIRedactor()
  return { redact: redactKnown(redact, []), restore }
}

const SECRET = 'correct horse+9'
const context: FakeRunContext = { language: 'go', target: { path: 'a.go', name: 'F', startLine: 1, code: 'func F() {}' }, called: [], declared: [], unread: [] }
const WORDS = ['secret', 'password', 'token', 'ADOMNIA', 'REDACTED']

describe('known words equal to key names', () => {
  it.each([...WORDS.map((word) => [word]), WORDS])('never leave the secret next to them in clear: %s', (...words) => {
    const redactor = createAIRedactor()
    const redact = redactKnown(redactor.redact, words)
    for (const name of ['secret', 'password', 'token']) {
      const sent = [
        redactNamed(redact, name, 'hunter9999'), redactNamed(redact, name, '"hunter9999"'), redactText(redact, `${name}: hunter9999`),
        redactText(redact, `so ${name} = "hunter9999", then`), redact(`${name} = hunter9999`),
        redactHttp(redact, { method: 'GET', path: `/?${name}=hunter9999`, headers: { [name]: 'hunter9999' }, body: `{"${name}":"hunter9999"}` }),
      ]
      expect(JSON.stringify(sent)).not.toMatch(/hunter|EDACTED_\d+ = /)
      expect(redactor.restore(String(sent[0]))).toBe('hunter9999')
    }
  })

  it('hide a known secret that starts where a value is found', () =>
    expect(redactText(redactKnown(createAIRedactor().redact, ['correct horse']), 'use password: correct horse now')).not.toMatch(/correct|horse/))
})

describe('every string the user or the AI wrote', () => {
  const http: HttpInput = { method: 'GET', path: '/a', headers: { Accept: 'json' }, body: '' }
  const input = { name: 'a', type: 'int', value: '1' }
  const cases: [string, (redact: FakeRunRedact, text: string) => { system: string; user: string }][] = [
    ['description', (redact, text) => buildInputsPrompt(context, redactText(redact, text), false)],
    ...(['name', 'type', 'value'] as const).map((field): typeof cases[number] => [`input ${field}`, (redact, text) => buildTracePrompt(context, redactInputs(redact, [{ ...input, [field]: text }]))]),
    ...(['method', 'path', 'body'] as const).map((field): typeof cases[number] => [`http ${field}`, (redact, text) => buildTracePrompt(context, redactHttp(redact, { ...http, [field]: text }))]),
    ['header name', (redact, text) => buildTracePrompt(context, redactHttp(redact, { ...http, headers: { [text]: 'x' } }))],
    ['header value', (redact, text) => buildTracePrompt(context, redactHttp(redact, { ...http, headers: { Accept: text } }))],
  ]
  it.each(cases)('hides a known secret in: %s', (_field, prompt) => {
    for (const text of [SECRET, `before ${SECRET} after`, `"${SECRET}"`, `x=${SECRET}&y=1`]) {
      const sent = prompt(redactKnown(createAIRedactor().redact, [SECRET, 'secret']), text)
      expect(sent.system + sent.user).not.toMatch(/correct|horse/)
    }
  })

  it('remembers a secret that came back as a type', () => {
    const redactor = createAIRedactor()
    expect(secretsIn(redactor.redact('password: hunter2222'), redactor.restore, { code: '', written: 'password: hunter2222' })).toEqual(['hunter2222'])
  })
})

describe('request secrets', () => {
  it.each([
    'check the signature: s3cr3t please', 'with sig=s3cr3t and auth: s3cr3t', 'x-signature: s3cr3t', '{"n":1,"x-hub-signature-256":"s3cr3t","sig":"s3cr3t"}',
    `curl -u ada:s3cr3t -H 'X-Hub-Signature-256: sha256=s3cr3t' "https://ada:s3cr3t@host/a?sig=s3cr3t"`, `-H "Cookie: theme=dark; sid=s3cr3t; mine=s3cr3t"`,
  ])('are hidden in %s', (text) => {
    const http = { method: 'POST', path: '/', headers: { 'X-Hub-Signature-256': 's3cr3t' }, body: text }
    const { redact, restore } = unawareRedactor()
    expect(redactText(redact, text)).not.toContain('s3cr3t')
    expect(restore(redactText(redact, text))).toBe(text)
    expect(JSON.stringify(redactHttp(redact, http))).not.toContain('s3cr3t')
  })

  it('leave code redaction as it was', () => expect(createAIRedactor().redact('x; sig = compute(a)')).toBe('x; sig = compute(a)'))
})

it('takes a name as a counter only at a word boundary', () => {
  const { redact } = unawareRedactor()
  for (const name of ['numericPassword', 'mintToken', 'secretMessage', 'countessSecret', 'passwordstorage']) expect(redactNamed(redact, name, '12345678')).not.toContain('1234')
  for (const name of ['maxTokens', 'MAX_TOKENS', 'max_token', 'tokens', 'token_count', 'passwordLength', 'secretTTL']) expect(redactNamed(redact, name, '5')).toBe('5')
})
