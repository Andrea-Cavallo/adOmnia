import { useEffect, useRef, useState } from 'react'
import { useStudioToastStore, type StudioToastAction } from '@/stores/toasts'

let nextOwner = 1

/**
 * Mostra il problema di un pannello come toast invece che come barra in cima al pannello.
 * Il toast resta finché il problema c'è; la X lo chiude e, se `clear` c'è, pulisce lo stato che
 * lo ha sollevato. Più pannelli che segnalano lo stesso messaggio condividono lo stesso toast:
 * sparisce quando nessuno lo segnala più. Senza `clear` la X chiude solo il toast (lo stato
 * resta: lo mostra già altro, es. il tab dell'editor con data-save-state="error").
 * `kind` è 'error' di default; 'warning' per gli avvisi persistenti (es. agente offline).
 */
export function useErrorToast(
  error: string | null | undefined,
  clear?: () => void,
  actions?: readonly StudioToastAction[],
  kind: 'error' | 'warning' = 'error',
): void {
  const [owner] = useState(() => nextOwner++)
  const clearRef = useRef(clear)
  useEffect(() => { clearRef.current = clear })
  const actionsRef = useRef(actions)
  useEffect(() => { actionsRef.current = actions })
  useEffect(() => {
    if (!error) return
    const store = useStudioToastStore.getState()
    const id = store.push(error, kind, {
      actions: actionsRef.current,
      owner,
      onDismiss: () => clearRef.current?.(),
    })
    return () => store.release(id, owner)
  }, [error, kind, owner])
}
