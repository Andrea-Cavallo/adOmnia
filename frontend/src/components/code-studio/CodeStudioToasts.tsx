import { CheckCircle2, Info, X } from 'lucide-react'
import { useEffect } from 'react'
import { useStudioToastStore } from '@/stores/codeStudioToast'
import { useCodeStudioLspStore } from '@/stores/codeStudioLsp'

/** I messaggi informativi del Code Studio (lsp.message) diventano toast: niente barra che sposta l'editor. */
function forwardNotice(message: string | null): void {
  if (!message) return
  useStudioToastStore.getState().push(message, 'info')
  useCodeStudioLspStore.getState().clearMessage()
}

export function CodeStudioToasts() {
  const toasts = useStudioToastStore((state) => state.toasts)
  const dismiss = useStudioToastStore((state) => state.dismiss)
  useEffect(() => {
    forwardNotice(useCodeStudioLspStore.getState().message)
    return useCodeStudioLspStore.subscribe((state) => forwardNotice(state.message))
  }, [])
  if (toasts.length === 0) return null
  return (
    <div role="status" aria-live="polite" className="pointer-events-none fixed bottom-8 right-4 z-[9000] flex max-w-[420px] flex-col gap-2">
      {toasts.map((toast) => {
        const Icon = toast.kind === 'success' ? CheckCircle2 : Info
        return (
          <div key={toast.id} className="toast-enter pointer-events-auto flex items-start gap-2 rounded-lg border border-border-2 bg-surface-1/95 px-3 py-2 text-xs text-text-2 shadow-2xl shadow-black/40 backdrop-blur-md">
            <Icon size={14} className={toast.kind === 'success' ? 'mt-px shrink-0 text-success' : 'mt-px shrink-0 text-info'} />
            <span className="line-clamp-3 min-w-0 flex-1 whitespace-pre-wrap [overflow-wrap:anywhere]" title={toast.message}>{toast.message}</span>
            <button type="button" aria-label="Dismiss" onClick={() => dismiss(toast.id)} className="grid h-5 w-5 shrink-0 place-items-center rounded text-text-4 hover:bg-surface-2 hover:text-text-1"><X size={11} /></button>
          </div>
        )
      })}
    </div>
  )
}
