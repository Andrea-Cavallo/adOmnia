import { listGoIDEAIExcludedPaths } from '@/lib/code-studio-api'
import { requestExpandHierarchy, requestHierarchyPreview, requestPrepareHierarchy, type GoIDEHierarchyItem } from '@/lib/code-studio-lsp-api'
import type { ScopedExplainTarget } from '@/lib/code-studio/explainTarget'
import { STANDARD_LIBRARY } from '@/lib/code-studio/fakeRunParse'
import { wholeLines } from '@/lib/code-studio/fakeRunSource'
import type { FakeRunContext, FakeRunSource } from '@/lib/code-studio/fakeRunTypes'
import { projectRelativePath } from '@/lib/code-studio/projectPath'
import { isStandardLibraryPath } from '@/lib/code-studio/standardLibrary'
import { useCodeStudioStore } from '@/stores/codeStudio'
import { freshDocuments } from '@/stores/codeStudioFreshDocuments'
import { pathForAI } from './aiPolicyGate'
import { flushCodeStudioDocument } from './codeStudioLspSync'
import { readDeclarations, TYPES_UNKNOWN } from './fakeRunDeclarations'

const MAX_LEVELS = 2
/** Con la funzione stessa. */
const MAX_FUNCTIONS = 12
export const MAX_CONTEXT_CHARS = 24_000
const MAX_UNREAD = 60
export const CONTEXT_TIMEOUT_MS = 10_000
export const EXCLUDED_FUNCTION = "a function excluded by this project's AI rules"
const UNCHECKED_FUNCTION = 'a function whose file could not be checked'
export const CALLS_UNKNOWN = 'the functions it calls, because the language server did not list them'

interface ContextInput {
  sessionId: string
  documentId: string
  relativePath: string
  language: string
  target: ScopedExplainTarget
  local: boolean
}

interface Calls { called: FakeRunSource[]; unread: string[] }

const itemKey = ({ location: { uri, path, range } }: GoIDEHierarchyItem): string => `${uri || path}:${range.startLine}:${range.startColumn}`

/** Il server può rispondere con un altro simbolo vicino: le sue chiamate non sono quelle della funzione. */
function isTarget({ name, location: { path, range } }: GoIDEHierarchyItem, projectRoot: string, relativePath: string, target: ScopedExplainTarget): boolean {
  if ((projectRelativePath(projectRoot, path) ?? path.replace(/\\/g, '/')) !== relativePath) return false
  return range.startLine === target.line || (name === target.name && range.startLine >= target.startLine && range.startLine <= target.endLine)
}

/** Il codice intero di una funzione chiamata, come si vede nell'editor; null se non si può avere. */
async function readFunction(sessionId: string, path: string, { name, token }: GoIDEHierarchyItem): Promise<FakeRunSource | null> {
  const preview = await requestHierarchyPreview(sessionId, token).catch(() => null)
  if (!preview?.found || preview.truncated || !preview.code.trim()) return null
  const open = freshDocuments(sessionId).find(({ document }) => document.relativePath === path)
  // Il server può non avere ancora le ultime modifiche: meglio non letta che vecchia.
  const code = open ? wholeLines(open.buffer, preview.code, preview.startLine) : preview.code.replace(/\r\n/g, '\n')
  return code ? { path, name, startLine: preview.startLine, code } : null
}

function contains({ path, startLine, code }: FakeRunSource, otherPath: string, line: number): boolean {
  return path === otherPath && line >= startLine && line < startLine + code.split('\n').length
}

/** Le funzioni chiamate, un livello alla volta: ognuna una volta sola, anche se ricorsiva o chiamata da più parti. */
async function readCalls({ sessionId, documentId, relativePath, target, local }: ContextInput, projectRoot: string, abandoned: () => boolean): Promise<Calls | null> {
  // L'anteprima usa il testo del language server: deve avere le modifiche di tutti i file aperti.
  await Promise.all(freshDocuments(sessionId).map(({ document }) => flushCodeStudioDocument(document.id)))
  const roots = await requestPrepareHierarchy(sessionId, documentId, 'call', target.line, target.column).catch(() => [])
  const root = roots.find((item) => isTarget(item, projectRoot, relativePath, target))
  if (!root) return null

  const sources: FakeRunSource[] = [{ path: relativePath, name: target.name, startLine: target.startLine, code: target.body }]
  const unread = new Set<string>()
  const seen = new Set([itemKey(root)])
  let chars = target.body.length
  let level = [root]

  const read = async (path: string, item: GoIDEHierarchyItem): Promise<boolean> => {
    if (sources.some((source) => contains(source, path, item.location.range.startLine))) return true // Già dentro il codice inviato.
    if (sources.length >= MAX_FUNCTIONS) return false
    const source = await readFunction(sessionId, path, item)
    if (!source || chars + source.code.length > MAX_CONTEXT_CHARS) return false
    chars += source.code.length
    sources.push(source)
    return true
  }

  // Un giro in più, solo per dire quali funzioni restano oltre il limite.
  for (let depth = 1; depth <= MAX_LEVELS + 1 && level.length > 0 && !abandoned(); depth++) {
    const answers = await Promise.all(level.map(({ name, token }) => requestExpandHierarchy(sessionId, 'outgoing', token).catch(() => {
      unread.add(depth === 1 ? CALLS_UNKNOWN : `the functions called by ${name}`)
      return []
    })))
    const fresh = answers.flat().filter((item) => !seen.has(itemKey(item)) && seen.add(itemKey(item))).map((item) => ({ item, path: projectRelativePath(projectRoot, item.location.path) }))
    const paths = [...new Set(fresh.flatMap(({ path }) => (path === null ? [] : [path])))]
    const excluded = new Set(paths.length > 0 ? await listGoIDEAIExcludedPaths(sessionId, paths, local) : [])
    level = []
    for (const { item, path } of fresh) {
      if (abandoned()) return null
      if (path !== null && excluded.has(path)) unread.add(EXCLUDED_FUNCTION)
      else if (path !== null && depth <= MAX_LEVELS && await read(path, item)) level.push(item)
      else if (path === null && item.location.external && isStandardLibraryPath(item.location.path)) unread.add(STANDARD_LIBRARY)
      // Il nome esce solo se si sa di chi è il file: dentro il progetto e permesso, o di una libreria.
      else unread.add(path !== null || item.location.external ? item.name : UNCHECKED_FUNCTION)
    }
  }
  return { called: sources.slice(1), unread: [...unread] }
}

/** Quante voci stanno tra le ipotesi: le altre si contano. */
function shorten(unread: string[]): string[] {
  const more = unread.length - MAX_UNREAD
  return more > 0 ? [...unread.slice(0, MAX_UNREAD), `${more} more functions and types`] : unread
}

/** Il codice che la simulazione può leggere, ancora da oscurare. Senza language server resta la sola funzione, e unread lo dice. */
export async function collectFakeRunContext(input: ContextInput): Promise<FakeRunContext> {
  const { relativePath, language, target } = input
  if (target.body.length > MAX_CONTEXT_CHARS) throw new Error(`Not sent: the function is longer than ${MAX_CONTEXT_CHARS} characters.`)
  const code: FakeRunSource = { path: relativePath, name: target.name, startLine: target.startLine, code: target.body }
  const { sessionId, local } = input
  const projectRoot = useCodeStudioStore.getState().sessions.find(({ id }) => id === sessionId)?.project.realPath
  let expired = false
  let timer: ReturnType<typeof setTimeout> | undefined
  const timeout = new Promise<null>((resolve) => { timer = setTimeout(() => { expired = true; resolve(null) }, CONTEXT_TIMEOUT_MS) })
  const inTime = async <T>(work: Promise<T>): Promise<T | null> => Promise.race([work, timeout])
  const abandoned = () => expired
  try {
    const calls = (projectRoot ? await inTime(readCalls(input, projectRoot, abandoned)) : null) ?? { called: [], unread: [CALLS_UNKNOWN] }
    const sources = [code, ...calls.called]
    const room = MAX_CONTEXT_CHARS - sources.reduce((sum, source) => sum + source.code.length, 0)
    // Solo Go sa dare una dichiarazione intera; per gli altri linguaggi si dice che manca.
    const used = (projectRoot && language === 'go' ? await inTime(readDeclarations({ sessionId, projectRoot, local, sources, room, abandoned })) : null) ?? { declared: [], unread: [TYPES_UNKNOWN] }
    return {
      language,
      target: { ...code, path: pathForAI(relativePath) },
      called: calls.called,
      declared: used.declared,
      unread: shorten([...new Set([...calls.unread, ...used.unread])]),
    }
  } finally {
    clearTimeout(timer)
  }
}
