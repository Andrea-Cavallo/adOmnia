import { describe, expect, it } from 'vitest'
import { createAIRedactor } from './aiRedaction'

describe('createAIRedactor', () => {
  it('hides secrets in Go code and restores them in the AI answer', () => {
    const redactor = createAIRedactor()
    const source = [
      'const apiKey = "AKIAABCDEFGHIJKLMNOP"',
      'password := "hunter22"',
      'dsn := "postgres://app:s3cr3t@db:5432/app"',
      'token := "ghp_' + 'a'.repeat(36) + '"',
      'name := "gopher"',
    ].join('\n')
    const sent = redactor.redact(source)
    expect(sent).not.toMatch(/AKIA|hunter22|s3cr3t|ghp_/)
    expect(sent).toContain('postgres://app:ADOMNIA_REDACTED_')
    expect(sent).toContain('name := "gopher"')
    expect(redactor.count()).toBe(4)
    expect(redactor.restore(sent)).toBe(source)
  })

  it('shares placeholders across files and keeps unknown placeholders', () => {
    const redactor = createAIRedactor()
    const a = redactor.redact('secret := "same-value"')
    const b = redactor.redact('var clientSecret = "same-value"')
    expect(a.match(/ADOMNIA_REDACTED_\d+/)?.[0]).toBe(b.match(/ADOMNIA_REDACTED_\d+/)?.[0])
    expect(redactor.restore('x := ADOMNIA_REDACTED_99')).toBe('x := ADOMNIA_REDACTED_99')
  })

  it('restores a secret that contains another one', () => {
    const redactor = createAIRedactor()
    const source = 'token := login(password: "hunter22")'
    const sent = redactor.redact(source)
    expect(sent).not.toContain('hunter22')
    expect(redactor.restore(sent)).toBe(source)
  })

  it('does not blow up on placeholders written in the source', () => {
    const redactor = createAIRedactor()
    const source = ['token = first', ...Array.from({ length: 40 }, (_, index) => `token = ADOMNIA_REDACTED_${index + 1} ADOMNIA_REDACTED_${index + 1}`)].join('\n')
    const restored = redactor.restore(redactor.redact(source))
    expect(restored.length).toBeLessThan(200_000)
  }, 2000)

  it('ends quickly on a long run of key words', () => {
    const text = 'token'.repeat(2000)
    expect(createAIRedactor().redact(text)).toBe(text)
  }, 2000)

  it('redacts a whole PEM private key block', () => {
    const redactor = createAIRedactor()
    const pem = '-----BEGIN RSA PRIVATE KEY-----\nMIIabc\n-----END RSA PRIVATE KEY-----'
    expect(redactor.redact(`key := \`${pem}\``)).not.toContain('MIIabc')
  })

  it('redacts quoted JSON keys and unquoted .env/YAML values', () => {
    const redactor = createAIRedactor()
    const source = [
      '{"password": "json-secret", "host": "localhost"}',
      'PASSWORD=env-secret',
      'api_key: yaml-secret',
      'DATABASE_URL=postgres://user:dbpass@localhost/db',
      '{"name": "keep-me"}',
    ].join('\n')
    const sent = redactor.redact(source)
    expect(sent).not.toMatch(/json-secret|env-secret|yaml-secret|dbpass/)
    expect(sent).toContain('"host": "localhost"')
    expect(sent).toContain('{"name": "keep-me"}')
    expect(redactor.restore(sent)).toBe(source)
  })

  it.each([
    '// - PASSWORD=value-1', '// password: value-1', '# API_KEY=value-1', '#API_KEY=value-1', ' * token: value-1', '/** token: value-1',
    '- password: value-1', '* client_secret = value-1', '-- PASSWORD=value-1', '; password=value-1', '//! secret: value-1', '    # - authorization: value-1',
  ])('redacts a secret in a comment or a list: %s', (line) => {
    const redactor = createAIRedactor()
    const source = `before\n${line}\nafter`
    const sent = redactor.redact(source)
    expect(sent).toBe(source.replace('value-1', 'ADOMNIA_REDACTED_1'))
    expect(redactor.restore(sent)).toBe(source)
  })

  it.each([
    '// The token is checked before the order is saved.', '// see newToken(ctx) for the format', ' * @param token the session token', '# Password rules', '- tokenize the input',
    'if token == expected {', '// if token == expected, go on', '*token++', 'x := a - tokenCount', 'return token', 'a = b // token', '--tokens', 'func (t *token) String() string {',
  ])('leaves ordinary code and comments alone: %s', (line) => {
    const redactor = createAIRedactor()
    expect(redactor.redact(`before\n${line}\nafter`)).toBe(`before\n${line}\nafter`)
    expect(redactor.count()).toBe(0)
  })

  it.each(['#', '/', ';', '-', '*', '# ', '- ', '/*'])('stays fast on a long separator line made of %j', (mark) => {
    const line = mark.repeat(2000)
    const start = performance.now()
    expect(createAIRedactor().redact(`before\n${line}\nafter`)).toBe(`before\n${line}\nafter`)
    expect(performance.now() - start).toBeLessThan(1000)
  })

  it('keeps its placeholders when a text passes twice', () => {
    const redactor = createAIRedactor()
    const once = redactor.redact('PASSWORD=value-1')
    expect(redactor.redact(`- ${once}`)).toBe(`- ${once}`)
    expect(redactor.restore(once)).toBe('PASSWORD=value-1')
  })
})
