import { useEffect, useState } from 'react'
import { subscribeGoIDEEvents } from '@/lib/code-studio-api'
import { requestExpandHierarchy, requestPrepareHierarchy, type GoIDEHierarchyItem } from '@/lib/code-studio-lsp-api'
import type { ExplainTarget } from '@/lib/code-studio/explainTarget'
import { flushCodeStudioDocument } from './codeStudioLspSync'

/** null: conteggio non disponibile, da non mostrare. */
export interface CallCounts {
  callers: number | null
  calls: number | null
  callerItems: GoIDEHierarchyItem[]
  /** La ricerca dei chiamanti è fallita: diverso da un server che non li sa cercare. */
  failed?: boolean
}

const NO_COUNTS: CallCounts = { callers: null, calls: null, callerItems: [] }
const FAILED: CallCounts = { ...NO_COUNTS, failed: true }
/** MethodNotFound di JSON-RPC: il server non ha la call hierarchy, riprovare non serve. */
const UNSUPPORTED = /-32601\b/
/** Le modifiche su disco arrivano a gruppi, e il language server deve prima leggerle. */
const REFRESH_MS = 1000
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
      ...(incoming.status === 'rejected' && !UNSUPPORTED.test(String(incoming.reason)) && { failed: true }),
    }
  } catch (error) {
    return UNSUPPORTED.test(String(error)) ? NO_COUNTS : FAILED
  }
}

/** La richiesta di ogni funzione mostrata, anche non ancora conclusa. */
const lookups = new WeakMap<ExplainTarget, Promise<CallCounts>>()

/** Chi ha chiesto i chiamanti mentre il language server si avviava. */
const waiting = new WeakMap<ExplainTarget, (lookup: Promise<CallCounts>) => void>()

function setLookup(target: ExplainTarget, lookup: Promise<CallCounts>): void {
  lookups.set(target, lookup)
  waiting.get(target)?.(lookup)
  waiting.delete(target)
}

/** I chiamanti della funzione appena arrivano, anche aspettando l'avvio del server; fallisce se non si possono sapere. */
export async function callerItemsOf(target: ExplainTarget): Promise<GoIDEHierarchyItem[]> {
  const counts = await (lookups.get(target) ?? new Promise<CallCounts>((resolve) => { waiting.set(target, resolve) }))
  if (counts.failed) throw new Error('The callers are not known.')
  return counts.callerItems
}

/** Cambia, a scrittura ferma, quando i file del progetto cambiano su disco. */
function useDiskRevision(sessionId: string): number {
  const [revision, setRevision] = useState(0)
  useEffect(() => {
    let timer: number | undefined
    const unsubscribe = subscribeGoIDEEvents((event) => {
      if (event.sessionId !== sessionId || (event.type !== 'document.saved' && event.type !== 'files.changed')) return
      window.clearTimeout(timer)
      timer = window.setTimeout(() => setRevision((value) => value + 1), REFRESH_MS)
    })
    return () => { window.clearTimeout(timer); unsubscribe() }
  }, [sessionId])
  return revision
}

/**
 * Una sola richiesta per funzione mostrata, ripetuta quando cambiano i file; la risposta vale solo per
 * il target che l'ha chiesta. Tornare su una funzione dà un target nuovo: una ricerca fallita riparte.
 */
export function useCallCounts(sessionId: string, documentId: string, target: ExplainTarget | null, server: 'ready' | 'starting' | 'off'): CallCounts {
  const revision = useDiskRevision(sessionId)
  const [loaded, setLoaded] = useState<{ target: ExplainTarget; counts: CallCounts } | null>(null)
  useEffect(() => {
    if (!target) return
    if (server !== 'ready') {
      if (server === 'starting') lookups.delete(target)
      else setLookup(target, Promise.resolve(FAILED))
      return
    }
    let stale = false
    const lookup = loadCallCounts(sessionId, documentId, target)
    setLookup(target, lookup)
    void lookup.then((counts) => {
      // Un aggiornamento fallito non toglie i conteggi che si vedono.
      if (!stale) setLoaded((current) => (counts.failed && current?.target === target ? current : { target, counts }))
    })
    return () => { stale = true }
  }, [sessionId, documentId, target, server, revision])
  return server === 'ready' && loaded && loaded.target === target ? loaded.counts : NO_COUNTS
}
