import { useEffect, useState } from 'react'
import { AppWindow, FolderOpen, Maximize2, Minimize2, Pencil, Play, RotateCcw, ShieldOff, Square } from 'lucide-react'
import { CodeStudioTerminalView, terminalHandle } from '@/components/code-studio/CodeStudioTerminalView'
import { attachTerminal } from '@/components/code-studio/codeStudioTerminalBus'
import { Button } from '@/components/ui/button'
import { confirm } from '@/lib/confirmDialog'
import { agentSpace, AgentView, discoverLocalServers, type SpaceAbilities, type SpaceAgent, type SpaceProfile } from '@/lib/agent-space-api'
import { describeActivity, operationsOf } from '@/lib/agentActivity'
import { cn } from '@/lib/utils'
import { isInWindow, runningOf, transcriptOf, useAgentSpaceStore } from '@/stores/agentSpace'
import { AgentControls } from './AgentControls'
import './agentPane.css'
import { ActivityView } from './ActivityView'
import { agentStatus, STATUS_LABEL, STATUS_TONE, type AgentStatus } from './agentStatus'
import { FULL_MINUTES, profileLabel, type Say } from './agentUi'

const ignore = () => undefined

function useStatus(agentId: string, terminalId: string | undefined, exitCode: number | null, stopped: boolean): AgentStatus {
  const [status, setStatus] = useState<AgentStatus>('ready')
  useEffect(() => {
    let last = Date.now()
    const off = terminalId ? attachTerminal(terminalId, () => { last = Date.now() }, ignore) : ignore
    const read = () => setStatus(agentStatus({ live: terminalId !== undefined, exitCode, stopped, quietMs: Date.now() - last, screen: terminalHandle(terminalId ?? null)?.cleanText() ?? transcriptOf(agentId) }))
    const first = setTimeout(read, 0)
    const timer = terminalId && exitCode === null ? setInterval(read, 1000) : undefined
    return () => { off(); clearTimeout(first); clearInterval(timer) }
  }, [agentId, terminalId, exitCode, stopped])
  return status
}

interface AgentPaneProps { onStatus?: (id: string, value: AgentStatus) => void; say: Say; agent: SpaceAgent; projectFolder: string; full: boolean; onFull: () => void; onEdit?: () => void; /** This is the agent's own window. */ own?: boolean }

/** One agent: its bar (state, folder, permissions, stop) and its own terminal. */
export function AgentPane({ onStatus, say, agent, projectFolder, full, onFull, onEdit, own = false }: AgentPaneProps) {
  const store = useAgentSpaceStore()
  const running = runningOf(store.current, agent.id)
  const exitCode = running && running.terminal.status !== 'running' ? running.terminal.exitCode ?? -1 : null
  const live = running !== undefined && exitCode === null
  const status = useStatus(agent.id, running?.terminal.id, exitCode, store.stopped[agent.id] === true)
  useEffect(() => { onStatus?.(agent.id, status) }, [agent.id, status, onStatus])
  const [abilities, setAbilities] = useState<SpaceAbilities | null>(null)
  const [minutes, setMinutes] = useState(FULL_MINUTES[0])
  const [offline, setOffline] = useState(false)
  const [busy, setBusy] = useState(false)
  const sessionId = store.current?.session.id ?? ''
  const folder = running?.folder ?? (agent.folder || projectFolder)
  const history = transcriptOf(agent.id)
  const away = !own && isInWindow(store.windows, AgentView.AgentTerminal, agent.id)
  const following = store.layout.follow[agent.id] === true
  const watched = isInWindow(store.windows, AgentView.AgentActivity, agent.id)
  const latest = operationsOf(store.activities).findLast((item) => item.agentId === agent.id)
  const follow = (mode: string) => {
    store.setLayout({ follow: { ...store.layout.follow, [agent.id]: mode === 'tab' } })
    void store.run(async () => {
      if (mode === 'window') await store.openWindow(agent, AgentView.AgentActivity)
      else if (watched) await agentSpace.CloseAgentWindow(agent.id, AgentView.AgentActivity)
    })
  }

  useEffect(() => {
    let alive = true
    void agentSpace.Abilities(agent.cli).then((found) => { if (alive) setAbilities(found) })
    return () => { alive = false }
  }, [agent.cli])

  const act = async (work: () => Promise<unknown>) => { setBusy(true); await store.run(work); setBusy(false) }

  const start = (target: SpaceAgent, duration = minutes) => act(async () => {
    setOffline(false)
    if (target.localUrl) {
      const model = (await discoverLocalServers()).find((item) => item.baseUrl === target.localUrl)?.models.find((item) => item.id === target.model)
      if (!model) { setOffline(true); return }
      if (model.weakTools && !await confirm({
        title: say('Modello senza strumenti', 'Model without tools'),
        message: say(`${target.model} non supporta gli strumenti: non potrà usare adOmnia via MCP né modificare file.`, `${target.model} does not support tools: it cannot use adOmnia over MCP or edit files.`),
        confirmLabel: say('Avvia comunque', 'Start anyway'), cancelLabel: say('Annulla', 'Cancel'),
      })) return
    }
    await store.start(target, target.profile === 'full' ? duration : 0)
  })

  /** A running agent is stopped only after the user agrees; then it starts again with the change. */
  const change = async (next: SpaceAgent, message: string, duration = minutes) => {
    const processes = live ? await agentSpace.Processes(sessionId, agent.id).catch(() => []) : []
    const raises = next.profile === 'full' || (next.profile === 'write' && agent.profile === 'read') || next.deny.length < agent.deny.length
    if ((live || raises) && !await confirm({
      title: agent.name, message: live ? `${message} ${say('Il comando in corso viene interrotto e l’agente si riavvia. Annulla per lasciarlo finire.', 'The running command is interrupted and the agent restarts. Cancel to let it finish.')}` : message,
      details: [
        { label: say('Cartella', 'Folder'), value: next.folder || projectFolder, mono: true },
        ...(next.profile === 'full' ? [{ label: say('Durata', 'Duration'), value: `${duration} min` }] : []),
        ...(processes?.length ? [{ label: say('Processi attivi', 'Active processes'), value: processes.join(', '), mono: true }] : []),
      ],
      confirmLabel: live ? say('Interrompi e applica', 'Interrupt and apply') : say('Consenti', 'Allow'), cancelLabel: say('Annulla', 'Cancel'), variant: raises ? 'danger' : 'default',
    })) return
    await act(async () => {
      if (live) await store.stop(agent.id)
      const session = await agentSpace.SaveAgent(sessionId, next)
      store.apply(session)
      if (next.profile === 'full') setMinutes(duration)
      const saved = session.agents?.find((item) => item.id === agent.id)
      if (live && saved) await start(saved, duration)
    })
  }

  const pickProfile = (value: string) => {
    const [profile, time] = value.split(':')
    void change({ ...agent, profile: profile as SpaceProfile }, `${say('Nuovo profilo', 'New profile')}: ${profileLabel(profile, say)}.`, time ? Number(time) : minutes)
  }
  const pickFolder = () => act(async () => {
    const picked = await agentSpace.PickFolder(say('Cartella dell’agente', 'Agent folder'))
    if (picked && picked !== folder) await change({ ...agent, folder: picked, profile: abilities?.profiles?.[0] ?? agent.profile, deny: ['api', 'kafka'] }, say('La nuova cartella riparte in sola lettura.', 'The new folder starts read-only.'))
  })
  const toggle = (group: string) => {
    const denied = agent.deny.includes(group)
    void change({ ...agent, deny: denied ? agent.deny.filter((item) => item !== group) : [...agent.deny, group] },
      group === 'api' ? say('Autorizzazione a inviare richieste API.', 'Permission to send API requests.') : say('Autorizzazione a pubblicare su Kafka.', 'Permission to publish to Kafka.'))
  }
  const fullLabel = full ? say('Esci da schermo intero', 'Exit full screen') : say('Schermo intero', 'Full screen')
  const statusText = say(...STATUS_LABEL[status])
  return (
    <section aria-label={agent.name} className="flex min-h-0 min-w-0 flex-col overflow-hidden rounded border border-border-1 bg-surface-0">
      <header className="agent-bar">
        <div className="agent-bar-inner">
          <div className="agent-identity">
            <div>
              <i className={cn('h-2 w-2 shrink-0 rounded-full', STATUS_TONE[status])} aria-hidden="true" />
              <strong title={agent.name}>{agent.name}</strong>
              <span role="status" className={status === 'waiting' ? 'text-warning' : 'text-text-3'}>{statusText}</span>
              <small title={agent.model}>{agent.cli}{agent.model && ` · ${agent.model}`}{agent.localUrl && ` · ${say('locale', 'local')}`}</small>
            </div>
            <button type="button" disabled={busy} onClick={() => void pickFolder()} title={`${say('Cambia cartella', 'Change folder')}: ${folder}`}>
              <FolderOpen size={12} /><span dir="ltr">{folder}</span>
            </button>
          </div>
          <AgentControls say={say} agent={agent} abilities={abilities} busy={busy} minutes={minutes}
            mode={own ? null : watched ? 'window' : following ? 'tab' : 'stay'} follow={follow} pickProfile={pickProfile} toggle={toggle} />
          {running?.until && live && (
            <Button variant="destructive" size="sm" onClick={() => void act(async () => { store.apply(await agentSpace.RevokeAgent(sessionId, agent.id)); await store.stop(agent.id) })}>
              <ShieldOff size={11} />{say('Revoca', 'Revoke')} · {say('fino alle', 'until')} {new Date(String(running.until)).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })}
            </Button>
          )}
          <div className="agent-actions">
            {live
              ? <button className="agent-stop" type="button" disabled={busy} onClick={() => void act(() => store.stop(agent.id))}><Square size={10} fill="currentColor" />{say('Ferma', 'Stop')}</button>
              : <button className="agent-start" type="button" disabled={busy} onClick={() => void start(agent)}><Play size={11} fill="currentColor" />{say('Avvia', 'Start')}</button>}
            {live && <button type="button" disabled={busy} title={say('Riavvia', 'Restart')} aria-label={say('Riavvia', 'Restart')} onClick={() => void start(agent)}><RotateCcw size={15} /></button>}
            {!live && onEdit && <button type="button" disabled={busy} title={say('Modifica agente', 'Edit agent')} aria-label={say('Modifica agente', 'Edit agent')} onClick={onEdit}><Pencil size={14} /></button>}
            <span aria-hidden="true" />
            {!own && <button type="button" title={say('Apri in una finestra', 'Open in a window')} aria-label={say('Apri in una finestra', 'Open in a window')} onClick={() => void store.run(() => store.openWindow(agent, AgentView.AgentTerminal))}><AppWindow size={16} /></button>}
            <button type="button" title={fullLabel} aria-label={fullLabel} onClick={onFull}>{full ? <Minimize2 size={15} /> : <Maximize2 size={15} />}</button>
          </div>
        </div>
      </header>
      {offline && (
        <div role="alert" className="flex items-center gap-2 border-b border-border-1 px-2 py-1.5 text-xs text-warning">
          <span className="flex-1">{say(`${agent.model} non risponde su ${agent.localUrl}.`, `${agent.model} does not answer at ${agent.localUrl}.`)}</span>
          <Button variant="outline" size="sm" onClick={() => void start(agent)}>{say('Riprova', 'Retry')}</Button>
          {onEdit && <Button variant="outline" size="sm" onClick={onEdit}>{say('Cambia modello', 'Change model')}</Button>}
        </div>
      )}
      {!own && latest && !following && !watched && <button type="button" className="truncate border-b border-border-1 px-2 py-0.5 text-left text-[11px] text-text-3 hover:text-text-1" onClick={() => follow('tab')}>{latest.tool} · {describeActivity(latest).title}</button>}
      {!own && following && <div className="h-1/2 min-h-0 shrink-0 border-b border-border-1"><ActivityView say={say} agent={agent} /></div>}
      <div className="min-h-0 flex-1 p-1.5">
        {away ? (
          <div className="flex h-full flex-col items-center justify-center gap-2 text-xs text-text-3">
            <p>{say('Il terminale è nella sua finestra.', 'The terminal is in its own window.')}</p>
            <Button variant="outline" size="sm" onClick={() => void store.run(() => agentSpace.CloseAgentWindow(agent.id, AgentView.AgentTerminal))}>{say('Riporta qui', 'Bring back here')}</Button>
          </div>
        ) : running
          ? <CodeStudioTerminalView key={running.terminal.id} terminalId={running.terminal.id} active={false} onExit={() => void store.run(() => store.syncRunning())} onOpenLink={ignore} onCommand={ignore} onFind={ignore} onFocus={() => store.setLayout({ active: agent.id })} />
          : (
            <div className="flex h-full flex-col gap-2 text-xs text-text-3">
              <p>{history ? say('Cronologia salvata: nessun processo attivo.', 'Saved history: no process is running.') : say('Non ancora avviato.', 'Not started yet.')}
                {agent.conversation && <button type="button" className="ml-2 text-accent hover:underline" onClick={() => void act(async () => store.apply(await agentSpace.ForgetConversation(sessionId, agent.id)))}>{say('Avvia una nuova conversazione', 'Start a new conversation')}</button>}
              </p>
              {history && <pre className="min-h-0 flex-1 select-text overflow-auto whitespace-pre-wrap rounded bg-surface-1 p-2 font-mono text-[11px] text-text-3">{history}</pre>}
            </div>
          )}
      </div>
    </section>
  )
}
