import { AlertTriangle, CheckCircle2, Info, Loader2, X, XCircle } from 'lucide-react'
import { useEffect } from 'react'
import { useStudioToastStore, type StudioToastKind } from '@/stores/toasts'

const ICONS: Record<StudioToastKind, { Icon: typeof Info, tone: string }> = {
  success: { Icon: CheckCircle2, tone: 'text-success' },
  info: { Icon: Info, tone: 'text-info' },
  progress: { Icon: Loader2, tone: 'animate-spin text-text-3' },
  error: { Icon: XCircle, tone: 'text-danger' },
  warning: { Icon: AlertTriangle, tone: 'text-warning' },
}

/**
 * Host dei toast dell'app: UN SOLO per webview (montato nei root: finestra principale,
 * finestre staccate, finestre agenti), mai dentro i pannelli — i pannelli keep-alive
 * resterebbero montati in parallelo e duplicerebbero i toast.
 * Errori e avvisi restano finché non li chiudi con la X o con Escape (Escape chiude il più
 * recente, senza rubarlo a dialoghi, menu e popover aperti).
 */
export function ToastStack() {
  const toasts = useStudioToastStore((state) => state.toasts)
  const dismiss = useStudioToastStore((state) => state.dismiss)
  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if (event.key !== 'Escape') return
      if (document.querySelector('[role="dialog"], [role="menu"], [role="listbox"], [aria-modal="true"]')) return
      const store = useStudioToastStore.getState()
      const sticky = store.toasts.filter((toast) => toast.kind === 'error' || toast.kind === 'warning')
      const latest = sticky[sticky.length - 1]
      if (latest) store.dismiss(latest.id)
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [])
  if (toasts.length === 0) return null
  return (
    <div role="status" aria-live="polite" className="fixed bottom-8 right-4 z-[9000] flex max-h-[calc(100vh-7rem)] max-w-[420px] flex-col gap-2 overflow-y-auto">
      {toasts.map((toast) => {
        const { Icon, tone } = ICONS[toast.kind]
        const isSticky = toast.kind === 'error' || toast.kind === 'warning'
        return (
          <div key={toast.id} role={isSticky ? 'alert' : undefined} className={`toast-enter flex items-start gap-2 rounded-lg border bg-surface-1/95 px-3 py-2 text-xs shadow-2xl shadow-black/40 backdrop-blur-md ${toast.kind === 'error' ? 'border-danger/40' : toast.kind === 'warning' ? 'border-warning/40' : 'border-border-2'}`}>
            <Icon size={14} className={`mt-px shrink-0 ${tone}`} />
            <div className="min-w-0 flex-1">
              <span className={isSticky ? 'block whitespace-pre-wrap text-text-1 [overflow-wrap:anywhere]' : 'line-clamp-3 whitespace-pre-wrap [overflow-wrap:anywhere]'} title={isSticky ? undefined : toast.message}>{toast.message}</span>
              {!!toast.actions?.length && (
                <div className="mt-1.5 flex flex-wrap gap-1.5">
                  {toast.actions.map((action) => (
                    <button key={action.label} type="button" onClick={() => void action.run()}
                      className={action.primary
                        ? 'h-6 rounded bg-accent px-2 text-[11px] font-medium text-white transition-colors hover:bg-accent/85'
                        : 'h-6 rounded border border-border-2 px-2 text-[11px] font-medium text-text-1 transition-colors hover:bg-surface-2'}>
                      {action.label}
                    </button>
                  ))}
                </div>
              )}
            </div>
            {toast.onCancel
              ? <button type="button" onClick={toast.onCancel} className="shrink-0 rounded px-1.5 py-0.5 text-accent hover:bg-surface-2">Cancel</button>
              : <button type="button" aria-label="Dismiss" onClick={() => dismiss(toast.id)} className="grid h-5 w-5 shrink-0 place-items-center rounded text-text-4 hover:bg-surface-2 hover:text-text-1"><X size={11} /></button>}
          </div>
        )
      })}
    </div>
  )
}
