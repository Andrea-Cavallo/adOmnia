/** I tipi, le costanti e le variabili di package usati dal codice Go inviato: senza, la simulazione li indovinerebbe. */
import { listGoIDEAIExcludedPaths } from '@/lib/code-studio-api'
import { requestUsedDefinitions, type GoIDEQuickDefinition } from '@/lib/code-studio-lsp-api'
import { wholeLines } from '@/lib/code-studio/fakeRunSource'
import type { FakeRunSource } from '@/lib/code-studio/fakeRunTypes'
import { projectRelativePath } from '@/lib/code-studio/projectPath'
import { isStandardLibraryPath } from '@/lib/code-studio/standardLibrary'
import { maskText } from '@/lib/code-studio/signatureText'
import { freshDocuments } from '@/stores/codeStudioFreshDocuments'

/** Un tipo usato da un tipo usato da una funzione: oltre si dice solo il nome. */
const MAX_LEVELS = 2
const MAX_DECLARATIONS = 30
/** Quanti simboli si chiedono per ogni pezzo di codice. */
const MAX_SYMBOLS = 300
export const EXCLUDED_DECLARATION = "a type or value excluded by this project's AI rules"
export const TYPES_UNKNOWN = 'the types and values it uses'
const OTHER_MODULES = 'types and values of other modules'

const NOT_A_SYMBOL = new Set(('break case chan const continue default defer else fallthrough for func go goto if import interface map package range return select struct switch type var '
  + 'any bool byte comparable complex64 complex128 error float32 float64 int int8 int16 int32 int64 rune string uint uint8 uint16 uint32 uint64 uintptr true false iota nil '
  + 'append cap clear close complex copy delete imag len make max min new panic print println real recover').split(' '))

interface Symbol { name: string; startLine: number; startColumn: number; endLine: number; endColumn: number }

/** I nomi nel codice, ognuno una volta: stringhe e commenti non contano. */
export function symbolsIn({ startLine, code }: FakeRunSource): Symbol[] {
  const found = new Map<string, Symbol>()
  maskText(code, 'go').masked.split('\n').forEach((text, index) => {
    for (const { 0: name, index: at } of text.matchAll(/(?<![\p{L}\p{N}_])[\p{L}_][\p{L}\p{N}_]*/gu)) {
      if (found.has(name) || NOT_A_SYMBOL.has(name) || /^_+$/.test(name)) continue
      found.set(name, { name, startLine: startLine + index, startColumn: at + 1, endLine: startLine + index, endColumn: at + 1 + name.length })
    }
  })
  return [...found.values()].slice(0, MAX_SYMBOLS)
}

const holds = ({ path, startLine, code }: FakeRunSource, otherPath: string, line: number): boolean => path === otherPath && line >= startLine && line < startLine + code.split('\n').length

/** La dichiarazione come si legge nell'editor; null se non c'è tutta o se il server non ha ancora le ultime modifiche. */
function declarationOf(sessionId: string, path: string, symbol: string, { found, truncated, code, startLine }: GoIDEQuickDefinition): FakeRunSource | null {
  if (!found || truncated || !code.trim()) return null
  const open = freshDocuments(sessionId).find(({ document }) => document.relativePath === path)
  const whole = open ? wholeLines(open.buffer, code, startLine) : code.replace(/\r\n/g, '\n')
  // Di un campo conta il tipo che lo contiene.
  const name = /^type\s+([\p{L}\p{N}_]+)/mu.exec(code)?.[1] ?? symbol
  return whole ? { path, name, startLine, code: whole } : null
}

/** type, var, const, func o import. */
const kindOf = (code: string): string => /^\w+/.exec(maskText(code, 'go').masked.trimStart())?.[0] ?? ''

interface Reading {
  sessionId: string
  projectRoot: string
  local: boolean
  /** Le funzioni inviate. */
  sources: FakeRunSource[]
  /** Quanti caratteri si possono ancora inviare. */
  room: number
  abandoned: () => boolean
}

export async function readDeclarations({ sessionId, projectRoot, local, sources, room, abandoned }: Reading): Promise<{ declared: FakeRunSource[]; unread: string[] }> {
  const declared: FakeRunSource[] = []
  const unread = new Set<string>()
  const seen = new Set<string>()
  let left = room
  let level = sources.filter(({ path }) => !/^(?:\/|[A-Za-z]:)/.test(path))

  const keep = (path: string, symbol: string, definition: GoIDEQuickDefinition, depth: number): void => {
    const key = `${path}:${definition.startLine || definition.location.range.startLine}`
    if (seen.has(key)) return
    seen.add(key)
    // Le funzioni le segue già l'elenco delle chiamate; una usata come valore resta fuori, e si dice.
    const declaration = depth > MAX_LEVELS || kindOf(definition.code) === 'func' || declared.length >= MAX_DECLARATIONS ? null : declarationOf(sessionId, path, symbol, definition)
    if (!declaration || declaration.code.length > left) {
      unread.add(symbol)
      return
    }
    left -= declaration.code.length
    declared.push(declaration)
    next.push(declaration)
  }

  let next: FakeRunSource[] = []
  // Un giro in più, solo per dire quali dichiarazioni restano oltre il limite.
  for (let depth = 1; depth <= MAX_LEVELS + 1 && level.length > 0 && !abandoned(); depth++) {
    const answers = await Promise.all(level.map(async (source) => {
      const symbols = symbolsIn(source)
      const definitions = symbols.length === 0 ? [] : await requestUsedDefinitions(sessionId, source.path, symbols).catch(() => null)
      if (!definitions) unread.add(TYPES_UNKNOWN)
      return (definitions ?? []).map((definition, index) => ({ symbol: symbols[index].name, definition }))
    }))
    const used = answers.flat()
      // Un package, o il suo import, non è una dichiarazione da leggere.
      .filter(({ definition: { location, found, code } }) => location.path && (found ? kindOf(code) !== 'import' : projectRelativePath(projectRoot, location.path) === null))
      .map(({ symbol, definition }) => ({ symbol, definition, path: projectRelativePath(projectRoot, definition.location.path) }))
    if (used.some(({ path, definition }) => path === null && !isStandardLibraryPath(definition.location.path))) unread.add(OTHER_MODULES)
    const outside = used.flatMap(({ symbol, definition, path }) => {
      const line = definition.location.range.startLine
      return path === null || [...sources, ...declared].some((source) => holds(source, path, line)) ? [] : [{ symbol, definition, path }]
    })
    const paths = [...new Set(outside.map(({ path }) => path))]
    const excluded = new Set(paths.length > 0 ? await listGoIDEAIExcludedPaths(sessionId, paths, local) : [])
    next = []
    for (const { symbol, definition, path } of outside) {
      if (excluded.has(path)) unread.add(EXCLUDED_DECLARATION)
      else keep(path, symbol, definition, depth)
    }
    level = next
  }
  if (abandoned()) unread.add(TYPES_UNKNOWN)
  return { declared, unread: [...unread] }
}
