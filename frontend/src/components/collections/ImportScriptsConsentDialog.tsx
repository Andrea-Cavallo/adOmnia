import { useRef } from 'react'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'

interface ImportScriptsConsentDialogProps {
  open: boolean
  scriptCount: number
  onImportWithScripts: () => void
  onImportWithoutScripts: () => void
}

/**
 * F-6b2decf49b: consenso esplicito prima di installare gli script pre/post/test embedded
 * in una collection importata o condivisa. Eseguono automaticamente all'invio con accesso
 * alle variabili d'ambiente (incluse le secret) e alla rete, quindi il default sicuro
 * (annulla/chiudi) importa la collection senza script.
 *
 * ConfirmDialog chiama onCancel subito dopo onConfirm sul pulsante di conferma: il flag
 * `confirmed` evita che la copia senza script venga importata due volte in quel caso.
 */
export function ImportScriptsConsentDialog({ open, scriptCount, onImportWithScripts, onImportWithoutScripts }: ImportScriptsConsentDialogProps) {
  const confirmed = useRef(false)
  return (
    <ConfirmDialog
      open={open}
      title="Import embedded scripts?"
      message={open
        ? `${scriptCount} request${scriptCount === 1 ? '' : 's'} in this imported collection contain pre-request/test scripts. Scripts run automatically when you send the request, with access to environment variables (including secrets) and network. Import them only if you trust the source of this collection.`
        : ''}
      confirmLabel="Import with scripts"
      cancelLabel="Import without scripts"
      variant="danger"
      onConfirm={() => {
        confirmed.current = true
        onImportWithScripts()
      }}
      onCancel={() => {
        if (open && !confirmed.current) onImportWithoutScripts()
        confirmed.current = false
      }}
    />
  )
}
