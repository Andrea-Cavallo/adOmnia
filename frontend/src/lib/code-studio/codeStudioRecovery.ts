import { forgetGoIDEBuffer, rememberGoIDEBuffer } from '@/lib/code-studio-api'
import { isRemoteSessionId } from '@/lib/code-studio/remoteSession'

const REMEMBER_DELAY_MS = 750

interface PendingRecovery {
  timer: ReturnType<typeof setTimeout>
  write: () => void
}

const pending = new Map<string, PendingRecovery>()

function publishRecoveryError(detail: string | null): void {
  // Unit tests and headless tooling do not expose a DOM. Recovery must still
  // complete without leaving an unhandled rejection behind.
  if (typeof document === 'undefined') return
  document.dispatchEvent(new CustomEvent('adomnia:go-recovery-error', { detail }))
}

function key(sessionId: string, relativePath: string): string {
  return `${sessionId}\u0000${relativePath}`
}

/**
 * scheduleBufferRecovery salva il buffer non salvato dopo una pausa nella
 * digitazione. Il debounce evita di scrivere sul disco a ogni tasto premuto e
 * di trasformare la battitura in traffico IPC.
 */
export function scheduleBufferRecovery(sessionId: string, relativePath: string, content: string, diskToken: string): void {
  // Remote SSH (P5.4): the text of a file on a server is never copied into the recovery store of this
  // computer. Unsaved remote changes live in the editor only, so a crash loses them; saving is the only copy.
  if (isRemoteSessionId(sessionId)) return
  const id = key(sessionId, relativePath)
  const previous = pending.get(id)
  if (previous) clearTimeout(previous.timer)
  const write = () => {
    pending.delete(id)
    void rememberGoIDEBuffer(sessionId, relativePath, content, diskToken).then(
      () => publishRecoveryError(null),
      // Disco pieno, permessi negati, spazio di recupero esaurito: l'utente deve saperlo, il lavoro non è protetto.
      (error: unknown) => publishRecoveryError(`${relativePath}: ${error instanceof Error ? error.message : String(error)}`),
    )
  }
  pending.set(id, { timer: setTimeout(write, REMEMBER_DELAY_MS), write })
}

/**
 * cancelBufferRecovery annulla il salvataggio in attesa e scarta la copia di
 * recupero: si usa dopo un salvataggio riuscito o alla chiusura del documento.
 */
export function cancelBufferRecovery(sessionId: string, relativePath: string): void {
  if (isRemoteSessionId(sessionId)) return // nothing was ever remembered for a remote session
  const id = key(sessionId, relativePath)
  const previous = pending.get(id)
  if (previous) {
    clearTimeout(previous.timer)
    pending.delete(id)
  }
  void forgetGoIDEBuffer(sessionId, relativePath).catch(() => undefined)
}

/** flushBufferRecovery scrive subito i buffer ancora in attesa di debounce (chiusura finestra, cambio pannello). */
export function flushBufferRecovery(): void {
  for (const entry of [...pending.values()]) {
    clearTimeout(entry.timer)
    entry.write()
  }
}
