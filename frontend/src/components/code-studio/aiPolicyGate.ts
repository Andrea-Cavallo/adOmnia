import { getGoIDEAIPolicy, isLocalAIProvider, listGoIDEAIExcludedPaths } from '@/lib/code-studio-api'
import { isRemoteSessionId } from '@/lib/code-studio/remoteSession'

/** null se il file può essere inviato all'AI; altrimenti il motivo del rifiuto (.adomnia/aiignore, policy). */
export async function blockedByPolicy(sessionId: string, relativePath: string, local: boolean): Promise<string | null> {
  if (isRemoteSessionId(sessionId)) return 'AI is not available for folders opened over SSH'
  const excluded = await listGoIDEAIExcludedPaths(sessionId, [relativePath], local)
  if (!excluded.includes(relativePath)) return null
  const policy = await getGoIDEAIPolicy(sessionId).catch(() => 'allowed')
  if (policy === 'off') return 'AI is turned off for this project (.adomnia/ai-policy.json)'
  if (policy === 'local-only') return 'this project allows only local AI models (.adomnia/ai-policy.json): use Ollama or a localhost endpoint'
  return `${relativePath} is excluded from AI by .adomnia/aiignore`
}

/** Il percorso di un file come può uscire: quello di una libreria è assoluto, con il nome dell'utente, e ne esce solo il nome. */
export function pathForAI(relativePath: string): string {
  return /^(?:\/|[A-Za-z]:\/)/.test(relativePath) ? relativePath.slice(relativePath.lastIndexOf('/') + 1) : relativePath
}

/** Dove va il codice con il provider configurato, da mostrare accanto al pulsante che lo invia. */
export function aiDestination(ai: Parameters<typeof isLocalAIProvider>[0], what: string): string {
  return isLocalAIProvider(ai) ? 'Runs on your local model' : `Sends ${what} to ${ai.provider}`
}
