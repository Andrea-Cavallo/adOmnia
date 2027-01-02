import { listGoIDEAIExcludedPaths } from '@/lib/code-studio-api'
import type { GoIDEHierarchyItem } from '@/lib/code-studio-lsp-api'
import { getGoIDEFileAtRevision, getGoIDELineHistory } from '@/lib/code-studio-vcs-api'
import { writeExplanation } from '@/lib/code-studio/explainCache'
import { EXPLAIN_MAX_TOKENS, buildExplainPrompt, parseExplanation, type Explanation } from '@/lib/code-studio/explainPrompt'
import { explainKey, type ScopedExplainTarget } from '@/lib/code-studio/explainTarget'
import { headRange } from '@/lib/code-studio/headRange'
import { projectRelativePath } from '@/lib/code-studio/projectPath'
import { pathForAI } from './aiPolicyGate'
import { askAboutCode } from './askAI'
import { sourceNotes } from './contextSource'

const MAX_CALLERS = 10
const MAX_COMMITS = 5
export const CALLERS_TIMEOUT_MS = 10_000

export interface ExplainInput {
  sessionId: string
  projectPath: string
  relativePath: string
  language: string
  lines: string[]
  target: ScopedExplainTarget
  /** La ricerca può essere ancora in corso al click; fallisce se i chiamanti non si possono sapere. */
  callerItems: Promise<GoIDEHierarchyItem[]>
}

/** Aspetta la ricerca dei chiamanti, ma non oltre il limite; fallita o troppo lenta vale null. */
async function settledCallers(lookup: Promise<GoIDEHierarchyItem[]>): Promise<GoIDEHierarchyItem[] | null> {
  let timer: ReturnType<typeof setTimeout> | undefined
  const timeout = new Promise<null>((resolve) => { timer = setTimeout(() => resolve(null), CALLERS_TIMEOUT_MS) })
  try {
    return await Promise.race([lookup, timeout])
  } catch {
    return null
  } finally {
    clearTimeout(timer)
  }
}

/** I chiamanti che possono uscire: dentro il progetto e non esclusi dalle sue regole AI. Uno di cui non si sa il percorso non esce. */
async function allowedCallers(sessionId: string, projectPath: string, items: GoIDEHierarchyItem[], local: boolean): Promise<string[]> {
  const callers = items.flatMap(({ name, location }) => {
    const path = projectRelativePath(projectPath, location.path)
    return path === null ? [] : [{ name, path }]
  })
  const excluded = new Set(await listGoIDEAIExcludedPaths(sessionId, [...new Set(callers.map(({ path }) => path))], local))
  return callers.filter(({ path }) => !excluded.has(path)).slice(0, MAX_CALLERS).map(({ path, name }) => `${path}: ${name}`)
}

/** Commit che hanno toccato la funzione, cercati nelle righe che occupa in HEAD; senza Git si spiega lo stesso. */
async function commitMessages({ sessionId, relativePath, lines, target }: ExplainInput): Promise<string[]> {
  try {
    const head = await getGoIDEFileAtRevision(sessionId, relativePath, 'HEAD')
    const range = headRange(head, lines.join('\n'), target.line)
    if (!range) return []
    const commits = await getGoIDELineHistory(sessionId, relativePath, range.start, range.end)
    return commits.slice(0, MAX_COMMITS).map(({ message }) => message)
  } catch {
    return []
  }
}

/** Chiede all'AI cosa fa la funzione e perché esiste. Parte solo da un click dell'utente. */
export async function explainFunction(input: ExplainInput): Promise<Explanation> {
  const { sessionId, projectPath, relativePath, language, lines, target, callerItems } = input
  let callersKnown = true
  // Nessun restore: i segreti non tornano nella spiegazione, che viene salvata.
  const { answer } = await askAboutCode({
    sessionId,
    relativePath,
    maxTokens: EXPLAIN_MAX_TOKENS,
    build: async (redact, local) => {
      const [items, commits] = await Promise.all([settledCallers(callerItems), commitMessages(input)])
      callersKnown = items !== null
      const callers = await allowedCallers(sessionId, projectPath, items ?? [], local)
      return buildExplainPrompt({
        relativePath: pathForAI(relativePath),
        language,
        target: { ...target, body: redact(target.body) },
        comment: redact(sourceNotes(lines, target.startLine)),
        callers: callers.map((item) => redact(item)),
        commits: commits.map((item) => redact(item)),
      })
    },
  })
  const explanation = parseExplanation(answer)
  if (!explanation) throw new Error('The AI answer was not readable. Try again.')
  // Senza sapere i chiamanti il perché può mancare solo per questo: vale per ora, non va ricordata.
  if (callersKnown) writeExplanation(explainKey(projectPath, relativePath, target), explanation)
  return explanation
}
