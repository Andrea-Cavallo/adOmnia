import { CheckCircle2, Info, Loader2, X } from 'lucide-react'
import { useEffect } from 'react'
import { useStudioToastStore, type StudioToastKind } from '@/stores/codeStudioToast'
import { useCodeStudioLspStore } from '@/stores/codeStudioLsp'

const ICONS: Record<StudioToastKind, { Icon: typeof Info, tone: string }> = {
  success: { Icon: CheckCircle2, tone: 'text-success' },
  info: { Icon: Info, tone: 'text-info' },
  progress: { Icon: Loader2, tone: 'animate-spin text-text-3' },
}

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
        const { Icon, tone } = ICONS[toast.kind]
        return (
          <div key={toast.id} className="toast-enter pointer-events-auto flex items-start gap-2 rounded-lg border border-border-2 bg-surface-1/95 px-3 py-2 text-xs text-text-2 shadow-2xl shadow-black/40 backdrop-blur-md">
            <Icon size={14} className={`mt-px shrink-0 ${tone}`} />
            <span className="line-clamp-3 min-w-0 flex-1 whitespace-pre-wrap [overflow-wrap:anywhere]" title={toast.message}>{toast.message}</span>
            {toast.onCancel
              ? <button type="button" onClick={toast.onCancel} className="shrink-0 rounded px-1.5 py-0.5 text-accent hover:bg-surface-2">Cancel</button>
              : <button type="button" aria-label="Dismiss" onClick={() => dismiss(toast.id)} className="grid h-5 w-5 shrink-0 place-items-center rounded text-text-4 hover:bg-surface-2 hover:text-text-1"><X size={11} /></button>}
          </div>
        )
      })}
    </div>
  )
}
