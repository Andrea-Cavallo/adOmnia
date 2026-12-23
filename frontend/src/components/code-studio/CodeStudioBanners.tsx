import { AlertTriangle, X } from 'lucide-react'
import type { ErrorAction } from './codeStudioErrorGuidance'

/** Errore dell'IDE con i passi che lo risolvono (Install…, Choose…, Open <sito>): l'utente non resta solo con il messaggio. */
export function ErrorBanner({ message, onClose, actions = [] }: { message: string; onClose: () => void; actions?: readonly ErrorAction[] }) {
  return (
    <div role="alert" className="flex shrink-0 items-center gap-2 border-b border-danger/30 bg-danger/10 px-3 py-2 text-[11px] text-danger">
      <AlertTriangle size={13} className="shrink-0" />
      <span className="flex-1 whitespace-pre-wrap">{message}</span>
      {actions.map((action) => (
        <button key={action.label} type="button" onClick={() => void action.run()}
          className={`h-6 shrink-0 rounded px-2 font-medium transition-colors ${action.primary ? 'bg-accent text-white hover:bg-accent/85' : 'border border-danger/30 text-text-1 hover:bg-danger/10'}`}>
          {action.label}
        </button>
      ))}
      <button type="button" onClick={onClose} title="Dismiss error" className="grid h-5 w-5 shrink-0 place-items-center rounded hover:bg-danger/10"><X size={12} /></button>
    </div>
  )
}

/** In Zen Mode l'unica chrome: una pillola discreta in basso che compare al passaggio del mouse. */
export function ZenExit({ onExit }: { onExit: () => void }) {
  return (
    <div className="group pointer-events-none fixed inset-x-0 bottom-0 z-40 flex h-10 items-end justify-center pb-2">
      <button type="button" onClick={onExit} className="pointer-events-auto rounded-full border border-border-2 bg-surface-1/95 px-3 py-1 text-[11px] text-text-3 opacity-0 shadow-lg transition-opacity duration-150 hover:text-text-1 focus-visible:opacity-100 group-hover:opacity-100">
        Exit Zen Mode · Alt+Shift+Z
      </button>
    </div>
  )
}
