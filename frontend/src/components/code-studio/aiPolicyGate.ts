import { getGoIDEAIPolicy, listGoIDEAIExcludedPaths } from '@/lib/code-studio-api'

/** null se il file può essere inviato all'AI; altrimenti il motivo del rifiuto (.adomnia/aiignore, policy). */
export async function blockedByPolicy(sessionId: string, relativePath: string, local: boolean): Promise<string | null> {
  const excluded = await listGoIDEAIExcludedPaths(sessionId, [relativePath], local)
  if (!excluded.includes(relativePath)) return null
  const policy = await getGoIDEAIPolicy(sessionId).catch(() => 'allowed')
  if (policy === 'off') return 'AI is turned off for this project (.adomnia/ai-policy.json)'
  if (policy === 'local-only') return 'this project allows only local AI models (.adomnia/ai-policy.json): use Ollama or a localhost endpoint'
  return `${relativePath} is excluded from AI by .adomnia/aiignore`
}
