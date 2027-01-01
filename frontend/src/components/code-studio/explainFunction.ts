import * as AIEngine from '../../../bindings/github.com/Andrea-Cavallo/adOmnia/aiengine'
import { ensureAIConfigured } from '@/lib/aiEngine'
import { createAIRedactor } from '@/lib/aiRedaction'
import { isLocalAIProvider, listGoIDEAIExcludedPaths } from '@/lib/code-studio-api'
import type { GoIDEHierarchyItem } from '@/lib/code-studio-lsp-api'
import { getGoIDELineHistory } from '@/lib/code-studio-vcs-api'
import { writeExplanation } from '@/lib/code-studio/explainCache'
import { EXPLAIN_MAX_TOKENS, buildExplainPrompt, parseExplanation, type Explanation } from '@/lib/code-studio/explainPrompt'
import { explainKey, type ExplainTarget } from '@/lib/code-studio/explainTarget'
import { useSettingsStore } from '@/stores/settings'
import { blockedByPolicy } from './aiPolicyGate'
import { sourceNotes } from './contextSource'

const MAX_CALLERS = 10
const MAX_COMMITS = 5

export interface ExplainInput {
  sessionId: string
  projectPath: string
  relativePath: string
  language: string
  lines: string[]
  dirty: boolean
  target: ExplainTarget
  callerItems: GoIDEHierarchyItem[]
}

/** I chiamanti che possono uscire: dentro il progetto e non esclusi dalle sue regole AI. */
async function allowedCallers(sessionId: string, items: GoIDEHierarchyItem[], local: boolean): Promise<string[]> {
  const callers = items.flatMap(({ name, location }) => location.relativePath && !location.external ? [{ name, path: location.relativePath }] : [])
  const excluded = new Set(await listGoIDEAIExcludedPaths(sessionId, [...new Set(callers.map(({ path }) => path))], local))
  return callers.filter(({ path }) => !excluded.has(path)).slice(0, MAX_CALLERS).map(({ path, name }) => `${path}: ${name}`)
}

/** Commit che hanno toccato la funzione. Git conosce solo il file salvato; senza Git si spiega lo stesso. */
async function commitMessages({ sessionId, relativePath, dirty, target }: ExplainInput): Promise<string[]> {
  if (dirty) return []
  const commits = await getGoIDELineHistory(sessionId, relativePath, target.startLine, target.endLine).catch(() => [])
  return commits.slice(0, MAX_COMMITS).map(({ message }) => message)
}

/** Chiede all'AI cosa fa la funzione e perché esiste. Parte solo da un click dell'utente. */
export async function explainFunction(input: ExplainInput): Promise<Explanation> {
  const { sessionId, projectPath, relativePath, language, lines, target, callerItems } = input
  const local = isLocalAIProvider(useSettingsStore.getState().settings.ai)
  const blocked = await blockedByPolicy(sessionId, relativePath, local)
  if (blocked) throw new Error(`Not sent: ${blocked}.`)
  const [callers, commits] = await Promise.all([allowedCallers(sessionId, callerItems, local), commitMessages(input)])
  const redactor = createAIRedactor()
  const prompt = buildExplainPrompt({
    // Un file di libreria ha un percorso assoluto, con il nome dell'utente: ne esce solo il nome.
    relativePath: /^(?:\/|[A-Za-z]:\/)/.test(relativePath) ? relativePath.slice(relativePath.lastIndexOf('/') + 1) : relativePath,
    language,
    // Prima del taglio alla lunghezza massima: un segreto tagliato a metà non si riconosce più.
    target: { ...target, body: redactor.redact(target.body) },
    comment: sourceNotes(lines, target.startLine),
    callers,
    commits,
  })
  await ensureAIConfigured()
  // Nessun restore: i segreti non tornano nella spiegazione, che viene salvata.
  const explanation = parseExplanation(await AIEngine.Complete(redactor.redact(prompt.system), redactor.redact(prompt.user), EXPLAIN_MAX_TOKENS))
  if (!explanation) throw new Error('The AI answer was not readable. Try again.')
  writeExplanation(explainKey(projectPath, relativePath, target), explanation)
  return explanation
}
