/** Campi da compilare a mano, letti dalla firma della funzione. Non serve un parser completo: nel dubbio vale null. */
import type { ExplainTarget } from './explainTarget'
import type { FakeRunInput } from './fakeRunTypes'

type Parameter = Pick<FakeRunInput, 'name' | 'type'>

/** Un solo campo libero, quando la firma non si legge. */
export const FREE_INPUT: FakeRunInput = { name: 'input', type: '', value: '' }
const RECEIVER = 'receiver'

// Linguaggi con il tipo prima del nome: "Order order". Gli altri scrivono "order: Order", Go "order Order".
const TYPE_FIRST = new Set(['java', 'csharp', 'c', 'cpp', 'php'])
// Qui < e > non racchiudono tipi: in Go sono canali, in Python confronti.
const NO_ANGLES = new Set(['go', 'python'])
const COMMENT = /("(?:\\.|[^"\\\n])*"|`[^`]*`)|\/\*[\s\S]*?\*\/|\/\/[^\n]*/g
const PYTHON_COMMENT = /("(?:\\.|[^"\\\n])*"|'(?:\\.|[^'\\\n])*')|#[^\n]*/g
const STRING = /"(?:\\.|[^"\\\n])*"|`[^`]*`|'(?:\\.|[^'\\\n])*'/y
// In Rust l'apostrofo apre anche i lifetime: &'a str.
const RUST_STRING = /"(?:\\.|[^"\\])*"/y

/** I caratteri fuori dalle stringhe; una parentesi e la sua chiusura hanno la stessa profondità. */
function* significant(text: string, language: string): Generator<{ char: string; index: number; depth: number }> {
  const [openers, closers] = NO_ANGLES.has(language) ? ['([{', ')]}'] : ['([{<', ')]}>']
  const strings = language === 'rust' ? RUST_STRING : STRING
  let depth = 0
  for (let index = 0; index < text.length; index++) {
    strings.lastIndex = index
    const quoted = strings.exec(text)
    if (quoted) { index += quoted[0].length - 1; continue }
    const char = text[index]
    const arrow = char === '>' && /[=-]/.test(text[index - 1] ?? '')
    if (closers.includes(char) && !arrow) depth--
    yield { char, index, depth }
    if (openers.includes(char)) depth++
  }
}

/** Indice della chiusura della parentesi con cui comincia text; -1 se manca. */
function closing(text: string, language: string): number {
  for (const { index, depth } of significant(text, language)) if (index > 0 && depth === 0) return index
  return -1
}

function split(text: string, separator: string, language: string): string[] {
  const parts: string[] = []
  let start = 0
  for (const { char, index, depth } of significant(text, language)) {
    if (char !== separator || depth !== 0 || (char === '=' && text[index + 1] === '>')) continue
    parts.push(text.slice(start, index))
    start = index + 1
  }
  return [...parts, text.slice(start)].map((part) => part.trim())
}

/** Il testo tra le parentesi dei parametri; rest comincia dal nome della funzione. */
function parameterList(rest: string, language: string): string | null {
  let text = rest.replace(/^#?[\p{L}\p{N}_$]+\s*/u, '')
  // JavaScript: "total = async (lines) => …", "total = function (lines) {…}", "total = line => …".
  if (text.startsWith('=')) {
    text = text.replace(/^=\s*(?:async\b\s*)?(?:function\b\s*\*?\s*[\w$]*\s*)?/, '')
    const single = /^([\w$]+)\s*=>/.exec(text)
    if (single) return single[1]
  }
  if (text.startsWith(language === 'go' ? '[' : '<')) text = text.slice(closing(text, language) + 1).trimStart()
  const end = text.startsWith('(') ? closing(text, language) : -1
  return end < 0 ? null : text.slice(1, end)
}

const GO_NAMED = /^([\p{L}_][\p{L}\p{N}_]*)\s+(\S[\s\S]*)$/u
const GO_TYPE_WORD = /^(?:chan|func|map|struct|interface)\b/

/** In Go i parametri hanno tutti un nome o nessuno: in "a, b int" a prende il tipo di b. */
function goParameters(parts: string[]): Parameter[] {
  const named = parts.map((part) => (GO_TYPE_WORD.test(part) ? null : GO_NAMED.exec(part)))
  if (!named.some(Boolean)) return parts.map((type, index) => ({ name: `arg${index + 1}`, type }))
  return parts.map((part, index) => ({ name: named[index]?.[1] ?? part, type: named.slice(index).find(Boolean)?.[2] ?? '' }))
}

function typeFirst(part: string): Parameter | null {
  const match = /^([\s\S]*?)([\p{L}\p{N}_$]+)$/u.exec(part.replace(/@[\w.]+(?:\([^)]*\))?\s*/g, '').replace(/^final\s+/, '').replace(/\s*=[\s\S]*$/, ''))
  return match && { name: match[2], type: match[1].trim() }
}

function annotated(part: string, language: string): Parameter | null {
  const [declaration] = split(part, '=', language)
  const [left, ...type] = split(declaration, ':', language)
  const name = left.replace(/^(?:(?:public|private|protected|readonly|override|mut)\s+)+/, '').replace(/^(?:\.{3}|\*{1,2})/, '').replace(/\?$/, '')
  if (!name || name === '/') return null // Separatori dei parametri in Python.
  return { name: /^(?:&\s*(?:'\w+\s+)?(?:mut\s+)?)?(?:self|cls)$/.test(name) ? RECEIVER : name, type: type.join(': ') }
}

/** Receiver e parametri, con il valore da compilare; null se la firma non si legge. */
export function signatureInputs(target: ExplainTarget, language: string): FakeRunInput[] | null {
  const lines = target.body.split('\n')
  const first = target.line - target.startLine
  if (first < 0 || first >= lines.length) return null
  const rest = [lines[first].slice(target.column - 1), ...lines.slice(first + 1)].join('\n')
  const list = parameterList(rest.replace(language === 'python' ? PYTHON_COMMENT : COMMENT, (_match, text?: string) => text ?? ''), language)
  if (list === null) return null
  const parts = split(list, ',', language).filter(Boolean)
  const receiver = language === 'go' ? /^func\s*\(\s*(?:[\p{L}_][\p{L}\p{N}_]*\s+)?([^)]+?)\s*\)\s*$/u.exec(lines[first].slice(0, target.column - 1))?.[1] : undefined
  const parameters = language === 'go' ? goParameters(parts) : parts.map((part) => (TYPE_FIRST.has(language) ? typeFirst(part) : annotated(part, language)))
  return [...(receiver ? [{ name: RECEIVER, type: receiver }] : []), ...parameters]
    .filter((item) => item !== null)
    .map(({ name, type }) => ({ name, type, value: '' }))
}

export function sameSignature(a: FakeRunInput[] | null, b: FakeRunInput[] | null): boolean {
  return a?.length === b?.length && (a ?? []).every(({ name, type }, index) => name === b?.[index].name && type === b[index].type)
}

/** I campi della firma con i valori proposti: per nome, o per posizione se i parametri sono altrettanti. */
export function alignInputs(signature: FakeRunInput[], proposed: FakeRunInput[]): FakeRunInput[] {
  return signature.map((input, index) => {
    const samePlace = proposed.length === signature.length ? proposed[index] : undefined
    const match = samePlace?.name === input.name ? samePlace : proposed.find(({ name }) => name === input.name) ?? samePlace
    return { ...input, value: match?.value ?? '' }
  })
}

/** Dopo una modifica alla firma restano solo i valori dei parametri con lo stesso nome e tipo. */
export function keepValues(signature: FakeRunInput[], old: FakeRunInput[]): FakeRunInput[] {
  return signature.map((input) => ({ ...input, value: old.find(({ name, type }) => name === input.name && type === input.type)?.value ?? '' }))
}
