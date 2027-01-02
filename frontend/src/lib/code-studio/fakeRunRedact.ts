/** Segreti della simulazione: nascosti in ciò che parte, rimessi solo in ciò che l'utente vede. */
import { PRIVATE_KEY_BLOCK, isSecretName } from '@/lib/aiRedaction'
import type { FakeRunContext, FakeRunInput, FakeRunSource, FakeRunTrace, HttpInput } from './fakeRunTypes'

type Convert = (text: string) => string
/** redact di createAIRedactor, da solo o con i segreti già noti di redactKnown. */
type Redact = Convert & { hide?: Convert; known?: RegExp }
type Span = [start: number, end: number]

// Valori che non rivelano nulla: nasconderli cambierebbe la simulazione.
const PLAIN_VALUE = /^\s*(?:nil|null|None|undefined|[Tt]rue|[Ff]alse|""|''|``)?\s*$/
const NUMBER = /^\s*[+-]?\d[\d_.]*\s*$/
// maxTokens, passwordLength: contano o misurano un segreto, non lo contengono.
const COUNTS_FIRST = new Set(['max', 'min', 'num', 'count', 'total'])
const COUNTS_LAST = new Set(['tokens', 'length', 'len', 'count', 'limit', 'size', 'index', 'ttl', 'expiry', 'age', 'attempts', 'budget'])
// Nomi che nei dati di una richiesta indicano una credenziale; nel codice sono troppo comuni.
const REQUEST_SECRET = /(?:^|[-_.])(?:sig|auth|sid|session)(?:$|[-_.])|signature/i
const MIN_KNOWN_LENGTH = 4

const isRequestSecret = (name: string): boolean => isSecretName(name) || REQUEST_SECRET.test(name)

function isCounter(name: string): boolean {
  const words = name.replace(/([a-z\d])([A-Z])/g, '$1_$2').toLowerCase().split(/[_-]+/).filter(Boolean)
  return COUNTS_FIRST.has(words[0]) || COUNTS_LAST.has(words[words.length - 1])
}

const isHarmless = (name: string, value: string): boolean => PLAIN_VALUE.test(value) || (NUMBER.test(value) && isCounter(name))

/** Nasconde proprio questo testo. Senza un redattore vero non si potrebbe rimettere, ma non esce. */
const hide = (redact: Redact, text: string): string => (redact.hide ? redact.hide(text) : '[hidden]')

/** Una chiave su più righe diventa un solo segnaposto: le righe vuote tengono validi i numeri di riga. */
function redactCode(redact: Redact, code: string): string {
  return redact(code.replace(PRIVATE_KEY_BLOCK, (block) => hide(redact, block) + '\n'.repeat(block.split('\n').length - 1)))
}

const LABEL_END = /\\?["'`]?[ \t]{0,20}(?::=|=(?!=)|:(?!:)|\bis\b)/y

/** Dove compaiono i segreti già noti. Uno uguale al nome di un campo, come "password", lì è solo il nome: serve a riconoscere il valore. */
function knownSpans(text: string, known: RegExp | undefined): Span[] {
  if (!known) return []
  return [...text.matchAll(known)].flatMap((match): Span[] => {
    const end = match.index + match[0].length
    LABEL_END.lastIndex = end
    const skip = match[1] !== undefined || (isRequestSecret(match[0]) && /^[\w-]+$/.test(match[0]) && LABEL_END.test(text))
    return skip ? [] : [[match.index, end]]
  })
}

const KEY = /([\w.~%[\]-]{1,80})\\?["'`]?[ \t]{0,20}(:=|=(?!=)|:(?!:)|\bis\b)[ \t]{0,20}/g
// Tra virgolette, anche con la barra davanti del JSON dentro una stringa; oppure nudo fino a uno spazio o a un separatore.
const QUOTED_VALUE = /\\(["'])[^"'\\\n]+\\\1|(["'`])(?:\\.|(?!\2)[^\\\n])+\2/y
// Anche "Bearer x" e i cookie "a=1; b=2".
const BARE_VALUE = /(?![({[])(?:(?:Bearer|Basic|Digest|Token)[ \t]+)?(?:[^\s,;&"'`}\]]|[,;](?=[^\s"'{}[\]]))+(?:;[ \t]*[\w.-]+=[^\s;"'`]*)*/iy

function valueAt(text: string, index: number): string {
  for (const pattern of [QUOTED_VALUE, BARE_VALUE]) {
    pattern.lastIndex = index
    const match = pattern.exec(text)
    if (match) return match[0]
  }
  return ''
}

/** I segreti in mezzo a una riga: "entra con password: x", '{"user":"Ada","password":1234}'. Troppo avido per il codice. */
function inlineSpans(text: string): Span[] {
  const spans: Span[] = []
  KEY.lastIndex = 0
  for (let match = KEY.exec(text); match; match = KEY.exec(text)) {
    const [, name, separator] = match
    const start = KEY.lastIndex
    const value = isRequestSecret(name) ? valueAt(text, start) : ''
    // "the token is expired" è una frase, "the password is hunter2" no.
    if (!value || (separator === 'is' && !/\d/.test(value))) continue
    const quote = /^\\?["'`]/.exec(value)?.[0].length ?? 0
    const inner = value.slice(quote, value.length - quote)
    if (!isHarmless(name, inner)) spans.push([start + quote, start + quote + inner.length])
    KEY.lastIndex = start + value.length
  }
  return spans
}

// "?sig=…", "user=a&password=…"; https://ada:password@host; curl -u ada:password.
const PARAMETER = /(?:^|[?&])([\w.~%[\]-]+)=([^&#\s"'`)]*)/g
const USER_PASSWORD = [/:\/\/[^\s:@/"'`]{1,200}:([^\s@/"'`]{1,200})@/g, /(?:^|\s)(?:-u|--user)[ =]{0,5}["']?[^\s:"']{1,200}:([^\s"']+)/g]

function parameterSpans(text: string): Span[] {
  const last = (match: RegExpExecArray, value: string, after = 0): Span => [match.index + match[0].length - after - value.length, match.index + match[0].length - after]
  return [
    ...[...text.matchAll(PARAMETER)].filter(([, name, value]) => isRequestSecret(name) && !isHarmless(name, value)).map((match) => last(match, match[2])),
    ...[...text.matchAll(USER_PASSWORD[0])].map((match) => last(match, match[1], 1)),
    ...[...text.matchAll(USER_PASSWORD[1])].map((match) => last(match, match[1])),
  ]
}

/** Nasconde gli intervalli; quelli che si toccano diventano uno solo, così non resta fuori la metà di un segreto. */
function hideSpans(redact: Redact, text: string, spans: Span[]): string {
  const merged: Span[] = []
  for (const [start, end] of [...spans].sort((a, b) => a[0] - b[0])) {
    const previous = merged[merged.length - 1]
    if (previous && start < previous[1]) previous[1] = Math.max(previous[1], end)
    else merged.push([start, end])
  }
  let result = ''
  let copied = 0
  for (const [start, end] of merged) {
    result += text.slice(copied, start) + hide(redact, text.slice(start, end))
    copied = end
  }
  return result + text.slice(copied)
}

/** Testo scritto dall'utente e dati di una richiesta, dove i segreti stanno anche in mezzo alla riga. */
export function redactText(redact: Redact, text: string): string {
  return redact(hideSpans(redact, text, [...knownSpans(text, redact.known), ...inlineSpans(text), ...parameterSpans(text)]))
}

/** Il valore da solo non dice di essere una password: lo dice il nome. Le virgolette restano fuori dal segnaposto. */
export function redactNamed(redact: Redact, name: string, value: string, isSecret = isSecretName): string {
  if (!isSecret(name) || isHarmless(name, value)) return redactText(redact, value)
  return redact(value.split('\n').map((line) => {
    const [, before, secret, after] = /^([\s"'`=:]*)(.*?)(["'`]?\s*)$/.exec(line) ?? ['', '', line, '']
    return before + hide(redact, secret) + after
  }).join('\n'))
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
export function redactKnown(redact: Redact, secrets: readonly string[]): Redact {
  const words = secrets.filter((secret) => secret.length >= MIN_KNOWN_LENGTH).sort((a, b) => b.length - a.length).map((secret) => {
    const escaped = secret.replace(/[.*+?^${}()|[\]\\]/g, String.raw`\$&`)
    return `${/^\w/.test(secret) ? String.raw`(?<!\w)` : ''}${escaped}${/\w$/.test(secret) ? String.raw`(?!\w)` : ''}`
  })
  if (words.length === 0) return redact
  const known = new RegExp(`(ADOMNIA_REDACTED_\\d+)|${words.join('|')}`, 'g')
  return Object.assign((text: string) => redact(hideSpans(redact, text, knownSpans(text, known))), { hide: redact.hide, known })
}

export function redactContext(redact: Redact, context: FakeRunContext): FakeRunContext {
  const source = (item: FakeRunSource): FakeRunSource => ({ ...item, code: redactCode(redact, item.code) })
  return { ...context, target: source(context.target), called: context.called.map((item) => source(item)) }
}

/** Ogni testo passa da redact, anche nomi e tipi: possono venire dall'AI. */
export function redactInputs(redact: Redact, inputs: FakeRunInput[]): FakeRunInput[] {
  return inputs.map(({ name, type, value }) => ({ name: redact(name), type: redact(type), value: redactNamed(redact, name, value) }))
}

export function redactHttp(redact: Redact, { method, path, headers, body }: HttpInput): HttpInput {
  return {
    method: redact(method),
    path: redactText(redact, path),
    headers: Object.fromEntries(Object.entries(headers).map(([name, value]) => [redact(name), redactNamed(redact, name, value, isRequestSecret)])),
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
