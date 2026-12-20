import { DEFAULT_STUDIO_WORKSPACE_ID } from '@/lib/code-studio-workspaces-api'
import type { GoIDESession } from '@/lib/code-studio-api'
import type { GoIDEEditorDocument, GoIDEState } from './codeStudioTypes'

/** Sessioni del workspace Code Studio indicato; quelle senza workspace appartengono al predefinito. */
export function sessionsInWorkspace(sessions: readonly GoIDESession[], workspaceId: string): GoIDESession[] {
  return sessions.filter((session) => (session.workspaceId || DEFAULT_STUDIO_WORKSPACE_ID) === workspaceId)
}

/**
 * Sostituisce la sessione con la sua versione più recente. Le unità dei progetti grandi arrivano con
 * session.updated, che può precedere la risposta di OpenProject: la risposta più vecchia non la sovrascrive.
 */
export function replaceSession(sessions: GoIDESession[], next: GoIDESession): GoIDESession[] {
  const index = sessions.findIndex((session) => session.id === next.id)
  if (index < 0) return [...sessions, next]
  if (Date.parse(sessions[index].updatedAt) > Date.parse(next.updatedAt)) return sessions
  return sessions.map((session) => session.id === next.id ? next : session)
}

export function activeGoIDEDocument(state: GoIDEState): GoIDEEditorDocument | null {
  const sessionId = state.activeSessionId
  const documentId = sessionId ? state.activeDocumentBySession[sessionId] : null
  return state.documents.find((item) => item.document.id === documentId) ?? null
}

export function dirtyGoIDEDocuments(state: GoIDEState, sessionId: string): GoIDEEditorDocument[] {
  return state.documents.filter((item) => item.document.sessionId === sessionId && item.dirty)
}

/** Documento attivo di una sessione: il selector re-renderizza solo quando cambia quel documento. */
export function sessionGoIDEDocument(state: GoIDEState, sessionId: string): GoIDEEditorDocument | null {
  const documentId = state.activeDocumentBySession[sessionId] ?? null
  return state.documents.find((item) => item.document.id === documentId && item.document.sessionId === sessionId) ?? null
}

/** Path del documento attivo: primitiva, non ridisegna il pannello a ogni battuta. */
export function activeGoIDERelativePath(state: GoIDEState, sessionId: string): string {
  return sessionGoIDEDocument(state, sessionId)?.document.relativePath ?? ''
}

/**
 * Chiave dei documenti dirty (id separati da virgola). Stringa primitiva che
 * cambia solo quando l'insieme dei dirty cambia, non quando i buffer vengono
 * rigenerati a ogni battuta.
 */
export function goIDEDirtyKey(state: GoIDEState): string {
  let key = ''
  for (const item of state.documents) if (item.dirty) key += `${item.document.id},`
  return key
}

/** Tutti i documenti dirty della finestra (tutte le sessioni). */
export function goIDEDirtyDocuments(state: GoIDEState): GoIDEEditorDocument[] {
  return state.documents.filter((item) => item.dirty)
}
