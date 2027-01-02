/** Segreti della simulazione: nascosti in ciò che parte, rimessi solo in ciò che l'utente vede. */
import { PRIVATE_KEY_BLOCK, isSecretName, type AIRedact } from '@/lib/aiRedaction'
import type { FakeRunContext, FakeRunInput, FakeRunSource, FakeRunTrace, HttpInput } from './fakeRunTypes'
import { maskText } from './signatureText'

type Convert = (text: string) => string
/** Il redattore di Fake Run, da redactKnown: nasconde un testo preciso e sa quali segreti si sono già visti. */
export type FakeRunRedact = AIRedact & { known: RegExp | null }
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

/** Un segreto su più righe diventa un solo segnaposto: le righe vuote tengono validi i numeri di riga. */
const hideLines = (redact: AIRedact, text: string): string => redact.hide(text) + '\n'.repeat(text.split('\n').length - 1)

// "apiKey string =", "var apiKey =", "apiKey: string =", "APIKey: …" in un elenco di campi.
const ASSIGNED = /(?<![\w$])([\w$]+)(?:(?:[ \t]+|[ \t]*:[ \t]*)([\w$.*[\]<>|]+))?[ \t]*(:=|=(?![=>])|:(?!:))/g
const STRING = /"((?:\\.|[^"\\\n])*)"|'((?:\\.|[^'\\\n])*)'|`([^`]*)`/g

/** Fine dell'espressione che comincia a start: la riga, la parentesi che chiude, o per un campo la virgola. */
function expressionEnd(masked: string, start: number, field: boolean): number {
  let depth = 0
  for (let index = start; index < masked.length; index++) {
    const char = masked[index]
    if ('([{'.includes(char)) depth++
    else if (')]}'.includes(char)) depth--
    if (depth < 0 || (depth === 0 && (char === '\n' || (field && char === ',')))) return index
  }
  return masked.length
}

/** Le stringhe assegnate a un nome che indica un segreto, anche con un tipo, in una conversione o in un elenco: []byte("…"). */
function assignedSpans(code: string, language: string): Span[] {
  const { plain, masked } = maskText(code, language)
  return [...masked.matchAll(ASSIGNED)].flatMap((match): Span[] => {
    const name = [match[1], match[2]].find((word) => word && isSecretName(word))
    if (!name) return []
    const start = match.index + match[0].length
    return [...plain.slice(start, expressionEnd(masked, start, match[3] === ':')).matchAll(STRING)].flatMap((literal): Span[] => {
      const length = literal[0].length - 2
      return length < MIN_KNOWN_LENGTH || isHarmless(name, literal[0].slice(1, -1)) ? [] : [[start + literal.index + 1, start + literal.index + 1 + length]]
    })
  })
}

function redactCode(redact: AIRedact, code: string, language: string): string {
  const hidden = hideSpans((text) => hideLines(redact, text), code, assignedSpans(code, language))
  return redact(hidden.replace(PRIVATE_KEY_BLOCK, (block) => hideLines(redact, block)))
}

// Un segreto noto uguale a una di queste parole, usata come etichetta, è solo il nome del campo. Tutto il resto si nasconde.
const LABELS = new Set(['password', 'passwd', 'passphrase', 'secret', 'token', 'apikey', 'api_key', 'api-key', 'authorization', 'cookie', 'credential', 'signature', 'auth', 'session'])
const LABEL_END = /\\{0,15}["'`]?[ \t]{0,20}(?::=|=(?!=)|:(?!:))/y

/** Dove compaiono i segreti già noti. Il gruppo 1 è un segnaposto già messo. */
function knownSpans(text: string, known: RegExp | null): Span[] {
  if (!known) return []
  return [...text.matchAll(known)].flatMap((match): Span[] => {
    const end = match.index + match[0].length
    LABEL_END.lastIndex = end
    return match[1] !== undefined || (LABELS.has(match[0].toLowerCase()) && LABEL_END.test(text)) ? [] : [[match.index, end]]
  })
}

const KEY = /([\w.~%[\]-]{1,80})\\{0,15}["'`]?[ \t]{0,20}(:=|=(?!=)|:(?!:)|\bis\b)[ \t]{0,20}/g
// Dopo una virgoletta che chiude davvero: quella di "it's" è seguita da altro testo.
const CLOSED = String.raw`(?=[\s,;:.()}\]&|+<>"'\`\\]|$)`
const OPEN_QUOTE = /(\\{0,15})(["'`])/y
const ANY_QUOTE = new RegExp(String.raw`(?<!\\)(\\*)(["'\`])${CLOSED}|\n`, 'g')
// Nudo, fino a uno spazio, a un separatore o a una virgoletta che chiude. Anche "Bearer x" e i cookie "a=1; b=2".
// Dopo i due punti di un header anche & ne fa parte.
const bareValue = (more: string) => new RegExp(String.raw`(?![({[])(?:(?:Bearer|Basic|Digest|Token)[ \t]+)?`
  + String.raw`(?:[^\s,;&"'\`}\]\\]|[,;${more}](?=[^\s"'{}[\]])|[}\]](?=\w)|'\\''|\\+(?![\\"'\`])|\\*["'\`](?!${CLOSED}))+(?:;[ \t]*[\w.-]+=[^\s;"'\`]*)*`, 'iy')
const BARE_VALUE = bareValue('')
const HEADER_VALUE = bareValue('&')

/**
 * Dove finisce un valore tra virgolette, aperto con level barre davanti: 0, 1 nel JSON dentro una stringa, 3 se
 * le stringhe sono due. Con più barre la virgoletta fa parte del valore, con meno chiude la stringa che lo contiene.
 * Se la fine non è chiara il valore arriva in fondo alla riga, o al testo per una stringa Go su più righe.
 */
function quotedEnd(text: string, start: number, quote: string, level: number): Span {
  ANY_QUOTE.lastIndex = start
  for (let match = ANY_QUOTE.exec(text); match; match = ANY_QUOTE.exec(text)) {
    const [found, slashes, closing] = match
    if (closing === undefined) {
      if (quote !== '`') return [match.index, match.index]
    } else if (closing === quote && slashes.length < level) {
      return [match.index, match.index]
    } else if (closing === quote && slashes.length % (2 * level + 2) === level) {
      // Le barre in più sono del valore: "a\\\\" finisce con una barra.
      return [match.index + slashes.length - level, match.index + found.length]
    }
  }
  return [text.length, text.length]
}

/** Il valore che comincia a index, senza virgolette, e dove riprendere a leggere. */
function valueAt(text: string, index: number, separator: string): { span: Span; next: number } {
  OPEN_QUOTE.lastIndex = index
  const open = OPEN_QUOTE.exec(text)
  if (open) {
    const start = index + open[0].length
    const [end, next] = quotedEnd(text, start, open[2], open[1].length)
    return { span: [start, end], next }
  }
  const bare = separator === ':' ? HEADER_VALUE : BARE_VALUE
  bare.lastIndex = index
  const end = index + (bare.exec(text)?.[0].length ?? 0)
  return { span: [index, end], next: end }
}

/** I segreti in mezzo a una riga: "entra con password: x", '{"user":"Ada","password":1234}'. Troppo avido per il codice. */
function inlineSpans(text: string): Span[] {
  const spans: Span[] = []
  KEY.lastIndex = 0
  for (let match = KEY.exec(text); match; match = KEY.exec(text)) {
    const [, word, separator] = match
    // In "a\nsig=x" la n è dell'escape, non del nome.
    const name = text[match.index - 1] === '\\' && /^[nrt]./.test(word) ? word.slice(1) : word
    if (!isRequestSecret(name)) continue
    const { span, next } = valueAt(text, KEY.lastIndex, separator)
    const value = text.slice(...span)
    // "the token is expired" è una frase, "the password is hunter2" no.
    if (!value || (separator === 'is' && !/\d/.test(value))) continue
    if (!isHarmless(name, value)) spans.push(span)
    KEY.lastIndex = next
  }
  return spans
}

// "?sig=…", "user=a&password=…"; https://ada:password@host; curl -u ada:password.
const PARAMETER = /(?:^|[?&])([\w.~%[\]-]+)=((?:[^&#\s"'`)\\]|\\+(?![\\"'`])|\\*["'`)](?=\w))*)/g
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
function hideSpans(hide: Convert, text: string, spans: Span[]): string {
  const merged: Span[] = []
  for (const [start, end] of [...spans].sort((a, b) => a[0] - b[0])) {
    const previous = merged[merged.length - 1]
    if (previous && start < previous[1]) previous[1] = Math.max(previous[1], end)
    else merged.push([start, end])
  }
  let result = ''
  let copied = 0
  for (const [start, end] of merged) {
    result += text.slice(copied, start) + hide(text.slice(start, end))
    copied = end
  }
  return result + text.slice(copied)
}

/** Testo scritto dall'utente e dati di una richiesta, dove i segreti stanno anche in mezzo alla riga. */
export function redactText(redact: FakeRunRedact, text: string): string {
  return redact(hideSpans(redact.hide, text, [...knownSpans(text, redact.known), ...inlineSpans(text), ...parameterSpans(text)]))
}

/** Il valore da solo non dice di essere una password: lo dice il nome. Le virgolette restano fuori dal segnaposto. */
export function redactNamed(redact: FakeRunRedact, name: string, value: string, isSecret = isSecretName): string {
  if (!isSecret(name) || isHarmless(name, value)) return redactText(redact, value)
  return redact(value.split('\n').map((line) => {
    const [, before, secret, after] = /^([\s"'`=:]*)(.*?)(["'`]?\s*)$/.exec(line) ?? ['', '', line, '']
    return before + redact.hide(secret) + after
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

const jsonEscaped = (text: string): string => JSON.stringify(text).slice(1, -1)
const quoteEscaped = (text: string): string => text.replace(/[\\']/g, String.raw`\$&`).replace(/\n/g, String.raw`\n`)

/** encodeURIComponent, che si ferma su un carattere spezzato a metà. */
function urlEncoded(text: string): string[] {
  try {
    return [encodeURIComponent(text)]
  } catch {
    return []
  }
}

/** Il segreto come può comparire: da solo, in una stringa, in un JSON dentro una o due stringhe, in un URL. */
function writings(secret: string): string[] {
  const once = [secret, quoteEscaped(secret)].flatMap((text) => [text, jsonEscaped(text)])
  const twice = once.map((text) => jsonEscaped(text))
  return [...once, ...twice, ...twice.map((text) => jsonEscaped(text)), ...urlEncoded(secret)]
}

/**
 * redact che nasconde anche i segreti già incontrati, in un solo passaggio che non tocca i segnaposto. Solo lettere
 * o solo cifre contano come parola intera: "user" non è in "username". Gli altri si nascondono
 * ovunque, con ciò che li segue: una cifra rimasta dopo un segnaposto ne cambierebbe il numero.
 */
export function redactKnown(redact: AIRedact, secrets: readonly string[]): FakeRunRedact {
  const words = [...new Set(secrets.filter((secret) => secret.length >= MIN_KNOWN_LENGTH).flatMap((secret) => writings(secret)))]
    .sort((a, b) => b.length - a.length).map((secret) => {
      const escaped = secret.replace(/[.*+?^${}()|[\]\\]/g, String.raw`\$&`)
      return /^(?:[A-Za-z]+|\d+)$/.test(secret) ? String.raw`(?:(?<!\w)|(?<=\\[nrt]))${escaped}(?!\w)` : String.raw`${escaped}\w*`
    })
  const known = words.length > 0 ? new RegExp(`(ADOMNIA_REDACTED_\\d+)|${words.join('|')}`, 'g') : null
  return Object.assign((text: string) => redact(hideSpans(redact.hide, text, knownSpans(text, known))), { hide: redact.hide, known })
}

export function redactContext(redact: AIRedact, context: FakeRunContext): FakeRunContext {
  const source = (item: FakeRunSource): FakeRunSource => ({ ...item, code: redactCode(redact, item.code, context.language) })
  return { ...context, target: source(context.target), called: context.called.map((item) => source(item)), declared: context.declared.map((item) => source(item)) }
}

/** Ogni testo passa da redact, anche nomi e tipi: possono venire dall'AI. */
export function redactInputs(redact: FakeRunRedact, inputs: FakeRunInput[]): FakeRunInput[] {
  return inputs.map(({ name, type, value }) => ({ name: redact(name), type: redact(type), value: redactNamed(redact, name, value) }))
}

export function redactHttp(redact: FakeRunRedact, { method, path, headers, body }: HttpInput): HttpInput {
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
