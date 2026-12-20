import { create } from 'zustand'

export type StudioToastKind = 'success' | 'info'

export interface StudioToast {
  id: number
  kind: StudioToastKind
  message: string
}

interface StudioToastState {
  toasts: StudioToast[]
  push: (message: string, kind?: StudioToastKind) => void
  dismiss: (id: number) => void
}

const MAX_TOASTS = 3
const TOAST_MS = 3500
const MAX_TOAST_MS = 8000
let nextId = 1

/** Feedback breve per le azioni riuscite e gli avvisi informativi (gli errori restano nei banner persistenti). */
export const useStudioToastStore = create<StudioToastState>((set, get) => ({
  toasts: [],
  push: (message, kind = 'success') => {
    const id = nextId++
    set((state) => ({ toasts: [...state.toasts, { id, kind, message }].slice(-MAX_TOASTS) }))
    // Un messaggio lungo resta il tempo di leggerlo: 3,5 s di base, fino a 8 s.
    setTimeout(() => get().dismiss(id), Math.min(TOAST_MS + message.length * 25, MAX_TOAST_MS))
  },
  dismiss: (id) => set((state) => ({ toasts: state.toasts.filter((toast) => toast.id !== id) })),
}))

export function studioToast(message: string, kind: StudioToastKind = 'success') {
  useStudioToastStore.getState().push(message, kind)
}
