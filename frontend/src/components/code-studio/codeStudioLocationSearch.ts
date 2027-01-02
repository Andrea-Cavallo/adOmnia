import { monaco } from '@/lib/monacoRef'
import { requestLocations, type GoIDEEditorLocation, type GoIDELocationKind } from '@/lib/code-studio-lsp-api'
import { useCodeStudioStore } from '@/stores/codeStudio'
import { useStudioToastStore } from '@/stores/codeStudioToast'
import { documentForModel } from './codeStudioLanguageFeatures'

/** A fast answer shows no notice. */
const NOTICE_DELAY_MS = 400

export interface LocationQuery {
  sessionId: string
  documentId: string
  kind: GoIDELocationKind
  line: number
  column: number
}

let cancelPending: (() => void) | null = null

function activeDocument(): string | null {
  const { activeSessionId, activeDocumentBySession } = useCodeStudioStore.getState()
  return activeSessionId ? activeDocumentBySession[activeSessionId] ?? null : null
}

/** Calls cancel on Escape, on an edit of the document and when another file becomes active. */
function watchForCancel(documentId: string, cancel: () => void): () => void {
  const active = activeDocument()
  const unsubscribe = useCodeStudioStore.subscribe(() => { if (activeDocument() !== active) cancel() })
  const model = monaco.editor.getModels().find((candidate) => documentForModel(candidate)?.document.id === documentId)
  const edits = model?.onDidChangeContent(() => cancel())
  const onKeyDown = (event: KeyboardEvent) => { if (event.key === 'Escape') cancel() }
  window.addEventListener('keydown', onKeyDown, true)
  return () => {
    unsubscribe()
    edits?.dispose()
    window.removeEventListener('keydown', onKeyDown, true)
  }
}

/**
 * Finds the usages or the implementations of what is at a position, with a notice and a Cancel button when it takes
 * a while. Only one search runs at a time. The answer is null when the search was cancelled or replaced.
 */
export async function findLocations({ sessionId, documentId, kind, line, column }: LocationQuery): Promise<GoIDEEditorLocation[] | null> {
  cancelPending?.()
  const request = requestLocations(sessionId, documentId, kind, line, column)
  let cancelled = false
  let hideNotice: (() => void) | null = null
  const label = kind === 'implementation' ? 'Finding implementations…' : 'Finding usages…'
  const notice = setTimeout(() => { hideNotice = useStudioToastStore.getState().pushProgress(label, cancel) }, NOTICE_DELAY_MS)
  const stopWatching = watchForCancel(documentId, cancel)

  function finish(): void {
    clearTimeout(notice)
    stopWatching()
    hideNotice?.()
    if (cancelPending === cancel) cancelPending = null
  }
  function cancel(): void {
    if (cancelled) return
    cancelled = true
    finish()
    void request.cancel()
  }

  cancelPending = cancel
  try {
    const locations = await request
    return cancelled ? null : locations
  } catch (error) {
    if (cancelled) return null
    throw error
  } finally {
    finish()
  }
}
