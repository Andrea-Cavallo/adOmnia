/** Lettura delle risposte dell'AI, che non sono fidate: ogni campo è controllato prima di usarlo. */
import type { FakeRunContext, FakeRunInput, FakeRunStep, FakeRunTrace, HttpInput } from './fakeRunTypes'

export const MAX_TRACE_STEPS = 60
/** Tra le cose non lette: una riga sola, non un nome per ogni chiamata. */
export const STANDARD_LIBRARY = 'Standard library calls are not read'
const CUT_ASSUMPTION = `The trace was cut after ${MAX_TRACE_STEPS} steps`
const UNREADABLE_ASSUMPTION = 'Some assumptions could not be read'
const FENCED_BLOCK = /(`{3,})[^\n`]*\n([\s\S]*?)\n[ \t]*\1/g

/** Lunghezze massime dei testi mostrati: oltre, vengono tagliati con "…". */
const MAX_TEXT = { name: 200, note: 1000, value: 2000, assumption: 500 }
const MAX_LIST = { stack: 30, variables: 50, assumptions: 30, returns: 20, inputs: 50, headers: 50 }
/** Ciò che si confronta o si esegue non si taglia mai: più lungo di così è rifiutato. */
const MAX_WHOLE_TEXT = 100_000
const MAX_PATH = 2000

export function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}

const isText = (value: unknown): value is string => typeof value === 'string'
const isWhole = (value: unknown): value is string => isText(value) && value.length <= MAX_WHOLE_TEXT

/** Un valore scritto senza virgolette è lo stesso valore; empty è come si scrive null. Il resto non è un valore: null. */
function valueText(value: unknown, empty: string): string | null {
  if (value === null) return empty
  const text = typeof value === 'boolean' || (typeof value === 'number' && Number.isFinite(value)) ? String(value) : value
  return isWhole(text) ? text : null
}

const EMPTY_VALUES = new Map([['go', 'nil'], ['python', 'None'], ['rust', 'None']])
const emptyValue = (language: string): string => EMPTY_VALUES.get(language) ?? 'null'

const cut = (text: string, max: number): string =>
  text.length <= max ? text : `${text.slice(0, max - 1).replace(/[\uD800-\uDBFF]$/, '')}…`

/** Solo percorsi sul server locale: un URL completo manderebbe la richiesta di verifica altrove. */
export function isLocalPath(path: string): boolean {
  return path.startsWith('/') && !path.startsWith('//') && !/[\\\p{Cc}]/u.test(path)
}

export function isHeaders(value: unknown): value is Record<string, string> {
  if (!isRecord(value)) return false
  const entries = Object.entries(value)
  return entries.length <= MAX_LIST.headers && entries.every(([name, text]) => name.length <= MAX_TEXT.name && isWhole(text))
}

/** Le righe del codice inviato, senza quelle vuote in coda. */
export function codeLines(code: string): string[] {
  const lines = code.split(/\r?\n/)
  while (lines.length > 1 && lines[lines.length - 1] === '') lines.pop()
  return lines
}

// Oltre 15 cifre un numero di JavaScript perde le ultime: resta come testo.
const LONG_NUMBER = /"(?:\\.|[^"\\])*"|-?\d[\d.]{15,}(?:[eE][+-]?\d+)?/g

function parseJson(text: string): unknown {
  try {
    JSON.parse(text)
    return JSON.parse(text.replace(LONG_NUMBER, (token) => (token.startsWith('"') ? token : `"${token}"`)))
  } catch {
    return undefined
  }
}

/** I tratti `{…}` di primo livello di un testo libero; le graffe dentro le stringhe non contano. */
function braceSpans(text: string): string[] {
  const spans: string[] = []
  let depth = 0
  let start = 0
  let quoted = false
  for (let index = 0; index < text.length; index++) {
    const char = text[index]
    if (quoted) {
      if (char === '\\') index++
      else if (char === '"') quoted = false
    } else if (char === '"') {
      quoted = depth > 0
    } else if (char === '{') {
      if (depth === 0) start = index
      depth++
    } else if (char === '}' && depth > 0) {
      depth--
      if (depth === 0) spans.push(text.slice(start, index + 1))
    }
  }
  return spans
}

/** Gli oggetti che possono essere la risposta: nuda, in un blocco di codice, o l'unico in mezzo al testo. */
function answerObjects(answer: string): Record<string, unknown>[] {
  const text = answer.replace(/\r\n/g, '\n').trim()
  const whole = parseJson(text)
  if (whole !== undefined) return [whole].filter((item) => isRecord(item))
  const blocks = Array.from(text.matchAll(FENCED_BLOCK), (match) => parseJson(match[2])).filter((item) => item !== undefined)
  if (blocks.length > 0) return blocks.filter((item) => isRecord(item))
  const inProse = braceSpans(text).map((span) => parseJson(span)).filter((item) => isRecord(item))
  return inProse.length === 1 ? inProse : []
}

/** Il primo oggetto della risposta che si lascia leggere. */
function firstValid<T>(answer: string, convert: (value: Record<string, unknown>) => T | null): T | null {
  for (const value of answerObjects(answer)) {
    const result = convert(value)
    if (result !== null) return result
  }
  return null
}

/** null se anche un solo elemento della lista non è valido. */
function allOf<T>(list: unknown, convert: (item: unknown) => T | null): T[] | null {
  if (!Array.isArray(list)) return null
  const items = list.map((item) => convert(item)).filter((item) => item !== null)
  return items.length === list.length ? items : null
}

function toInput(item: unknown): FakeRunInput | null {
  if (!isRecord(item) || !isText(item.name) || !item.name || !isText(item.type)) return null
  if (item.name.length > MAX_TEXT.name || item.type.length > MAX_TEXT.note) return null
  return { name: item.name, type: item.type, value: valueText(item.value, '') ?? '' }
}

/** Un parametro illeggibile invalida tutto: saltarlo cambierebbe la chiamata. */
export function parseInputs(answer: string): FakeRunInput[] | null {
  return firstValid(answer, ({ inputs }) => {
    const list = allOf(inputs, (item) => toInput(item))
    return list && list.length <= MAX_LIST.inputs ? list : null
  })
}

/** Un header può essere un numero, come Content-Length. */
function toHeaders(value: unknown): unknown {
  return isRecord(value) ? Object.fromEntries(Object.entries(value).map(([name, text]) => [name, typeof text === 'number' ? valueText(text, '') : text])) : value
}

function toHttpInput({ method, path, headers: written, body: content = '' }: Record<string, unknown>): HttpInput | null {
  const headers = toHeaders(written ?? {})
  const body = valueText(content, '')
  if (!isText(method) || !/^[a-z]{1,20}$/i.test(method)) return null
  if (!isText(path) || path.length > MAX_PATH || !isLocalPath(path)) return null
  if (!isHeaders(headers) || !isWhole(body)) return null
  return { method: method.toUpperCase(), path, headers, body }
}

export function parseHttpInput(answer: string): HttpInput | null {
  return firstValid(answer, toHttpInput)
}

/** Le righe davvero inviate, per file. */
function sentLines({ target, called }: FakeRunContext): (path: unknown, line: unknown) => boolean {
  const ranges = [target, ...called].map(({ path, startLine, code }) => ({ path, startLine, endLine: startLine + codeLines(code).length - 1 }))
  return (path, line) => Number.isInteger(line)
    && ranges.some((range) => range.path === path && (line as number) >= range.startLine && (line as number) <= range.endLine)
}

type Sent = ReturnType<typeof sentLines>
type Frame = FakeRunStep['stack'][number]

/** null quando il frame è malformato; se è fuori dal codice inviato lo scarta solo `toStep`. */
function toFrame(item: unknown): Frame | null {
  if (!isRecord(item) || !isText(item.function) || !isText(item.path) || typeof item.line !== 'number') return null
  return { function: cut(item.function, MAX_TEXT.name), path: item.path, line: item.line }
}

function toVariable(item: unknown, empty: string): FakeRunStep['variables'][number] | null {
  const value = isRecord(item) ? valueText(item.value, empty) : null
  if (!isRecord(item) || !isText(item.name) || value === null) return null
  return { name: cut(item.name, MAX_TEXT.name), value: cut(value, MAX_TEXT.value) }
}

interface ReadStep { step: FakeRunStep; leftOut: string[] }

function toStep(item: unknown, sent: Sent, empty: string): ReadStep | null {
  if (!isRecord(item) || !sent(item.path, item.line) || !isText(item.function) || !isText(item.note)) return null
  const frames = allOf(item.stack ?? [], (frame) => toFrame(frame))
  const variables = allOf(item.variables, (variable) => toVariable(variable, empty))
  if (!frames || !variables) return null
  const stack = frames.filter((frame) => sent(frame.path, frame.line))
  const leftOut = [
    ...(stack.length > MAX_LIST.stack ? ['Some stack frames were left out'] : []),
    ...(variables.length > MAX_LIST.variables ? ['Some variables were left out'] : []),
  ]
  const step: FakeRunStep = {
    path: item.path as string,
    line: item.line as number,
    function: cut(item.function, MAX_TEXT.name),
    note: cut(item.note, MAX_TEXT.note),
    stack: stack.slice(0, MAX_LIST.stack),
    variables: variables.slice(0, MAX_LIST.variables),
  }
  return { step, leftOut }
}

/** Il testo di un'ipotesi scritta in una forma diversa da quella chiesta; null se non ce n'è. */
function assumptionText(item: unknown): string | null {
  if (isText(item)) return item
  if (!isRecord(item)) return null
  return ['text', 'assumption', 'description', 'note', 'message'].map((key) => item[key]).find((value) => isText(value)) ?? null
}

/** Le ipotesi dell'AI; ciò che non si riesce a leggere viene detto, non perso. */
function readAssumptions(value: unknown): string[] {
  if (value === undefined || value === null) return []
  const texts = (Array.isArray(value) ? value : [value]).map((item) => assumptionText(item))
  const readable = [...new Set(texts.filter((item) => item !== null).map((item) => cut(item.trim(), MAX_TEXT.assumption)).filter(Boolean))]
  return [
    ...readable.slice(0, MAX_LIST.assumptions),
    ...(texts.includes(null) ? [UNREADABLE_ASSUMPTION] : []),
    ...(readable.length > MAX_LIST.assumptions ? ['Some assumptions were left out'] : []),
  ]
}

/** Valori di ritorno o panic, interi; null quando la risposta non dice come va a finire. */
function toOutcome({ returns, panic = null }: Record<string, unknown>, http: boolean, empty: string): Pick<FakeRunTrace, 'returns' | 'panic'> | null {
  if (panic !== null && !isWhole(panic)) return null
  if (panic) return { returns: [], panic }
  const values = allOf(returns, (item) => valueText(item, http ? '' : empty))
  if (!values || values.length > MAX_LIST.returns) return null
  // Per un handler: [status, body].
  if (http && !(values.length === 2 && /^\d{3}$/.test(values[0]))) return null
  return { returns: values, panic: null }
}

function toTrace(value: Record<string, unknown>, context: FakeRunContext, http: boolean): FakeRunTrace | null {
  if (!Array.isArray(value.steps)) return null
  const sent = sentLines(context)
  const empty = emptyValue(context.language)
  const read = value.steps.map((item) => toStep(item, sent, empty)).filter((item) => item !== null)
  const outcome = toOutcome(value, http, empty)
  if (read.length === 0 || !outcome) return null
  const kept = read.slice(0, MAX_TRACE_STEPS)
  const assumptions = new Set([
    ...readAssumptions(value.assumptions),
    ...context.unread.map((name) => (name === STANDARD_LIBRARY ? name : `Not read: ${name}`)),
    ...kept.flatMap((item) => item.leftOut),
    ...(read.length > MAX_TRACE_STEPS ? [CUT_ASSUMPTION] : []),
  ])
  return { steps: kept.map((item) => item.step), ...outcome, assumptions: [...assumptions] }
}

export function parseTrace(answer: string, context: FakeRunContext, http = false): FakeRunTrace | null {
  return firstValid(answer, (value) => toTrace(value, context, http))
}
