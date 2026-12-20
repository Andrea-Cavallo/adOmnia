import { useState } from 'react'
import { executeRequest } from '@/lib/executeRequest'
import { findRequestNode } from '@/lib/workspaceSplit'
import type { RequestItem, ScriptRunResult } from '@/lib/types'
import { useCollectionsStore } from '@/stores/collections'
import { useTabsStore } from '@/stores/tabs'
import type { LoadScriptEditing } from './LoadRequestScripts'

const NO_SCRIPTS: NonNullable<RequestItem['scripts']> = { pre: '', post: '', tests: '' }

const sameScripts = (a: RequestItem['scripts'], b: RequestItem['scripts']) =>
  (['pre', 'post', 'tests'] as const).every(phase => (a?.[phase] ?? '') === (b?.[phase] ?? ''))

/**
 * Scripts edited in the Performance Lab: they live on the lab's copy of the request, run once on a
 * real response through the same pipeline as Send, and are written back to the saved request only
 * when asked.
 */
export function useLabScripts(request: RequestItem, vars: Record<string, string>, collectionId: string | undefined, onRequestChange: ((request: RequestItem) => void) | undefined): LoadScriptEditing | undefined {
  const [running, setRunning] = useState(false)
  const [runs, setRuns] = useState<ScriptRunResult[] | null>(null)
  // null: the request is not saved in a collection (nothing to write back to).
  const savedScripts = useCollectionsStore(s => {
    const saved = collectionId ? findRequestNode(s.collections, request.id) : null
    return saved ? saved.scripts ?? NO_SCRIPTS : null
  })
  if (!onRequestChange) return undefined

  const save = () => {
    if (!collectionId) return
    const saved = useCollectionsStore.getState().hydratedRequest(request.id)
    if (!saved) return
    useCollectionsStore.getState().updateRequest(collectionId, { ...saved, scripts: structuredClone(request.scripts) })
    // Open API tabs of the same request that hold no edits follow, so a later Save there keeps the scripts.
    const tabs = useTabsStore.getState()
    for (const tab of tabs.tabs) {
      if (tab.tool || tab.dirty || tab.request.id !== request.id) continue
      tabs.updateRequest(tab.id, { ...tab.request, scripts: structuredClone(request.scripts) })
      tabs.markClean(tab.id)
    }
  }

  const runOnce = async () => {
    setRunning(true)
    setRuns(null)
    try {
      const result = await executeRequest(request, { ...vars }, { record: false })
      setRuns(result.scriptRuns.length > 0 ? result.scriptRuns : [{ phase: 'pre', passed: !result.response.error, durationMs: 0, tests: [], logs: [], error: result.response.error?.message ?? 'No script ran: this request has none.' }])
    } catch (error) {
      setRuns([{ phase: 'pre', passed: false, durationMs: 0, tests: [], logs: [], error: error instanceof Error ? error.message : String(error) }])
    } finally {
      setRunning(false)
    }
  }

  return {
    onChange: scripts => onRequestChange({ ...request, scripts }),
    onSave: collectionId && savedScripts !== null ? save : undefined,
    saved: savedScripts !== null && sameScripts(savedScripts, request.scripts),
    onRunOnce: () => void runOnce(),
    running,
    runs,
  }
}
