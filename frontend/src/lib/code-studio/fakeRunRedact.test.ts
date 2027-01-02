import { describe, expect, it } from 'vitest'
import { createAIRedactor } from '@/lib/aiRedaction'
import { redactContext, redactHttp, redactInputs, redactKnown, redactNamed, redactText, restoreHttp, secretsIn } from './fakeRunRedact'

/** Un redattore di Fake Run che non conosce ancora nessun segreto. */
const unawareRedactor = () => {
  const { redact, restore } = createAIRedactor()
  return { redact: redactKnown(redact, []), restore }
}

it('hides a value because of its name, and restores it', () => {
  const { redact, restore } = unawareRedactor()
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
  const { redact, restore } = unawareRedactor()
  const http = { method: 'POST', path: '/pay?id=7&api_key=s3cr3t', headers: { Authorization: 'Bearer s3cr3t', Cookie: 'sid=s3cr3t', 'X-Api-Key': 's3cr3t', Accept: 'json' }, body: '{"password":"s3cr3t","user":"Ada"}' }
  const sent = redactHttp(redact, http)
  expect(JSON.stringify(sent)).not.toContain('s3cr3t')
  expect(JSON.stringify(sent)).toContain('Ada')
  expect(sent.path).toMatch(/^\/pay\?id=7&api_key=/)
  expect(restoreHttp(restore, sent)).toEqual(http)
  expect(redactHttp(redact, { ...http, body: 'user=Ada&password=s3cr3t' }).body).toMatch(/^user=Ada&password=ADOMNIA_REDACTED_\d+$/)
})

it('keeps the line numbers after a secret on several lines', () => {
  const { redact } = unawareRedactor()
  const code = 'func F() {\n\tk := `-----BEGIN PRIVATE KEY-----\nMIIabc\n-----END PRIVATE KEY-----`\n\treturn k\n}'
  const source = { path: 'a.go', name: 'F', startLine: 1, code }
  const sent = redactContext(redact, { language: 'go', target: source, called: [source], declared: [], unread: [] })
  for (const item of [sent.target, sent.called[0]]) {
    expect(item.code).not.toContain('MIIabc')
    expect(item.code.split('\n').indexOf('\treturn k')).toBe(4)
  }
})

describe('known secrets', () => {
  const known = (secrets: string[], text: string) => {
    const redactor = createAIRedactor()
    const sent = redactKnown(redactor.redact, secrets)(text)
    return { sent, restored: redactor.restore(sent) }
  }

  it('hides them in one pass, also inside a longer token, without touching placeholders', () => {
    const text = 'f("hunter2222", hunter22223) REDACTED ADOMNIA_REDACTED_7 2222'
    const { sent, restored } = known(['REDACTED', 'hunter2222', '2222', 'ADOMNIA'], text)
    expect(sent).not.toContain('hunter')
    expect(sent).toContain('ADOMNIA_REDACTED_7')
    expect(sent).not.toMatch(/"hunter2222"| REDACTED | 2222$/)
    expect(restored).toBe(text)
  })

  it('ignores short secrets', () => expect(known(['a', '12'], 'a + 12').sent).toBe('a + 12'))

  it('remembers literals and what the user wrote, not identifiers taken by mistake', () => {
    const redactor = createAIRedactor()
    const code = 'password: string\ntoken := getToken(ctx)\nsecret := "swordfish"\npassword: hunter2222'
    const answer = `${redactor.redact(code)}\n${redactor.redact('password: opensesame')} ADOMNIA_REDACTED_99`
    // L'ordine non conta: qui è quello dei segnaposto nella risposta.
    expect(secretsIn(answer, redactor.restore, { code, written: 'password: opensesame' })).toEqual(['swordfish', 'hunter2222', 'opensesame'])
  })
})

describe('free text and request data', () => {
  it.each([
    ['Ada logs in with password: hunter2222, then pays', 'hunter2222', 'then pays'],
    ['{"user":"Ada","password":12345678,"n":1}', '12345678', '"n":1'],
    ['{\\"api_key\\":\\"s3cr3t x\\",\\"n\\":1}', 's3cr3t', 'n'],
    ['call it with Authorization: Bearer abc.def now', 'abc.def', 'now'],
    ['the password is hunter2 today', 'hunter2', 'today'],
    ['note: token=abc', 'abc', 'note'],
  ])('hides the secret inside %s', (text, secret, kept) => {
    const { redact, restore } = unawareRedactor()
    const sent = redactText(redact, text)
    expect(sent).not.toContain(secret)
    expect(sent).toContain(kept)
    expect(restore(sent)).toBe(text)
  })

  it.each(['The token is expired', 'with maxTokens: 5 and passwordRequired: true', 'the design: simple, author: Ada'])('leaves %s alone', (text) =>
    expect(redactText(unawareRedactor().redact, text)).toBe(text))

  it('hides signatures and auth parameters', () => {
    const { redact } = unawareRedactor()
    const sent = redactHttp(redact, { method: 'GET', path: '/a?sig=s3cr3t&auth=s3cr3t&design=flat', headers: { 'X-Signature': 's3cr3t' }, body: '' })
    expect(JSON.stringify(sent)).not.toContain('s3cr3t')
    expect(sent.path).toContain('design=flat')
  })

  it('leaves counters alone, not numeric credentials', () => {
    const { redact } = unawareRedactor()
    for (const name of ['maxTokens', 'tokens', 'tokenCount', 'passwordLength']) expect(redactNamed(redact, name, '5')).toBe('5')
    for (const name of ['password', 'accessToken', 'secret']) expect(redactNamed(redact, name, '12345678')).not.toContain('1234')
  })

  it('ends quickly on long odd text', () => {
    for (const text of ['token'.repeat(20_000), `password${' '.repeat(50_000)}`, 'a='.repeat(50_000), `password:"${'\\'.repeat(50_000)}`]) redactText(Object.assign((value: string) => value, { hide: () => 'x', known: null }), text)
  }, 1500)
})

it('hides what is assigned to a secret name, and only that', () => {
  const sent = (code: string, language = 'go') => redactContext(createAIRedactor().redact, { language, target: { path: 'a', name: 'a', startLine: 1, code }, called: [], declared: [], unread: [] }).target.code
  expect(sent('var s = Login{Password: "it\'s me", User: "adalovelace"}')).toBe('var s = Login{Password: "ADOMNIA_REDACTED_1", User: "adalovelace"}')
  expect(sent('const apiKey: string = "abcd1234"', 'typescript')).toBe('const apiKey: string = "ADOMNIA_REDACTED_1"')
  expect(sent('var secretPem = `line one\nline two`\nvar next = "plain"')).toBe('var secretPem = `ADOMNIA_REDACTED_1\n`\nvar next = "plain"')
  for (const code of ['var maxTokens = 4096', 'if token == "admin" {\n}', 'type T struct {\n\tName string `json:"name"`\n}']) expect(sent(code)).toBe(code)
})
