/** Segreti della simulazione: nascosti in ciò che parte, rimessi solo in ciò che l'utente vede. */
import { PRIVATE_KEY_BLOCK, isSecretName } from '@/lib/aiRedaction'
import type { FakeRunContext, FakeRunInput, FakeRunSource, FakeRunTrace, HttpInput } from './fakeRunTypes'

type Convert = (text: string) => string

// Valori che non rivelano nulla: nasconderli cambierebbe la simulazione.
const PLAIN_VALUE = /^\s*(?:nil|null|None|undefined|[Tt]rue|[Ff]alse|""|''|``)?\s*$/
const NUMBER = /^\s*[+-]?\d[\d_.]*\s*$/
// maxTokens, passwordLength: contano o misurano un segreto, non lo contengono.
const COUNTER_NAME = /^(?:max|min|num|count|total)|(?:tokens|length|len|count|limit|size|index|ttl|expiry|age|attempts|budget)$/i
// Nomi che solo in una richiesta indicano una credenziale.
const REQUEST_SECRET = /(?:^|[-_.])(?:sig|auth|sid|session)(?:$|[-_.])|signature$/i
const MIN_KNOWN_LENGTH = 4

const isRequestSecret = (name: string): boolean => isSecretName(name) || REQUEST_SECRET.test(name)

/** Una chiave su più righe diventa un solo segnaposto: le righe vuote tengono validi i numeri di riga. */
function redactCode(redact: Convert, code: string): string {
  return redact(code.replace(PRIVATE_KEY_BLOCK, (block) => redact(block) + '\n'.repeat(block.split('\n').length - 1)))
}

/** Nasconde un valore intero, riga per riga. Le virgolette restano fuori dal segnaposto. */
function hide(redact: Convert, value: string): string {
  const key = 'secret = '
  return redact(value).split('\n').map((line) => {
    const [, before, secret, after] = /^([\s"'`=:]*)(.*?)(["'`]?\s*)$/.exec(line) ?? ['', '', line, '']
    return secret ? before + redact(key + secret).slice(key.length) + after : line
  }).join('\n')
}

/** Il valore da solo non dice di essere una password: lo dice il nome. */
export function redactNamed(redact: Convert, name: string, value: string, isSecret = isSecretName): string {
  const harmless = PLAIN_VALUE.test(value) || (NUMBER.test(value) && COUNTER_NAME.test(name))
  return isSecret(name) && !harmless ? hide(redact, value) : redact(value)
}

const KEY = /([\w.~%[\]-]{1,80})\\?["'`]?[ \t]{0,20}(:=|=(?!=)|:(?!:)|\bis\b)[ \t]{0,20}/g
// Tra virgolette, anche con la barra davanti del JSON dentro una stringa; oppure nudo fino a uno spazio o a un separatore.
const QUOTED_VALUE = /\\(["'])[^"'\\\n]+\\\1|(["'`])(?:\\.|(?!\2)[^\\\n])+\2/y
const BARE_VALUE = /(?![({[])(?:(?:Bearer|Basic|Digest|Token)[ \t]+)?(?:[^\s,;&"'`}\]]|[,;](?=[^\s"'{}[\]]))+/iy

function valueAt(text: string, index: number): string {
  for (const pattern of [QUOTED_VALUE, BARE_VALUE]) {
    pattern.lastIndex = index
    const match = pattern.exec(text)
    if (match) return match[0]
  }
  return ''
}

/** I segreti in mezzo a una riga: "entra con password: x", '{"user":"Ada","password":1234}'. Troppo avido per il codice. */
function redactInline(redact: Convert, text: string): string {
  let result = ''
  let copied = 0
  KEY.lastIndex = 0
  for (let match = KEY.exec(text); match; match = KEY.exec(text)) {
    const [, name, separator] = match
    const start = KEY.lastIndex
    const value = isSecretName(name) ? valueAt(text, start) : ''
    // "the token is expired" è una frase, "the password is hunter2" no.
    if (!value || (separator === 'is' && !/\d/.test(value))) continue
    const [, open, inner, close] = /^(\\?["'`])([\s\S]*?)(\\?["'`])$/.exec(value) ?? ['', '', value, '']
    result += text.slice(copied, start) + open + redactNamed(redact, name, inner) + close
    copied = start + value.length
    KEY.lastIndex = copied
  }
  return result + text.slice(copied)
}

/** Parametri di query o di un form: "?sig=…", "user=a&password=…". */
const redactParameters = (redact: Convert, text: string): string =>
  text.replace(/(^|[?&])([\w.~%[\]-]+)=([^&#\s"'`)]*)/g, (_match, before: string, name: string, value: string) => `${before}${name}=${redactNamed(redact, name, value, isRequestSecret)}`)

/** Testo scritto dall'utente e dati di una richiesta, dove i segreti stanno anche in mezzo alla riga. */
export function redactText(redact: Convert, text: string): string {
  return redact(redactInline(redact, redactParameters(redact, text)))
}

// Un'espressione di solo codice: "string", "getToken(ctx)", "string | null".
const CODE_ONLY = /^(?:[A-Za-z_$][\w$.]*\([\s\S]*\)[;,]?|(?:[^\d\W]|[\s.|[\]*<>,;:(){}?&$])+|\W*(?:u?int|float)\d+\W*)$/

/**
 * I segreti che tornano in chiaro in text, da nascondere anche nelle richieste dopo: una volta dentro un valore,
 * da soli non si riconoscono più. Non un tipo o una chiamata che il redattore ha preso per un segreto: contano
 * solo i letterali del codice e ciò che ha scritto l'utente.
 */
export function secretsIn(text: string, restore: Convert, { code, written }: { code: string; written: string }): string[] {
  const shown = [...new Set(text.match(/ADOMNIA_REDACTED_\d+/g))].map((placeholder) => restore(placeholder))
  return shown.filter((secret) => secret.length >= MIN_KNOWN_LENGTH && !secret.startsWith('ADOMNIA_REDACTED_')
    && (written.includes(secret) || ['"', "'", '`'].some((quote) => code.includes(quote + secret + quote)) || !CODE_ONLY.test(secret)))
}

/** redact che nasconde anche i segreti già incontrati, dove compaiono come parole intere. Un solo passaggio, che non tocca i segnaposto. */
export function redactKnown(redact: Convert, secrets: readonly string[]): Convert {
  const words = secrets.filter((secret) => secret.length >= MIN_KNOWN_LENGTH).sort((a, b) => b.length - a.length).map((secret) => {
    const escaped = secret.replace(/[.*+?^${}()|[\]\\]/g, String.raw`\$&`)
    return `${/^\w/.test(secret) ? String.raw`(?<!\w)` : ''}${escaped}${/\w$/.test(secret) ? String.raw`(?!\w)` : ''}`
  })
  if (words.length === 0) return redact
  const known = new RegExp(`(ADOMNIA_REDACTED_\\d+)|${words.join('|')}`, 'g')
  return (text) => redact(text.replace(known, (match, placeholder?: string) => placeholder ?? hide(redact, match)))
}

export function redactContext(redact: Convert, context: FakeRunContext): FakeRunContext {
  const source = (item: FakeRunSource): FakeRunSource => ({ ...item, code: redactCode(redact, item.code) })
  return { ...context, target: source(context.target), called: context.called.map((item) => source(item)) }
}

export function redactInputs(redact: Convert, inputs: FakeRunInput[]): FakeRunInput[] {
  return inputs.map(({ name, type, value }) => ({ name, type, value: redactNamed(redact, name, redactText(redact, value)) }))
}

export function redactHttp(redact: Convert, { method, path, headers, body }: HttpInput): HttpInput {
  return {
    method,
    path: redactText(redact, path),
    headers: Object.fromEntries(Object.entries(headers).map(([name, value]) => [name, redactNamed(redact, name, redactText(redact, value), isRequestSecret)])),
    body: redactText(redact, body),
  }
}

export function restoreHttp(restore: Convert, { method, path, headers, body }: HttpInput): HttpInput {
  return { method, path: restore(path), headers: Object.fromEntries(Object.entries(headers).map(([name, value]) => [name, restore(value)])), body: restore(body) }
}

export function restoreTrace(restore: Convert, trace: FakeRunTrace): FakeRunTrace {
  return {
    steps: trace.steps.map((step) => ({
      ...step,
      note: restore(step.note),
      variables: step.variables.map(({ name, value }) => ({ name, value: restore(value) })),
    })),
    returns: trace.returns.map((value) => restore(value)),
    panic: trace.panic === null ? null : restore(trace.panic),
    assumptions: trace.assumptions.map((value) => restore(value)),
  }
}
