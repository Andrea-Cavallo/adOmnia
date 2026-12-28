import { useCallback, useEffect, useState } from 'react'
import { Check, Loader2, TriangleAlert } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { DialogBody, DialogContent, DialogFooter, DialogHeader, DialogOverlay } from '@/components/ui/dialog'
import { mcpSetup, onOpenMcpSetup, type Overview, type Status, type Step } from '@/lib/mcp-setup-api'
import { useAppStore } from '@/stores/app'
import { useSettingsStore } from '@/stores/settings'

type Say = (it: string, en: string) => string

const message = (error: unknown) => (error instanceof Error ? error.message : String(error))

function stepLabel(step: Step, say: Say): string {
  switch (step.id) {
    case 'install': return say('Installazione', 'Installation')
    case 'configure': return say('Configurazione', 'Configuration')
    case 'connect': return say('Connessione', 'Connection')
    case 'tools': return step.error ? say('Elenco strumenti', 'Tool list') : say(`Strumenti (${step.detail})`, `Tools (${step.detail})`)
    default: return say('Vista di prova', 'Test view')
  }
}

function planText(client: Status, say: Say): string {
  if (!client.installed && !client.install) return say('Non installato', 'Not installed')
  if (client.problem) return say('Da configurare a mano', 'To configure by hand')
  if (client.before === client.after) return say('Già configurato', 'Already configured')
  const change = client.before ? say('Aggiorna la voce adOmnia', 'Updates the adOmnia entry') : say('Aggiunge la voce adOmnia', 'Adds the adOmnia entry')
  return client.installed ? change : `${say('Installa il client', 'Installs the client')}. ${change}`
}

interface ClientRowProps { say: Say; client: Status; checked: boolean; busy: boolean; running: boolean; steps?: Step[]; onCheck: (checked: boolean) => void; onRetry: () => void; onRestore: () => void; onManual: () => void }

function ClientRow({ say, client, checked, busy, running, steps, onCheck, onRetry, onRestore, onManual }: ClientRowProps) {
  const failed = steps?.find((step) => step.error)
  const unavailable = Boolean(client.problem) || (!client.installed && !client.install)
  return (
    <li className="flex min-w-0 flex-col gap-1.5 rounded border border-border-1 bg-surface-1 px-3 py-2">
      <div className="flex items-center gap-2 text-xs text-text-1">
        <label className="flex min-w-0 flex-1 items-center gap-2">
          <input type="checkbox" className="accent-accent" disabled={busy || unavailable} checked={checked && !unavailable} onChange={(event) => onCheck(event.target.checked)} />
          <span className="font-medium">{client.name}</span>
          <span className="truncate text-[11px] text-text-3">{planText(client, say)}</span>
        </label>
        {running && <Loader2 size={13} className="animate-spin text-accent" aria-label={say('In corso', 'Working')} />}
        {client.canRestore && <Button variant="ghost" size="sm" disabled={busy} onClick={onRestore}>{say('Ripristina configurazione', 'Restore configuration')}</Button>}
      </div>
      {!unavailable && client.before !== client.after && !steps && (
        <details className="text-[11px] text-text-3">
          <summary className="cursor-pointer">{say('Modifica prevista', 'Planned change')}: <code className="break-all font-mono">{client.file}</code></summary>
          {!client.installed && <pre className="mt-1 overflow-x-auto font-mono text-text-2">{client.install}</pre>}
          {client.before && <pre className="mt-1 overflow-x-auto border-l-2 border-error pl-2 font-mono text-text-3">{client.before}</pre>}
          <pre className="mt-1 overflow-x-auto border-l-2 border-success pl-2 font-mono text-text-2">{client.after}</pre>
        </details>
      )}
      {client.problem && <p className="text-[11px] text-warning">{client.problem}</p>}
      {client.others.length > 0 && <p className="text-[11px] text-warning">{say('Anche queste voci avviano adOmnia: ', 'These entries start adOmnia too: ')}{client.others.join(', ')}. {say('Rimuovile dal client per vederne una sola.', 'Remove them in the client to see only one.')}</p>}
      {steps && (
        <ul className="flex flex-wrap gap-x-3 gap-y-1 text-[11px]">
          {steps.map((step) => <li key={step.id} title={step.detail} className={`flex items-center gap-1 ${step.error ? 'text-error' : 'text-text-2'}`}>{step.error ? <TriangleAlert size={11} /> : <Check size={11} className="text-success" />}{stepLabel(step, say)}</li>)}
        </ul>
      )}
      {failed && <p role="alert" className="text-[11px] text-error">{failed.error}</p>}
      {(failed || unavailable) && (
        <div className="flex gap-2">
          {failed && <Button variant="outline" size="sm" disabled={busy} onClick={onRetry}>{say('Riprova', 'Retry')}</Button>}
          <Button variant="ghost" size="sm" disabled={busy} onClick={onManual}>{say('Istruzioni manuali', 'Manual instructions')}</Button>
          {!client.installed && <span className="self-center font-mono text-[11px] text-text-3 select-text">{client.download}</span>}
        </div>
      )}
    </li>
  )
}

/** The guided connection of the MCP clients: asked once on a new installation, always in Settings → Agents. */
export function McpSetupDialog() {
  const italian = useSettingsStore((state) => state.settings.appearance.language) === 'it'
  const say: Say = (it, en) => (italian ? it : en)
  const [open, setOpen] = useState(false)
  const [overview, setOverview] = useState<Overview | null>(null)
  const [write, setWrite] = useState(false)
  const [chosen, setChosen] = useState<string[]>([])
  const [steps, setSteps] = useState<Record<string, Step[]>>({})
  const [running, setRunning] = useState('')
  const [error, setError] = useState('')

  const show = useCallback(async () => {
    setOpen(true)
    setSteps({})
    setError('')
    try {
      let next = await mcpSetup.Overview(false)
      // An agent already allowed to write keeps its access unless the user removes it here.
      const writes = next.clients.some((client) => client.before.includes('--write'))
      if (writes) next = await mcpSetup.Overview(true)
      setWrite(writes)
      setOverview(next)
      setChosen(next.clients.filter((client) => client.installed && !client.problem).map((client) => client.id))
    } catch (cause) { setError(message(cause)) }
  }, [])
  useEffect(() => {
    void mcpSetup.FirstRun().then((first) => { if (first) void show() }, () => undefined)
    return onOpenMcpSetup(() => void show())
  }, [show])

  const refresh = async (nextWrite: boolean) => {
    try { setOverview(await mcpSetup.Overview(nextWrite)) } catch (cause) { setError(message(cause)) }
  }
  const apply = async (ids: string[]) => {
    setError('')
    for (const id of ids) {
      setRunning(id)
      try {
        const done = await mcpSetup.Apply(id, write) ?? []
        setSteps((current) => ({ ...current, [id]: done }))
      } catch (cause) { setError(message(cause)) }
    }
    setRunning('')
    await refresh(write)
  }
  const restore = async (id: string) => {
    setError('')
    setRunning(id)
    try {
      await mcpSetup.Restore(id)
      setSteps((current) => Object.fromEntries(Object.entries(current).filter(([key]) => key !== id)))
    } catch (cause) { setError(message(cause)) }
    setRunning('')
    await refresh(write)
  }
  const close = () => {
    if (running) return
    setOpen(false)
    void mcpSetup.Answered().catch(() => undefined)
  }
  const manual = () => {
    close()
    useAppStore.getState().setActiveRail('settings')
    window.requestAnimationFrame(() => document.dispatchEvent(new CustomEvent('adomnia:open-settings-section', { detail: 'agents' })))
  }

  const clients = [...(overview?.clients ?? [])].sort((a, b) => Number(b.installed) - Number(a.installed))
  const selected = clients.filter((client) => chosen.includes(client.id) && !client.problem && (client.installed || client.install)).map((client) => client.id)
  const finished = Object.keys(steps).length > 0
  return (
    <DialogOverlay open={open} onClose={close}>
      <DialogContent size="md">
        <DialogHeader><h2 className="text-sm font-semibold text-text-1">{say('Configura MCP', 'Set up MCP')}</h2></DialogHeader>
        <DialogBody className="flex max-h-[65vh] flex-col gap-3 overflow-auto">
          <p className="text-xs text-text-2">{say('Collega i tuoi agenti ad adOmnia. Il server è già dentro adOmnia: si aggiunge solo la sua voce nei client scelti. Gli altri server restano come sono e di ogni file viene conservata una copia.', 'Connect your agents to adOmnia. The server is already inside adOmnia: only its entry is added to the clients you choose. The other servers stay as they are, and a copy of each file is kept.')}</p>
          {overview?.warning && <p role="alert" className="text-[11px] text-warning">{overview.warning}</p>}
          <label className="flex items-start gap-2 text-xs text-text-2">
            <input type="checkbox" className="mt-0.5 accent-accent" disabled={running !== ''} checked={write} onChange={(event) => { setWrite(event.target.checked); setSteps({}); void refresh(event.target.checked) }} />
            <span>{say('Consenti modifiche', 'Allow changes')}<span className="block text-[11px] text-text-3">{say('Senza, gli agenti possono solo leggere.', 'Without it, agents can only read.')}</span></span>
          </label>
          {!overview && !error && <p className="flex items-center gap-2 text-xs text-text-3"><Loader2 size={13} className="animate-spin" />{say('Cerco i client installati…', 'Looking for installed clients…')}</p>}
          <ul className="flex flex-col gap-2">
            {clients.map((client) => (
              <ClientRow
                key={client.id} say={say} client={client} busy={running !== ''} running={running === client.id} steps={steps[client.id]} checked={chosen.includes(client.id)}
                onCheck={(checked) => setChosen(checked ? [...chosen, client.id] : chosen.filter((id) => id !== client.id))}
                onRetry={() => void apply([client.id])} onRestore={() => void restore(client.id)} onManual={manual}
              />
            ))}
          </ul>
          {finished && !running && <p className="text-[11px] text-text-3">{say('Riavvia i client aperti per caricare il server.', 'Restart the clients that are open to load the server.')}</p>}
          {error && <p role="alert" className="text-xs text-error">{error}</p>}
        </DialogBody>
        <DialogFooter>
          <Button variant="ghost" size="sm" disabled={running !== ''} onClick={close}>{finished ? say('Chiudi', 'Close') : say('Più tardi', 'Later')}</Button>
          <Button size="sm" disabled={running !== '' || selected.length === 0} onClick={() => void apply(selected)}>{say('Installa e configura', 'Install and configure')}</Button>
        </DialogFooter>
      </DialogContent>
    </DialogOverlay>
  )
}
