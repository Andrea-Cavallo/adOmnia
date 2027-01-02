import { describe, expect, it } from 'vitest'
import { createAIRedactor } from '@/lib/aiRedaction'
import { buildInputsPrompt, buildTracePrompt } from './fakeRunPrompt'
import { redactContext, redactHttp, redactInputs, redactKnown, redactText, restoreHttp, type FakeRunRedact } from './fakeRunRedact'
import type { FakeRunContext } from './fakeRunTypes'

const SECRETS = [
  'MyPassword123', 'token_9f8a7b', 'secret-abc123', 'hunter2222', "it's-s3cr3t", "'quoted9x", 'say"hi"9x', 'back\\slash9x', 'line\ns3cr3tz', 'tail9x\\', "mix'd\\\"9x",
  '$&$1$$9x', 'a+b/c=9x', 'x}y]z9x', 'x,y;z9x', 'caf\u00e9-9x',
]
const json = (text: string) => JSON.stringify(text).slice(1, -1)
const single = (text: string) => text.replace(/[\\']/g, String.raw`\$&`).replace(/\n/g, String.raw`\n`)

/** label: il testo dice da sé che lì c'è un segreto, quindi vale anche per uno mai visto. */
const TEMPLATES: { name: string; label: boolean; write: (secret: string) => string; skip?: RegExp }[] = [
  { name: 'JSON', label: true, write: (s) => JSON.stringify({ user: 'Ada', password: s, n: 1 }) },
  { name: 'JSON with a signature', label: true, write: (s) => JSON.stringify({ sig: s, list: [1] }) },
  { name: 'JSON escaped once', label: true, write: (s) => JSON.stringify(JSON.stringify({ password: s, n: 1 })) },
  { name: 'JSON escaped twice', label: true, write: (s) => JSON.stringify(JSON.stringify(JSON.stringify({ sig: s, n: 1 }))) },
  { name: 'single-quoted JSON', label: true, write: (s) => `{'password': '${single(s)}', 'n': 1}` },
  { name: 'single-quoted JSON in a string', label: true, write: (s) => `"${json(`{'password': '${single(s)}', 'n': 1}`)}"` },
  { name: 'JSON in a Go raw string', label: true, write: (s) => `f(\`${JSON.stringify({ password: s })}\`, 3)` },
  { name: 'curl header', label: true, write: (s) => `curl -H "X-Api-Key: ${json(s)}" http://localhost/a`, skip: /\n/ },
  { name: 'curl header in single quotes', label: true, write: (s) => `curl -H 'X-Signature: ${s.replace(/'/g, String.raw`'\''`)}' http://localhost/a`, skip: /\n/ },
  { name: 'encoded URL query', label: true, write: (s) => `GET /a?n=1&sig=${encodeURIComponent(s)}&m=2` },
  { name: 'raw URL query', label: true, write: (s) => `/a?token=${s}&m=2`, skip: /[\s&]/ },
  { name: 'query name', label: false, write: (s) => `/a?${encodeURIComponent(s)}=1` },
  { name: 'map key', label: false, write: (s) => `map[string]bool{"${json(s)}": true}` },
  { name: 'JSON key', label: false, write: (s) => JSON.stringify({ [s]: true }) },
  { name: 'sentence', label: false, write: (s) => `${s} is the value, Ada said` },
  { name: 'end of a sentence', label: false, write: (s) => `the value is ${s}` },
  { name: 'after an escape', label: false, write: (s) => `"a\\n${json(s)}"` },
]

/** Il segreto, in una qualunque delle scritture usate dai modelli, dopo che tutto il prompt è diventato testo. */
function expectHidden(prompt: string, secret: string): void {
  const forms = [secret, json(secret), json(json(secret)), json(json(json(secret))), single(secret), json(single(secret)), encodeURIComponent(secret)]
  for (const form of forms) expect(prompt).not.toContain(form)
  // Neanche la sua parte più riconoscibile.
  const core = /[\w]*(?:9x|s3cr3tz?|2222|123|9f8a7b)\b/.exec(secret)?.[0] ?? secret
  expect(prompt).not.toContain(core)
}

const context: FakeRunContext = { language: 'go', target: { path: 'a.go', name: 'F', startLine: 1, code: 'func F() {}' }, called: [], declared: [], unread: [] }
const inputsWith = (change: object) => [{ name: 'a', type: 'int', value: '1', ...change }]
const promptOf = (sent: Parameters<typeof buildTracePrompt>[1]) => buildTracePrompt(context, sent).user

/** Ogni testo in ogni posto da cui può uscire; restituisce i prompt e ciò che torna dopo restore. */
function everywhere(redact: FakeRunRedact, restore: (text: string) => string, text: string): { prompts: string[]; restored: string[] } {
  const description = redactText(redact, text)
  const value = redactInputs(redact, inputsWith({ value: text }))
  const body = redactHttp(redact, { method: 'POST', path: '/', headers: { Accept: text }, body: text })
  const back = restoreHttp(restore, body)
  return {
    prompts: [buildInputsPrompt(context, description, false).user, promptOf(value), promptOf(body)],
    restored: [restore(description), restore(value[0].value), back.body, back.headers.Accept],
  }
}

describe.each(TEMPLATES)('$name', ({ label, write, skip }) => {
  const secrets = SECRETS.filter((secret) => !skip?.test(secret))
  it.each(secrets)('hides the known secret %j', (secret) => {
    const redactor = createAIRedactor()
    const { prompts, restored } = everywhere(redactKnown(redactor.redact, [secret, 'password', 'token']), redactor.restore, write(secret))
    for (const prompt of prompts) expectHidden(prompt, secret)
    for (const text of restored) expect(text).toBe(write(secret))
  })

  if (label) it.each(secrets)('hides the secret %j, never seen before', (secret) => {
    const redactor = createAIRedactor()
    const { prompts, restored } = everywhere(redactKnown(redactor.redact, []), redactor.restore, write(secret))
    for (const prompt of prompts) expectHidden(prompt, secret)
    for (const text of restored) expect(text).toBe(write(secret))
  })
})

describe('whole fields', () => {
  it.each(SECRETS)('hides %j as a named value, a type, a name and a header', (secret) => {
    const { redact: unaware, restore: restoreNamed } = createAIRedactor()
    const named = { redact: redactKnown(unaware, []), restore: restoreNamed }
    for (const value of [secret, `"${json(secret)}"`]) {
      const sent = redactInputs(named.redact, inputsWith({ name: 'password', value }))
      expectHidden(promptOf(sent), secret)
      expect(named.restore(sent[0].value)).toBe(value)
    }
    const { redact: raw, restore } = createAIRedactor()
    const redact = redactKnown(raw, [secret])
    for (const field of ['name', 'type', 'value'] as const) {
      const sent = redactInputs(redact, inputsWith({ [field]: secret }))
      expectHidden(promptOf(sent), secret)
      expect(restore(sent[0][field])).toBe(secret)
    }
    for (const headers of [{ [secret]: 'x' }, { 'X-Api-Key': secret }]) expectHidden(promptOf(redactHttp(redact, { method: 'GET', path: '/', headers, body: '' })), secret)
  })
})

describe('a package variable or constant sent with the function', () => {
  // Solo segreti scrivibili tra virgolette Go: il codice si oscura come codice.
  const secrets = SECRETS.filter((secret) => !/[\n\\"]/.test(secret))
  it.each(secrets)('hides %j in every declaration', (secret) => {
    const redactor = createAIRedactor()
    const literal = JSON.stringify(secret)
    const declared = [
      `var apiToken = ${literal}`, `const DBPassword = ${literal}`, `var (\n\t// Used by Quote.\n\tclientSecret string = ${literal}\n\tretries = 3\n)`,
      `var jwtSecret = []byte(${literal})`, `var oldTokens = []string{\n\t"a", // one\n\t${literal},\n}`,
      `var defaults = Settings{\n\tUser: "ada",\n\tPassword: ${literal},\n}`, `type Login struct {\n\tToken string \`default:"x"\`\n}`,
    ].map((code, index) => ({ path: 'config.go', name: `D${index}`, startLine: 1, code }))
    const sent = redactContext(redactor.redact, { ...context, declared })
    for (const { user } of [buildInputsPrompt(sent, '', false), buildTracePrompt(sent, [])]) {
      expectHidden(user, secret)
      expect(user).toMatch(/Declaration: D0\nPath: config\.go/)
      expect(user).toContain('retries = 3')
    }
    expect(sent.declared.map(({ code }) => redactor.restore(code))).toEqual(declared.map(({ code }) => code))
  })
})

describe('a known word equal to a key name', () => {
  const redact = (text: string) => redactText(redactKnown(createAIRedactor().redact, ['password', 'secret']), text)
  it('stays only as a label', () => {
    expect(redact('password: x9')).toMatch(/^password: ADOMNIA_REDACTED_\d+$/)
    expect(redact('say password now')).toMatch(/^say ADOMNIA_REDACTED_\d+ now$/)
  })
})

it('keeps what follows a clear closing quote', () => {
  const redact = redactKnown(createAIRedactor().redact, [])
  expect(redactText(redact, String.raw`"{\"password\":\"abc9\",\"user\":\"Ada\"}"`)).toMatch(/^"\{\\"password\\":\\"ADOMNIA_REDACTED_1\\",\\"user\\":\\"Ada\\"\}"$/)
  expect(redactText(redact, String.raw`"{\"url\":\"/a?sig=abc9\",\"n\":1}"`)).toMatch(/sig=ADOMNIA_REDACTED_\d+\\",\\"n\\":1}"$/)
  expect(redactText(redact, `{'password': 'abc9', 'user': 'Ada'}`)).toMatch(/', 'user': 'Ada'\}$/)
})
