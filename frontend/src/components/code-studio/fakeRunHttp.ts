/** Confronta la risposta simulata di un handler con quella vera. Solo calcolo: non invia nulla. */
import type { FakeRunTrace } from '@/lib/code-studio/fakeRunTypes'
import type { ResponseData } from '@/lib/types'
import type { Verdict } from './FakeRunVerdict'

type Row = Verdict['rows'][number]

export const MAX_DIFFERENCES = 20
/** Il trasporto legge al massimo 50 MB: una risposta lunga così può essere stata tagliata. */
const BODY_LIMIT = 50 * 1024 * 1024
const MAX_SHOWN = 300
const MISSING = '(missing)'
const EMPTY = '(empty)'
const UNKNOWN = 'Unknown'

const cut = (text: string): string => (text.length <= MAX_SHOWN ? text : `${text.slice(0, MAX_SHOWN)}…`)

/** Un JSON in cui i numeri restano come sono scritti: due interi lunghi diversi non devono diventare uguali. */
type Json = null | boolean | string | NumberText | Json[] | Map<string, Json>
class NumberText { constructor(readonly text: string) {} }

const TOKEN = /"[^"\\]*(?:\\.[^"\\]*)*"|-?\d+(?:\.\d+)?(?:[eE][+-]?\d+)?/g
/** I due punti dopo una stringa ne fanno una chiave. */
const STRING_OR_KEY = /"[^"\\]*(?:\\.[^"\\]*)*"(?:\s*:)?/g

/** Un oggetto che ripete una chiave: quale valore conta dipende da chi legge. */
class RepeatedKey extends Error {}

/** undefined quando il testo non è JSON. */
export function readJson(text: string): Json | undefined {
  let keys = 0
  let json: Json
  try {
    JSON.parse(text)
    // Una lettera davanti a ogni stringa e a ogni numero li distingue dopo la lettura.
    const marked = text.replace(TOKEN, (token) => (token.startsWith('"') ? `"s${token.slice(1)}` : `"n${token}"`))
    const convert = (value: unknown): Json => {
      if (typeof value === 'string') return value.startsWith('n') ? new NumberText(value.slice(1)) : value.slice(1)
      if (Array.isArray(value)) return value.map((item) => convert(item))
      if (typeof value === 'object' && value !== null) {
        const entries = Object.entries(value)
        keys += entries.length
        return new Map(entries.map(([key, item]) => [key.slice(1), convert(item)]))
      }
      return value as null | boolean
    }
    json = convert(JSON.parse(marked))
  } catch {
    return undefined
  }
  const inText = text.match(STRING_OR_KEY)?.filter((token) => token.endsWith(':')).length ?? 0
  if (inText !== keys) throw new RepeatedKey()
  return json
}

/** Il valore di un numero scritto in qualunque modo: 1, 1.0 e 10e-1 sono uguali. */
function numberValue(text: string): string {
  const [, sign, whole, fraction = '', exponent = '0'] = /^(-?)(\d+)(?:\.(\d+))?(?:[eE]([+-]?\d+))?$/.exec(text) ?? []
  const digits = `${whole}${fraction}`.replace(/^0+/, '')
  const significant = digits.replace(/0+$/, '')
  if (!significant) return '0'
  return `${sign}${significant}e${BigInt(exponent) - BigInt(fraction.length) + BigInt(digits.length - significant.length)}`
}

function written(value: Json | undefined): string {
  if (value === undefined) return MISSING
  if (value instanceof NumberText) return value.text
  if (Array.isArray(value)) return `[${value.map((item) => written(item)).join(',')}]`
  if (value instanceof Map) return `{${[...value].map(([key, item]) => `${JSON.stringify(key)}:${written(item)}`).join(',')}}`
  return JSON.stringify(value)
}

const childPath = (path: string, key: string): string => {
  if (!/^[\p{L}_$][\p{L}\p{N}_$-]*$/u.test(key)) return `${path}[${JSON.stringify(key)}]`
  return path ? `${path}.${key}` : key
}

interface Differences { rows: Row[]; count: number }

function sameLeaf(simulated: Json | undefined, real: Json | undefined): boolean {
  if (simulated instanceof NumberText && real instanceof NumberText) return numberValue(simulated.text) === numberValue(real.text)
  return simulated === real
}

function compareJson(path: string, simulated: Json | undefined, real: Json | undefined, found: Differences): void {
  if (Array.isArray(simulated) && Array.isArray(real)) {
    for (let index = 0; index < Math.max(simulated.length, real.length); index++) compareJson(`${path}[${index}]`, simulated[index], real[index], found)
  } else if (simulated instanceof Map && real instanceof Map) {
    for (const key of new Set([...simulated.keys(), ...real.keys()])) compareJson(childPath(path, key), simulated.get(key), real.get(key), found)
  } else if (!sameLeaf(simulated, real)) {
    found.count++
    if (found.count <= MAX_DIFFERENCES) found.rows.push({ label: path || 'Body', simulated: cut(written(simulated)), real: cut(written(real)), matches: false })
  }
}

interface Compared { rows: Row[]; note: string | null }

const notCompared = (simulated: string, real: string, note: string): Compared => ({ rows: [{ label: 'Body', simulated: cut(simulated) || EMPTY, real, matches: null }], note })

function compareText(simulated: string, real: string): Compared {
  const matches = simulated === real
  // Due testi che differiscono solo per uno spazio o un a capo sembrerebbero uguali: tra virgolette si vede.
  const shown = (text: string) => cut(!matches && simulated.trim() === real.trim() ? JSON.stringify(text) : text) || EMPTY
  return { rows: [{ label: 'Body', simulated: shown(simulated), real: shown(real), matches }], note: null }
}

const isDocument = (value: Json | undefined): boolean => Array.isArray(value) || value instanceof Map

function compareBody(simulated: string, real: ResponseData, method: string): Compared {
  if (real.bodyRef || real.size >= BODY_LIMIT) return notCompared(simulated, 'Too large', 'The response is too large to compare: only part of it was read.')
  if (real.bodyBase64 || /[\0\uFFFD]/.test(real.body)) return notCompared(simulated, `Binary, ${real.size} bytes`, 'The response is binary: its body was not compared.')
  if (method === 'HEAD' && simulated) return notCompared(simulated, EMPTY, 'A response to HEAD never carries a body: the simulated one was not compared.')
  const [before, after] = [readJson(simulated), readJson(real.body)]
  if (before === undefined || after === undefined || !(isDocument(before) || isDocument(after) || /json/i.test(real.contentType))) return compareText(simulated, real.body)
  const found: Differences = { rows: [], count: 0 }
  compareJson('', before, after, found)
  if (found.count === 0) return { rows: [{ label: 'Body', type: 'JSON', simulated: cut(simulated), real: cut(real.body), matches: true }], note: null }
  const more = found.count - found.rows.length
  return { rows: found.rows, note: more > 0 ? `${more} more ${more === 1 ? 'difference is' : 'differences are'} not listed.` : null }
}

/** real è una risposta arrivata, non un errore di rete: quello non ha verdetto. */
export function compareResponse({ returns, panic }: Pick<FakeRunTrace, 'returns' | 'panic'>, real: ResponseData, method: string): Verdict {
  if (panic !== null) {
    return {
      outcome: 'not-comparable',
      rows: [{ label: 'Status', simulated: `panic: ${cut(panic)}`, real: String(real.status), matches: null }],
      note: 'The simulation ends in a panic: the response depends on how the service handles it.',
    }
  }
  const [status = '', body = ''] = returns
  const known = /^\d{3}$/.test(status)
  let compared: Compared
  try {
    compared = compareBody(body, real, method)
  } catch (error) {
    // Altrimenti è un JSON annidato oltre misura.
    compared = notCompared(body, cut(real.body), error instanceof RepeatedKey ? 'A JSON object has the same key twice: the body was not compared.' : 'The body could not be compared.')
  }
  const rows: Row[] = [{ label: 'Status', simulated: status || UNKNOWN, real: String(real.status), matches: known ? Number(status) === real.status : null }, ...compared.rows]
  const outcome = rows.some(({ matches }) => matches === false) ? 'different' : rows.some(({ matches }) => matches === null) ? 'not-comparable' : 'matches'
  return { outcome, rows, note: [compared.note, outcome === 'matches' ? 'Status and body are the same. Headers are not compared.' : null].filter(Boolean).join(' ') || null }
}
