/** Campi da compilare a mano, letti dalla firma della funzione. Non serve un parser completo: nel dubbio vale null. */
import type { ExplainTarget } from './explainTarget'
import type { FakeRunInput } from './fakeRunTypes'
import { closingIndex, maskText, sliceText, splitText, type SignatureText } from './signatureText'

type Parameter = Pick<FakeRunInput, 'name' | 'type'>
/** 'none': la parte si legge ma non è un parametro da compilare. null: non si legge, e con lei tutta la firma. */
type Read = Parameter | 'none' | null

/** Un solo campo libero, quando la firma non si legge. */
export const FREE_INPUT: FakeRunInput = { name: 'input', type: '', value: '' }
const RECEIVER = 'receiver'

// Linguaggi con il tipo prima del nome: "Order order". Gli altri scrivono "order: Order", Go "order Order".
const TYPE_FIRST = new Set(['java', 'csharp', 'c', 'cpp', 'php'])
const C_FAMILY = new Set(['c', 'cpp'])
const JS_LANGUAGES = new Set(['typescript', 'javascript'])

/** Il testo tra le parentesi dei parametri; rest comincia dal nome della funzione. */
function parameterList(rest: SignatureText, language: string): SignatureText | null {
  let text = sliceText(rest, /^#?[\p{L}\p{N}_$]+/u.exec(rest.masked)?.[0].length ?? 0)
  // JavaScript: "total = async (lines) => …", "total = function (lines) {…}", "total = line => …".
  const assigned = /^=\s*(?:async\b\s*)?(?:function\b\s*\*?\s*[\w$]*\s*)?/.exec(text.masked)
  if (assigned) {
    text = sliceText(text, assigned[0].length)
    const single = /^([\w$]+)\s*=>/.exec(text.masked)
    if (single) return sliceText(text, 0, single[1].length)
  }
  if (text.masked.startsWith(language === 'go' ? '[' : '<')) text = sliceText(text, closingIndex(text, language) + 1)
  const end = text.masked.startsWith('(') ? closingIndex(text, language) : -1
  if (end < 0) return null
  const list = sliceText(text, 1, end)
  // Le virgole di una lambda non si distinguono da quelle dei parametri.
  if (language === 'python' && /\blambda\b/.test(list.masked)) return null
  // Una virgoletta rimasta è una stringa non chiusa; una barra in JavaScript può essere una regex, con dentro di tutto.
  return /["`]/.test(list.masked) || (language !== 'rust' && list.masked.includes("'")) || (JS_LANGUAGES.has(language) && list.masked.includes('/')) ? null : list
}

const GO_NAMED = /^([\p{L}_][\p{L}\p{N}_]*)\s+(\S[\s\S]*)$/u
const GO_TYPE_WORD = /^(?:chan|func|map|struct|interface)\b/

/** In Go i parametri hanno tutti un nome o nessuno: in "a, b int" a prende il tipo di b. */
function goParameters(parts: string[]): Read[] {
  const named = parts.map((part) => (GO_TYPE_WORD.test(part) ? null : GO_NAMED.exec(part)))
  if (!named.some(Boolean)) return parts.map((type, index) => ({ name: `arg${index + 1}`, type }))
  return parts.map((part, index) => {
    const type = named.slice(index).find(Boolean)?.[2]
    return type ? { name: named[index]?.[1] ?? part, type } : null
  })
}

/** Senza annotazioni, decorator e attributi: @Valid, @Param("id"), [FromBody], #[Pure]. */
function undecorated(text: SignatureText, language: string): SignatureText | null {
  let rest = text
  for (;;) {
    const mark = /^@[\w$.]+\s*/.exec(rest.masked)?.[0].length ?? (TYPE_FIRST.has(language) ? /^#?(?=\[)/.exec(rest.masked)?.[0].length : undefined)
    if (mark === undefined) return rest
    rest = sliceText(rest, mark)
    if (!/^[([]/.test(rest.masked)) continue
    const end = closingIndex(rest, language)
    if (end < 0) return null
    rest = sliceText(rest, end + 1)
  }
}

const TYPE_WORDS = new Set(['int', 'char', 'short', 'long', 'float', 'double', 'bool', 'void', 'unsigned', 'signed', 'const', 'volatile', 'auto', 'wchar_t', 'char8_t', 'char16_t', 'char32_t', 'size_t'])
// Un tipo fatto solo di queste parole, o che finisce con ::, dice che il "nome" è il resto del tipo: il parametro non ha nome.
const UNFINISHED_TYPE = /^(?:\s*(?:const|volatile|struct|class|enum|union|typename|register|static|ref|out|in|params|final)\b)+\s*$|::\s*$/

function typeFirst({ plain }: SignatureText): Read {
  // Puntatore a funzione: void (*done)(int).
  const callback = /^([\s\S]*\(\s*[*&^]+\s*)([\w$]+)(\s*\)\s*\([\s\S]*\))$/.exec(plain)
  if (callback) return { name: callback[2], type: callback[1] + callback[3] }
  const match = /^([\s\S]*?)([\p{L}\p{N}_$]+)((?:\s*\[[^\]]*\])*)$/u.exec(plain.replace(/^final\s+/, ''))
  if (!match || TYPE_WORDS.has(match[2])) return null
  // Foo[3] e const Foo[3] sono solo il tipo: le parentesi dopo il nome non bastano.
  const before = match[1].trim()
  if (UNFINISHED_TYPE.test(before) || (!before && !match[2].startsWith('$'))) return null
  return { name: match[2], type: before + match[3].replace(/\s+/g, '') }
}

const SELF = /^(?:&\s*(?:'\w+\s+)?)?(?:mut\s+)?(?:self|cls)$/
const MODIFIERS = /^(?:(?:public|private|protected|readonly|override|mut|val|var|vararg)\s+)+/
const NAME = /^(?:[\p{L}_$][\p{L}\p{N}_$]*|\{[\s\S]*\}|\[[\s\S]*\]|\([\s\S]*\))$/u

function annotated(declaration: SignatureText, language: string): Read {
  const left = splitText(declaration, ':', language)?.[0]
  if (!left) return null
  // "this" in TypeScript dice solo il tipo; * e / in Python separano i parametri.
  if (JS_LANGUAGES.has(language) ? left.plain === 'this' : language === 'python' && /^[*/]$/.test(left.plain)) return 'none'
  const name = left.plain.replace(MODIFIERS, '').replace(/^(?:\.{3}|\*{1,2})/, '').replace(/\?$/, '')
  const colon = declaration.masked.indexOf(':', left.masked.length)
  const type = colon < 0 ? '' : sliceText(declaration, colon + 1).plain
  if (SELF.test(left.plain)) return { name: RECEIVER, type }
  return NAME.test(name) ? { name, type } : null
}

function parameter(part: SignatureText, language: string): Read {
  const bare = undecorated(part, language)
  // Il valore predefinito non serve.
  const declaration = bare && splitText(bare, '=', language)?.[0]
  if (!declaration?.masked) return null
  return TYPE_FIRST.has(language) ? typeFirst(declaration) : annotated(declaration, language)
}

/** Receiver e parametri, con il valore da compilare; null se anche una sola parte della firma non si legge. */
export function signatureInputs(target: ExplainTarget, language: string): FakeRunInput[] | null {
  const lines = target.body.split('\n')
  const first = target.line - target.startLine
  if (first < 0 || first >= lines.length) return null
  const rest = [lines[first].slice(target.column - 1), ...lines.slice(first + 1)].join('\n')
  const list = parameterList(maskText(rest, language), language)
  const parts = list && (C_FAMILY.has(language) && list.plain === 'void' ? [] : splitText(list, ',', language))
  if (!parts) return null
  // Nessun parametro, o una virgola finale.
  if (parts[parts.length - 1]?.masked === '') parts.pop()
  if (parts.some(({ masked }) => masked === '')) return null
  const receiver = language === 'go' ? /^func\s*\(\s*(?:[\p{L}_][\p{L}\p{N}_]*\s+)?([^)]+?)\s*\)\s*$/u.exec(lines[first].slice(0, target.column - 1))?.[1] : undefined
  const read = language === 'go' ? goParameters(parts.map(({ plain }) => plain)) : parts.map((part) => parameter(part, language))
  if (read.includes(null)) return null
  const parameters = read.filter((item) => item !== null && item !== 'none')
  return [...(receiver ? [{ name: RECEIVER, type: receiver }] : []), ...parameters].map(({ name, type }) => ({ name, type, value: '' }))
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
