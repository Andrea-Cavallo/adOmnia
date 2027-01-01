import { useEffect, useState } from 'react'
import { requestExpandHierarchy, requestPrepareHierarchy, type GoIDEHierarchyItem } from '@/lib/code-studio-lsp-api'
import type { ExplainTarget } from '@/lib/code-studio/explainTarget'
import { flushCodeStudioDocument } from './codeStudioLspSync'

/** null: conteggio non disponibile, da non mostrare. */
export interface CallCounts { callers: number | null; calls: number | null; callerItems: GoIDEHierarchyItem[] }

const NO_COUNTS: CallCounts = { callers: null, calls: null, callerItems: [] }
/** Il backend si ferma a questo numero di figli (maxHierarchyChildren in lsp_hierarchy.go). */
const BACKEND_CAP = 200

export function countLabel(count: number, noun: 'caller' | 'call'): string {
  return `${count}${count >= BACKEND_CAP ? '+' : ''} ${noun}${count === 1 ? '' : 's'}`
}

/** Chiamanti e chiamate dal language server; un server senza call hierarchy lascia i conteggi a null. */
export async function loadCallCounts(sessionId: string, documentId: string, target: ExplainTarget): Promise<CallCounts> {
  try {
    await flushCodeStudioDocument(documentId)
    const [root] = await requestPrepareHierarchy(sessionId, documentId, 'call', target.line, target.column)
    if (!root) return NO_COUNTS
    const [incoming, outgoing] = await Promise.allSettled([
      requestExpandHierarchy(sessionId, 'incoming', root.token),
      requestExpandHierarchy(sessionId, 'outgoing', root.token),
    ])
    const callerItems = incoming.status === 'fulfilled' ? incoming.value : null
    return {
      callers: callerItems?.length ?? null,
      calls: outgoing.status === 'fulfilled' ? outgoing.value.length : null,
      callerItems: callerItems ?? [],
    }
  } catch {
    return NO_COUNTS
  }
}

/** La richiesta di ogni funzione mostrata, anche non ancora conclusa. */
const lookups = new WeakMap<ExplainTarget, Promise<CallCounts>>()

/** I chiamanti della funzione appena arrivano; nessuno se il language server non è stato interrogato. */
export async function callerItemsOf(target: ExplainTarget): Promise<GoIDEHierarchyItem[]> {
  return (await lookups.get(target))?.callerItems ?? []
}

/** Una sola richiesta per funzione; la risposta vale solo per il target che l'ha chiesta. */
export function useCallCounts(sessionId: string, documentId: string, target: ExplainTarget | null, ready: boolean): CallCounts {
  const [loaded, setLoaded] = useState<{ target: ExplainTarget; counts: CallCounts } | null>(null)
  useEffect(() => {
    if (!target || !ready) return
    let stale = false
    const lookup = loadCallCounts(sessionId, documentId, target)
    lookups.set(target, lookup)
    void lookup.then((counts) => { if (!stale) setLoaded({ target, counts }) })
    return () => { stale = true }
  }, [sessionId, documentId, target, ready])
  return ready && loaded && loaded.target === target ? loaded.counts : NO_COUNTS
}
