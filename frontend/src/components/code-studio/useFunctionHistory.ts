import { useState } from 'react'
import { getGoIDEFileAtRevision } from '@/lib/code-studio-vcs-api'
import type { ExplainTarget } from '@/lib/code-studio/explainTarget'
import { headRange } from '@/lib/code-studio/headRange'
import { useCodeStudioStore, type GoIDEEditorDocument } from '@/stores/codeStudio'
import { useCodeStudioLspStore } from '@/stores/codeStudioLsp'
import { useCodeStudioVCSStore } from '@/stores/codeStudioVcs'

export interface HeadRange { start: number; end: number }

/**
 * Cerca le righe che la funzione occupa in HEAD, le sole che git log -L conosce. find è null senza
 * repository o in un progetto non autorizzato; restituisce null se non c'è una storia da mostrare.
 */
export function useFunctionHistory({ document, buffer }: GoIDEEditorDocument, target: ExplainTarget | null): {
  find: (() => Promise<HeadRange | null>) | null
  disabledReason: string | null
} {
  const { sessionId, relativePath, external } = document
  const trusted = useCodeStudioStore((state) => state.sessions.some((session) => session.id === sessionId && session.project.authorization === 'tooling-permitted'))
  const available = useCodeStudioVCSStore((state) => state.status[sessionId]?.available ?? false)
  const head = useCodeStudioVCSStore((state) => state.status[sessionId]?.head)
  // Vale per quella funzione, com'è ora, e fino al prossimo commit.
  const [missing, setMissing] = useState<{ target: ExplainTarget; head: string | undefined } | null>(null)
  if (!target || !trusted || !available || external) return { find: null, disabledReason: null }

  const find = async () => {
    try {
      const range = headRange(await getGoIDEFileAtRevision(sessionId, relativePath, 'HEAD'), buffer, target.line)
      if (!range) setMissing({ target, head })
      return range
    } catch (error) {
      useCodeStudioLspStore.setState({ message: `Git history: ${error instanceof Error ? error.message : String(error)}` })
      return null
    }
  }
  return { find, disabledReason: missing?.target === target && missing.head === head ? 'No commits for this function yet' : null }
}
