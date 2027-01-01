import { useEffect, useRef, useState } from 'react'
import { getGoIDEFileAtRevision } from '@/lib/code-studio-vcs-api'
import type { ExplainTarget } from '@/lib/code-studio/explainTarget'
import { headRange } from '@/lib/code-studio/headRange'
import { useCodeStudioStore, type GoIDEEditorDocument } from '@/stores/codeStudio'
import { useCodeStudioLspStore } from '@/stores/codeStudioLsp'
import { useCodeStudioVCSStore } from '@/stores/codeStudioVcs'

export interface HeadRange { start: number; end: number }

/**
 * Cerca le righe che la funzione occupa in HEAD, le sole che git log -L conosce. find è null senza
 * repository o in un progetto non autorizzato; restituisce null se non c'è una storia da mostrare o
 * se nel frattempo la funzione è cambiata o la scheda si è chiusa.
 */
export function useFunctionHistory({ document, buffer }: GoIDEEditorDocument, target: ExplainTarget | null): {
  find: (() => Promise<HeadRange | null>) | null
  disabledReason: string | null
  busy: boolean
} {
  const { sessionId, relativePath, external } = document
  const trusted = useCodeStudioStore((state) => state.sessions.some((session) => session.id === sessionId && session.project.authorization === 'tooling-permitted'))
  const available = useCodeStudioVCSStore((state) => state.status[sessionId]?.available ?? false)
  const head = useCodeStudioVCSStore((state) => state.status[sessionId]?.head)
  // Vale per quella funzione, com'è ora, e fino al prossimo commit.
  const [missing, setMissing] = useState<{ target: ExplainTarget; head: string | undefined } | null>(null)
  const [searching, setSearching] = useState<ExplainTarget | null>(null)
  const lookup = useRef<symbol | null>(null)
  useEffect(() => () => { lookup.current = null }, [target])
  if (!target || !trusted || !available || external) return { find: null, disabledReason: null, busy: false }

  const find = async () => {
    if (lookup.current) return null
    const current = Symbol('lookup')
    lookup.current = current
    setSearching(target)
    try {
      const text = await getGoIDEFileAtRevision(sessionId, relativePath, 'HEAD')
      if (lookup.current !== current) return null
      const range = headRange(text, buffer, target.line)
      if (!range) setMissing({ target, head })
      return range
    } catch (error) {
      if (lookup.current !== current) return null
      useCodeStudioLspStore.setState({ message: `Git history: ${error instanceof Error ? error.message : String(error)}` })
      return null
    } finally {
      if (lookup.current === current) {
        lookup.current = null
        setSearching(null)
      }
    }
  }
  return { find, disabledReason: missing?.target === target && missing.head === head ? 'No commits for this function yet' : null, busy: searching === target }
}
