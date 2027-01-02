/** I documenti aperti con ciò che si sta ancora scrivendo: l'editor lo porta nello store con un po' di ritardo. */
import { flushBufferSync } from '@/lib/code-studio/codeStudioBufferSync'
import { useCodeStudioStore, type GoIDEEditorDocument } from './codeStudio'

const ofSession = (sessionId: string): GoIDEEditorDocument[] => useCodeStudioStore.getState().documents.filter(({ document }) => document.sessionId === sessionId)

/** Porta nello store ciò che si sta ancora scrivendo. */
export function flushTyping(sessionId: string): void {
  for (const { document } of ofSession(sessionId)) flushBufferSync(document.id)
}

export function freshDocuments(sessionId: string): GoIDEEditorDocument[] {
  flushTyping(sessionId)
  return ofSession(sessionId)
}
