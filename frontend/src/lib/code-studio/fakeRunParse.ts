/** Lettura delle risposte dell'AI, che non sono fidate: ogni campo è controllato prima di usarlo. */
import type { FakeRunContext, FakeRunInput, FakeRunStep, FakeRunTrace, HttpInput } from './fakeRunTypes'

export const MAX_TRACE_STEPS = 60
const CUT_ASSUMPTION = `The trace was cut after ${MAX_TRACE_STEPS} steps`
const FENCED_BLOCK = /(`{3,})[ \t]*(?:json)?[ \t]*\n([\s\S]*?)\n[ \t]*\1/

export function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}

const isText = (value: unknown): value is string => typeof value === 'string'

function parseJson(text: string): unknown {
  try {
    return JSON.parse(text)
  } catch {
    return undefined
  }
}

/** L'oggetto JSON della risposta, nudo o dentro un blocco di codice; null se non c'è. */
function answerObject(answer: string): Record<string, unknown> | null {
  const text = answer.replace(/\r\n/g, '\n').trim()
  const value = parseJson(text) ?? parseJson(FENCED_BLOCK.exec(text)?.[2] ?? '')
  return isRecord(value) ? value : null
}

function toInput(item: unknown): FakeRunInput | null {
  if (!isRecord(item) || !isText(item.name) || !item.name || !isText(item.type)) return null
  return { name: item.name, type: item.type, value: isText(item.value) ? item.value : '' }
}

/** Un parametro illeggibile invalida tutto: saltarlo cambierebbe la chiamata. */
export function parseInputs(answer: string): FakeRunInput[] | null {
  const list = answerObject(answer)?.inputs
  if (!Array.isArray(list)) return null
  const inputs = list.map((item) => toInput(item)).filter((item) => item !== null)
  return inputs.length === list.length ? inputs : null
}

export function parseHttpInput(answer: string): HttpInput | null {
  const value = answerObject(answer)
  if (!value) return null
  const { method, path, headers = {}, body = '' } = value
  if (!isText(method) || !/^[a-z]+$/i.test(method)) return null
  // Solo percorsi locali: un URL completo manderebbe la richiesta di verifica altrove.
  if (!isText(path) || !path.startsWith('/') || path.startsWith('//')) return null
  if (!isRecord(headers) || !Object.values(headers).every((item) => isText(item)) || !isText(body)) return null
  return { method: method.toUpperCase(), path, headers: headers as Record<string, string>, body }
}

/** Le righe davvero inviate, per file. */
function sentLines({ target, called }: FakeRunContext): (path: unknown, line: unknown) => boolean {
  const ranges = [target, ...called].map(({ path, startLine, code }) => ({
    path, startLine, endLine: startLine + code.replace(/(\r?\n)+$/, '').split(/\r?\n/).length - 1,
  }))
  return (path, line) => Number.isInteger(line)
    && ranges.some((range) => range.path === path && (line as number) >= range.startLine && (line as number) <= range.endLine)
}

type Sent = ReturnType<typeof sentLines>

function toFrame(item: unknown, sent: Sent): FakeRunStep['stack'][number] | null {
  if (!isRecord(item) || !isText(item.function) || !sent(item.path, item.line)) return null
  return { function: item.function, path: item.path as string, line: item.line as number }
}

function toVariable(item: unknown): FakeRunStep['variables'][number] | null {
  return isRecord(item) && isText(item.name) && isText(item.value) ? { name: item.name, value: item.value } : null
}

/** null se anche un solo elemento della lista non è valido. */
function allOf<T>(list: unknown, convert: (item: unknown) => T | null): T[] | null {
  if (!Array.isArray(list)) return null
  const items = list.map((item) => convert(item)).filter((item) => item !== null)
  return items.length === list.length ? items : null
}

function toStep(item: unknown, sent: Sent): FakeRunStep | null {
  if (!isRecord(item) || !sent(item.path, item.line) || !isText(item.function) || !isText(item.note)) return null
  const stack = allOf(item.stack, (frame) => toFrame(frame, sent))
  const variables = allOf(item.variables, (variable) => toVariable(variable))
  if (!stack || !variables) return null
  return { path: item.path as string, line: item.line as number, function: item.function, note: item.note, stack, variables }
}

/** Valori di ritorno o panic; null quando la risposta non dice come va a finire. */
function toOutcome({ returns, panic = null }: Record<string, unknown>): Pick<FakeRunTrace, 'returns' | 'panic'> | null {
  if (panic !== null && !isText(panic)) return null
  if (panic) return { returns: [], panic }
  const values = allOf(returns, (item) => (isText(item) ? item : null))
  return values ? { returns: values, panic: null } : null
}

export function parseTrace(answer: string, context: FakeRunContext): FakeRunTrace | null {
  const value = answerObject(answer)
  if (!value || !Array.isArray(value.steps)) return null
  const sent = sentLines(context)
  const steps = value.steps.map((item) => toStep(item, sent)).filter((item) => item !== null)
  const outcome = toOutcome(value)
  if (steps.length === 0 || !outcome) return null
  const claimed = Array.isArray(value.assumptions) ? value.assumptions.filter((item) => isText(item)) : []
  const assumptions = new Set([
    ...claimed.map((item) => item.trim()).filter(Boolean),
    ...context.unread.map((name) => `Not read: ${name}`),
    ...(steps.length > MAX_TRACE_STEPS ? [CUT_ASSUMPTION] : []),
  ])
  return { steps: steps.slice(0, MAX_TRACE_STEPS), ...outcome, assumptions: [...assumptions] }
}
