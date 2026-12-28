import { HubToolMark } from './HubToolMark'
import { useRef, useState } from 'react'
import { Download, Upload } from 'lucide-react'
// Caricato al click: connessioni DB e broker non entrano nel bundle di avvio dell'Hub.
const io = () => import('@/lib/teamWorkspaceIO')

interface HubTeamWorkspaceProps { italian: boolean }

/** Export / Import di tutto il workspace (API, environment, connessioni DB e broker) per passarlo a un collega. */
export function HubTeamWorkspace({ italian }: HubTeamWorkspaceProps) {
  const input = useRef<HTMLInputElement>(null)
  const [status, setStatus] = useState<{ text: string; error?: boolean } | null>(null)
  const [busy, setBusy] = useState(false)

  const exportFile = async () => {
    setBusy(true)
    try {
      const blob = new Blob([await (await io()).exportTeamWorkspaceText()], { type: 'application/json' })
      const url = URL.createObjectURL(blob)
      const link = document.createElement('a')
      link.href = url
      link.download = `adomnia-workspace-${new Date().toISOString().slice(0, 10)}.adomnia`
      link.click()
      URL.revokeObjectURL(url)
      setStatus({ text: italian ? 'Workspace esportato. Password e token non sono inclusi.' : 'Workspace exported. Passwords and tokens are not included.' })
    } catch (error) {
      setStatus({ text: error instanceof Error ? error.message : String(error), error: true })
    } finally { setBusy(false) }
  }

  const importFile = async (file: File | undefined) => {
    if (!file) return
    setBusy(true)
    try {
      const summary = await (await io()).importTeamWorkspaceText(await file.text())
      setStatus({ text: `${italian ? 'Importati' : 'Imported'}: ${summary.collections} collection, ${summary.environments} environment, ${summary.databases} database, ${summary.brokers} broker. ${italian ? 'Inserisci le password alla prima connessione.' : 'Enter the passwords on first connect.'}` })
    } catch (error) {
      setStatus({ text: error instanceof Error ? error.message : String(error), error: true })
    } finally {
      setBusy(false)
      if (input.current) input.current.value = ''
    }
  }

  return (
    <section className="hub-team" aria-labelledby="hub-team-title">
      <HubToolMark tool="team" />
      <div className="hub-tool-copy">
        <strong id="hub-team-title">Team Workspace</strong>
        <small>{italian ? 'Condividi API, ambienti e connessioni a database e broker in un file ' : 'Share APIs, environments and database and broker connections in one '}
          <code>.adomnia</code>{italian ? '.' : ' file.'}</small>
        {status && <small role="status" data-error={status.error || undefined}>{status.text}</small>}
      </div>
      <div className="hub-team-actions">
        <button type="button" disabled={busy} onClick={() => void exportFile()}><Download size={15} />{italian ? 'Esporta' : 'Export'}</button>
        <button type="button" disabled={busy} onClick={() => input.current?.click()}><Upload size={15} />{italian ? 'Importa' : 'Import'}</button>
      </div>
      <input ref={input} type="file" accept=".adomnia,.json,application/json" hidden onChange={(event) => void importFile(event.target.files?.[0])} />
    </section>
  )
}
