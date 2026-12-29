/**
 * Debounced sync between a Monaco model (source of truth) and the Zustand
 * document buffer (eventual cache).
 *
 * A keystroke marks the document dirty immediately and queues a buffer snapshot;
 * the snapshot runs after a typing pause, so the whole file is not copied and the
 * editor tree is not re-rendered on every key. `flushBufferSync` applies the
 * pending snapshot now — the save path calls it before reading the buffer.
 */

type Apply = () => void

const timers = new Map<string, ReturnType<typeof setTimeout>>()
const pending = new Map<string, Apply>()

const DELAY_MS = 200

export function queueBufferSync(documentId: string, apply: Apply, delayMs = DELAY_MS): void {
  const timer = timers.get(documentId)
  if (timer) clearTimeout(timer)
  pending.set(documentId, apply)
  timers.set(documentId, setTimeout(() => {
    timers.delete(documentId)
    pending.delete(documentId)
    apply()
  }, delayMs))
}

/** Applies the pending snapshot for one document now, before a save reads the buffer. */
export function flushBufferSync(documentId: string): void {
  const timer = timers.get(documentId)
  if (timer) clearTimeout(timer)
  timers.delete(documentId)
  const apply = pending.get(documentId)
  if (!apply) return
  pending.delete(documentId)
  apply()
}
