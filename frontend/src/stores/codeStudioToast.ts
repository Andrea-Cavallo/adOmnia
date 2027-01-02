import { create } from 'zustand'

export type StudioToastKind = 'success' | 'info' | 'progress'

export interface StudioToast {
  id: number
  kind: StudioToastKind
  message: string
  /** Stops the work that a progress toast is about. */
  onCancel?: () => void
}

interface StudioToastState {
  toasts: StudioToast[]
  push: (message: string, kind?: StudioToastKind) => void
  /** Shows work that is still running; the returned function removes it. */
  pushProgress: (message: string, onCancel: () => void) => () => void
  dismiss: (id: number) => void
}

const MAX_TOASTS = 3
const TOAST_MS = 3500
const MAX_TOAST_MS = 8000
let nextId = 1

/** Keeps the last toasts; one with work still running stays, because it holds its Cancel button. */
function lastToasts(toasts: StudioToast[]): StudioToast[] {
  const excess = toasts.length - MAX_TOASTS
  const dropped = new Set(toasts.filter((toast) => toast.kind !== 'progress').slice(0, Math.max(0, excess)))
  return toasts.filter((toast) => !dropped.has(toast))
}

/** Feedback breve per le azioni riuscite e gli avvisi informativi (gli errori restano nei banner persistenti). */
export const useStudioToastStore = create<StudioToastState>((set, get) => ({
  toasts: [],
  push: (message, kind = 'success') => {
    const id = nextId++
    set((state) => ({ toasts: lastToasts([...state.toasts, { id, kind, message }]) }))
    // Un messaggio lungo resta il tempo di leggerlo: 3,5 s di base, fino a 8 s.
    setTimeout(() => get().dismiss(id), Math.min(TOAST_MS + message.length * 25, MAX_TOAST_MS))
  },
  pushProgress: (message, onCancel) => {
    const id = nextId++
    set((state) => ({ toasts: lastToasts([...state.toasts, { id, kind: 'progress', message, onCancel }]) }))
    return () => get().dismiss(id)
  },
  dismiss: (id) => set((state) => ({ toasts: state.toasts.filter((toast) => toast.id !== id) })),
}))

export function studioToast(message: string, kind: StudioToastKind = 'success') {
  useStudioToastStore.getState().push(message, kind)
}
