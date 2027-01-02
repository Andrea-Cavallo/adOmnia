import * as AIEngine from '../../../bindings/github.com/Andrea-Cavallo/adOmnia/aiengine'
import { ensureAIConfigured } from '@/lib/aiEngine'
import { createAIRedactor } from '@/lib/aiRedaction'
import { isLocalAIProvider } from '@/lib/code-studio-api'
import { useSettingsStore } from '@/stores/settings'
import { blockedByPolicy } from './aiPolicyGate'

interface CodeQuestion {
  sessionId: string
  relativePath: string
  maxTokens: number
  /**
   * Oscura ogni pezzo da solo con redact, prima di tagliarlo o unirlo ad altro: dopo, un segreto a metà
   * o non più a inizio riga non si riconosce.
   */
  build: (redact: (text: string) => string, local: boolean) => Promise<{ system: string; user: string }>
  /** Annullata prima dell'invio, la richiesta non parte. */
  signal?: AbortSignal
}

/**
 * Il cancello di ogni domanda sul codice: policy del file, segreti oscurati, una sola richiesta al provider
 * configurato. restore rimette i segreti, solo per ciò che si mostra o si esegue in locale.
 */
export async function askAboutCode({ sessionId, relativePath, maxTokens, build, signal }: CodeQuestion): Promise<{ answer: string; restore: (text: string) => string }> {
  const ai = useSettingsStore.getState().settings.ai
  const local = isLocalAIProvider(ai)
  const blocked = await blockedByPolicy(sessionId, relativePath, local)
  if (blocked) throw new Error(`Not sent: ${blocked}.`)
  const redactor = createAIRedactor()
  const prompt = await build(redactor.redact, local)
  await ensureAIConfigured()
  // Le regole del progetto sono state verificate per quel provider, non per uno scelto nel frattempo.
  const now = useSettingsStore.getState().settings.ai
  if (now.provider !== ai.provider || now.baseURL !== ai.baseURL || now.model !== ai.model) throw new Error('Not sent: the AI settings changed while preparing the request. Try again.')
  signal?.throwIfAborted()
  const answer = await AIEngine.Complete(redactor.redact(prompt.system), redactor.redact(prompt.user), maxTokens)
  return { answer, restore: redactor.restore }
}
