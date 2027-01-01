import * as AIEngine from '../../../bindings/github.com/Andrea-Cavallo/adOmnia/aiengine'
import { ensureAIConfigured } from '@/lib/aiEngine'
import { createAIRedactor } from '@/lib/aiRedaction'
import { isLocalAIProvider, listGoIDEAIExcludedPaths } from '@/lib/code-studio-api'
import type { GoIDEHierarchyItem } from '@/lib/code-studio-lsp-api'
import { getGoIDEFileAtRevision, getGoIDELineHistory } from '@/lib/code-studio-vcs-api'
import { writeExplanation } from '@/lib/code-studio/explainCache'
import { EXPLAIN_MAX_TOKENS, buildExplainPrompt, parseExplanation, type Explanation } from '@/lib/code-studio/explainPrompt'
import { explainKey, type ScopedExplainTarget } from '@/lib/code-studio/explainTarget'
import { headRange } from '@/lib/code-studio/headRange'
import { isRemoteSessionId } from '@/lib/code-studio/remoteSession'
import { useSettingsStore } from '@/stores/settings'
import { blockedByPolicy, pathForAI } from './aiPolicyGate'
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

/** I chiamanti che possono uscire: dentro il progetto e non esclusi dalle sue regole AI. */
async function allowedCallers(sessionId: string, items: GoIDEHierarchyItem[], local: boolean): Promise<string[]> {
  const callers = items.flatMap(({ name, location }) => location.relativePath && !location.external ? [{ name, path: location.relativePath }] : [])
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
  // Il codice di un server non va mai a un provider AI da questo computer.
  if (isRemoteSessionId(sessionId)) throw new Error('Not sent: AI is not available for folders opened over SSH.')
  const ai = useSettingsStore.getState().settings.ai
  const local = isLocalAIProvider(ai)
  const blocked = await blockedByPolicy(sessionId, relativePath, local)
  if (blocked) throw new Error(`Not sent: ${blocked}.`)
  const [items, commits] = await Promise.all([settledCallers(callerItems), commitMessages(input)])
  const callers = await allowedCallers(sessionId, items ?? [], local)
  const redactor = createAIRedactor()
  const prompt = buildExplainPrompt({
    relativePath: pathForAI(relativePath),
    language,
    // Ogni prova da sola, prima che il prompt la tagli o le metta davanti un trattino: dopo, un
    // segreto a metà o non più a inizio riga non si riconosce.
    target: { ...target, body: redactor.redact(target.body) },
    comment: redactor.redact(sourceNotes(lines, target.startLine)),
    callers: callers.map((item) => redactor.redact(item)),
    commits: commits.map((item) => redactor.redact(item)),
  })
  await ensureAIConfigured()
  // Le regole del progetto sono state verificate per quel provider, non per uno scelto nel frattempo.
  const now = useSettingsStore.getState().settings.ai
  if (now.provider !== ai.provider || now.baseURL !== ai.baseURL || now.model !== ai.model) throw new Error('Not sent: the AI settings changed while preparing the request. Try again.')
  // Nessun restore: i segreti non tornano nella spiegazione, che viene salvata.
  const explanation = parseExplanation(await AIEngine.Complete(redactor.redact(prompt.system), redactor.redact(prompt.user), EXPLAIN_MAX_TOKENS))
  if (!explanation) throw new Error('The AI answer was not readable. Try again.')
  // Senza sapere i chiamanti il perché può mancare solo per questo: vale per ora, non va ricordata.
  if (items) writeExplanation(explainKey(projectPath, relativePath, target), explanation)
  return explanation
}
