import { create } from 'zustand'

export type StudioToastKind = 'success' | 'info' | 'progress' | 'error' | 'warning'

/** Un passo che il toast propone accanto al messaggio (Install…, Retry…): l'app guida verso la soluzione. */
export interface StudioToastAction {
  label: string
  primary?: boolean
  run: () => void | Promise<void>
}

export interface StudioToast {
  id: number
  kind: StudioToastKind
  message: string
  /** Stops the work that a progress toast is about. */
  onCancel?: () => void
  /** Actions offered next to an error or warning message. */
  actions?: readonly StudioToastAction[]
  /**
   * Chi sta segnalando il problema: token → cosa fare quando l'utente chiude il toast con la X.
   * Più pannelli possono segnalare lo stesso messaggio: condividono un solo toast, che resta
   * finché almeno uno lo segnala.
   */
  owners?: ReadonlyMap<number, () => void>
}

interface StudioToastState {
  toasts: StudioToast[]
  /** Ritorna l'id del toast; un errore o avviso già mostrato con lo stesso messaggio keep il suo id. */
  push: (message: string, kind?: StudioToastKind, options?: { actions?: readonly StudioToastAction[]; owner?: number; onDismiss?: () => void }) => number
  /** Shows work that is still running; the returned function removes it. */
  pushProgress: (message: string, onCancel: () => void) => () => void
  /** L'utente ha chiuso il toast: esegue l'onDismiss di ogni owner, poi lo rimuove. */
  dismiss: (id: number) => void
  /** Un owner non segnala più il problema: il toast sparisce quando non lo segnala più nessuno. */
  release: (id: number, owner: number) => void
}

const MAX_TOASTS = 3
const TOAST_MS = 3500
const MAX_TOAST_MS = 8000
let nextId = 1

/** Errori e avvisi sono persistenti (si chiudono con la X); solo loro conducono il dedup per messaggio. */
function isSticky(kind: StudioToastKind): boolean {
  return kind === 'error' || kind === 'warning'
}

/**
 * Tiene gli ultimi toast; il feedback transitorio (success/info) cede il posto per primo.
 * Errori e avvisi non vengono mai buttati via da soli: restano finché i loro owner li segnalano
 * o l'utente li chiude, e la pila scorre se sono molti.
 */
function lastToasts(toasts: StudioToast[]): StudioToast[] {
  const excess = toasts.length - MAX_TOASTS
  if (excess <= 0) return toasts
  const dropped = new Set(toasts.filter((toast) => toast.kind === 'success' || toast.kind === 'info').slice(0, excess))
  return toasts.filter((toast) => !dropped.has(toast))
}

/** Feedback breve per le azioni riuscite e gli avvisi informativi; errori e avvisi sono toast persistenti con la X. */
export const useStudioToastStore = create<StudioToastState>((set, get) => ({
  toasts: [],
  push: (message, kind = 'success', options) => {
    const { actions, owner, onDismiss } = options ?? {}
    if (isSticky(kind)) {
      // Lo stesso problema segnalato da più pannelli (finestra e pannello) resta un solo toast.
      const existing = get().toasts.find((toast) => toast.kind === kind && toast.message === message)
      if (existing) {
        if (owner !== undefined && onDismiss && !existing.owners?.has(owner)) {
          set((state) => ({
            toasts: state.toasts.map((toast) => toast.id === existing.id
              ? { ...toast, owners: new Map(toast.owners).set(owner, onDismiss) }
              : toast),
          }))
        }
        return existing.id
      }
    }
    const id = nextId++
    const toast: StudioToast = {
      id,
      kind,
      message,
      actions,
      owners: owner !== undefined && onDismiss ? new Map([[owner, onDismiss]]) : undefined,
    }
    set((state) => ({ toasts: lastToasts([...state.toasts, toast]) }))
    if (kind === 'success' || kind === 'info') {
      // Un messaggio lungo resta il tempo di leggerlo: 3,5 s di base, fino a 8 s. Errori e avvisi restano finché non li chiudi.
      setTimeout(() => get().dismiss(id), Math.min(TOAST_MS + message.length * 25, MAX_TOAST_MS))
    }
    return id
  },
  pushProgress: (message, onCancel) => {
    const id = nextId++
    set((state) => ({ toasts: lastToasts([...state.toasts, { id, kind: 'progress', message, onCancel }]) }))
    return () => get().dismiss(id)
  },
  dismiss: (id) => {
    const toast = get().toasts.find((item) => item.id === id)
    if (!toast) return
    set((state) => ({ toasts: state.toasts.filter((item) => item.id !== id) }))
    toast.owners?.forEach((onDismiss) => onDismiss())
  },
  release: (id, owner) => set((state) => ({
    toasts: state.toasts.flatMap((toast) => {
      if (toast.id !== id || !toast.owners?.has(owner)) return [toast]
      const owners = new Map(toast.owners)
      owners.delete(owner)
      return owners.size === 0 ? [] : [{ ...toast, owners }]
    }),
  })),
}))

export function studioToast(message: string, kind: StudioToastKind = 'success') {
  useStudioToastStore.getState().push(message, kind)
}
