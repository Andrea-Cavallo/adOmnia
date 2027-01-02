import { useMemo } from 'react'
import { create } from 'zustand'
import { readExplanation } from '@/lib/code-studio/explainCache'
import type { Explanation } from '@/lib/code-studio/explainPrompt'
import { explainKey, type ScopedExplainTarget } from '@/lib/code-studio/explainTarget'
import { isRemoteSessionId } from '@/lib/code-studio/remoteSession'
import { useCodeStudioStore, type GoIDEEditorDocument } from '@/stores/codeStudio'
import { explainFunction, type ExplainInput } from './explainFunction'
import { callerItemsOf } from './useCallCounts'

interface ExplainRequest {
  status: 'idle' | 'loading' | 'error'
  /** L'ultima riuscita: resta visibile durante Regenerate, dopo un errore e se lo storage è pieno. */
  explanation: Explanation | null
  error: string | null
}

const NO_REQUEST: ExplainRequest = { status: 'idle', explanation: null, error: null }
const MAX_SETTLED = 50

/** Richieste per sessione e funzione, fuori dalla scheda: cambiare funzione o tab non le perde. */
const useExplainRequests = create<{ requests: ReadonlyMap<string, ExplainRequest> }>(() => ({ requests: new Map() }))

function setRequest(key: string, request: ExplainRequest): void {
  const requests = new Map(useExplainRequests.getState().requests)
  requests.delete(key)
  requests.set(key, request)
  // Escono le concluse più vecchie, mai quelle in attesa.
  const settled = [...requests].filter(([, { status }]) => status !== 'loading')
  for (const [old] of settled.slice(0, Math.max(0, settled.length - MAX_SETTLED))) requests.delete(old)
  useExplainRequests.setState({ requests })
}

async function requestExplanation(key: string, input: ExplainInput, previous: Explanation | null): Promise<void> {
  if (useExplainRequests.getState().requests.get(key)?.status === 'loading') return
  setRequest(key, { status: 'loading', explanation: previous, error: null })
  try {
    setRequest(key, { status: 'idle', explanation: await explainFunction(input), error: null })
  } catch (error) {
    setRequest(key, { status: 'error', explanation: previous, error: error instanceof Error ? error.message : String(error) })
  }
}

/** Spiegazione della funzione, dalla richiesta in corso o dalla cache; explain è null senza un progetto o su un server. */
export function useExplanation(document: GoIDEEditorDocument, target: ScopedExplainTarget | null): ExplainRequest & { explain: (() => void) | null } {
  const { sessionId, relativePath, language } = document.document
  const projectPath = useCodeStudioStore((state) => state.sessions.find((session) => session.id === sessionId)?.project.realPath)
  // La chiave contiene il corpo: una risposta per il testo di prima non compare accanto a quello nuovo.
  const cacheKey = target && projectPath ? explainKey(projectPath, relativePath, target) : null
  const key = cacheKey && `${sessionId}\u0000${cacheKey}`
  const request = useExplainRequests((state) => (key ? state.requests.get(key) : undefined)) ?? NO_REQUEST
  const explanation = useMemo(() => request.explanation ?? (cacheKey ? readExplanation(cacheKey) : null), [request, cacheKey])
  const explain = key && target && projectPath && !isRemoteSessionId(sessionId)
    ? () => void requestExplanation(key, { sessionId, projectPath, relativePath, language, lines: document.buffer.split(/\r?\n/), target, callerItems: callerItemsOf(target) }, explanation)
    : null
  return { ...request, explanation, explain }
}
