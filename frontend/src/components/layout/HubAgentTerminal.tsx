import { useEffect, useMemo, useState } from 'react'
import { Check, ChevronDown, Copy, Lock, PencilLine, Play, RotateCcw, Square } from 'lucide-react'
import { closeTerminal, CodeStudioTerminalView, terminalHandle } from '@/components/code-studio/CodeStudioTerminalView'
import { startCodeStudioTerminalBus } from '@/components/code-studio/codeStudioTerminalBus'
import { writeGoIDETerminal } from '@/lib/code-studio-api'
import { isRemoteSessionId } from '@/lib/code-studio/remoteSession'
import { confirm } from '@/lib/confirmDialog'
import { listHubAgents, listHubAgentSessions, openHubAgent, previewHubAgent, type HubAgentCli, type HubAgentPlan, type HubAgentSession } from '@/lib/hub-agent-api'
import { recentRequests } from '@/lib/recentRequests'
import { useCodeStudioStore } from '@/stores/codeStudio'
import { useEnvironmentsStore } from '@/stores/environments'
import { useTabsStore } from '@/stores/tabs'
import { hubAgentPrompts, isTrustQuestion } from './hubAgentPrompts'

// Output that arrives before the view is mounted must reach the history.
startCodeStudioTerminalBus()

/** Agent TUIs read text and Enter in one burst as a paste: Enter travels on its own, a moment later. */
const SUBMIT_DELAY_MS = 150
const ignore = () => undefined
const messageOf = (reason: unknown) => (reason instanceof Error ? reason.message : String(reason))

/** The open project an agent may work in: local and with its tools authorized. */
function useAgentProject() {
  const session = useCodeStudioStore((state) => state.sessions.find((item) => item.id === state.activeSessionId))
  return session && !isRemoteSessionId(session.id) && session.project.authorization === 'tooling-permitted' ? session : null
}

/** The user's own agent CLI, already connected to `adomnia mcp` for this session. */
export function HubAgentTerminal({ italian }: { italian: boolean }) {
  const say = (it: string, en: string) => (italian ? it : en)
  const [agents, setAgents] = useState<HubAgentCli[] | null>(null)
  const [chosen, setChosen] = useState('')
  const [write, setWrite] = useState(false)
  const [current, setCurrent] = useState<HubAgentSession | null>(null)
  const [exited, setExited] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [preview, setPreview] = useState<{ key: string; plan: HubAgentPlan } | null>(null)
  const [showCommand, setShowCommand] = useState(false)
  const [copied, setCopied] = useState('')
  const project = useAgentProject()
  const history = useTabsStore((state) => state.responseHistory)
  const environment = useEnvironmentsStore((state) => state.environments.find((item) => item.id === state.activeEnvId)?.name ?? null)

  useEffect(() => {
    let alive = true
    Promise.all([listHubAgents(), listHubAgentSessions()]).then(([found, sessions]) => {
      if (!alive) return
      setAgents(found)
      const last = sessions[sessions.length - 1]
      if (!last) return
      setCurrent(last)
      setExited(last.terminal.status !== 'running')
      setWrite(last.plan.write)
    }, (reason: unknown) => { if (alive) { setAgents([]); setError(messageOf(reason)) } })
    return () => { alive = false }
  }, [])

  const installed = agents?.filter((agent) => agent.path) ?? []
  const agentId = current?.plan.agent ?? (chosen || installed[0]?.id || '')
  const sessionId = project?.id ?? ''
  const previewKey = `${agentId}|${sessionId}|${write}`
  useEffect(() => {
    if (!showCommand || current || !agentId) return
    let alive = true
    previewHubAgent({ agent: agentId, sessionId, write, columns: 0, rows: 0 }).then(
      (plan) => { if (alive) setPreview({ key: previewKey, plan }) },
      (reason: unknown) => { if (alive) setError(messageOf(reason)) })
    return () => { alive = false }
  }, [showCommand, current, agentId, sessionId, write, previewKey])
  const plan = current?.plan ?? (preview?.key === previewKey ? preview.plan : null)

  const request = useMemo(() => recentRequests(history, 1)[0] ?? null, [history])
  const projectName = project?.project.name ?? null
  const prompts = useMemo(() => hubAgentPrompts({ project: projectName, request, environment, italian }), [projectName, request, environment, italian])

  const start = async (withWrite: boolean) => {
    setBusy(true)
    setError('')
    try {
      if (current) {
        await closeTerminal(current.terminal.id)
        setCurrent(null)
      }
      const session = await openHubAgent({ agent: agentId, sessionId, write: withWrite, columns: 0, rows: 0 })
      setExited(false)
      setCurrent(session)
    } catch (reason) {
      setError(messageOf(reason))
    } finally { setBusy(false) }
  }

  const stop = async () => {
    if (!current) return
    setBusy(true)
    try {
      await closeTerminal(current.terminal.id)
      setCurrent(null)
    } catch (reason) {
      setError(messageOf(reason))
    } finally { setBusy(false) }
  }

  const toggleWrite = async () => {
    const next = !write
    const running = current !== null && !exited
    if (next || running) {
      const accepted = await confirm({
        title: next ? say('Consentire le modifiche?', 'Allow changes?') : say('Tornare in sola lettura?', 'Back to read-only?'),
        message: [
          next && say('I tool adOmnia potranno salvare richieste e connessioni, scrivere file del progetto e avviare test di carico, build e messaggi Kafka.', 'The adOmnia tools will be able to save requests and connections, write project files and start load tests, builds and Kafka messages.'),
          running && say("L'agente viene riavviato e la conversazione in corso si chiude.", 'The agent restarts and the current conversation ends.'),
        ].filter(Boolean).join(' '),
        confirmLabel: next ? say('Consenti', 'Allow') : say('Riavvia', 'Restart'),
        cancelLabel: say('Annulla', 'Cancel'),
        variant: next ? 'danger' : 'default',
      })
      if (!accepted) return
    }
    setWrite(next)
    if (running) await start(next)
  }

  const send = async (text: string) => {
    if (!current) return
    const id = current.terminal.id
    if (isTrustQuestion(terminalHandle(id)?.cleanText() ?? '')) {
      setError(say("Rispondi prima alla domanda dell'agente sulla cartella, poi riprova.", 'Answer the agent’s question about the folder first, then try again.'))
      return
    }
    setError('')
    try {
      await writeGoIDETerminal(id, text)
      await new Promise((resolve) => { window.setTimeout(resolve, SUBMIT_DELAY_MS) })
      await writeGoIDETerminal(id, '\r')
      terminalHandle(id)?.focus()
    } catch (reason) { setError(messageOf(reason)) }
  }

  const copy = async (text: string) => {
    try {
      await navigator.clipboard.writeText(text)
      setCopied(text)
      window.setTimeout(() => setCopied(''), 1600)
    } catch { setError(say('Copia non riuscita', 'Could not copy to the clipboard')) }
  }

  const live = current !== null && !exited
  const missing = agents?.filter((agent) => !agent.path) ?? []
  const agent = agents?.find((item) => item.id === agentId)
  const manual = agent !== undefined && !agent.connected
  const copyButton = (text: string) => (
    <button type="button" onClick={() => void copy(text)}>{copied === text ? <Check size={13} /> : <Copy size={13} />}{copied === text ? say('Copiato', 'Copied') : say('Copia', 'Copy')}</button>
  )
  const where = plan?.where === 'terminal'
    ? say('Esegui una volta nel terminale:', 'Run once in a terminal:')
    : plan?.where ? say(`Aggiungi una volta a ${plan.where}:`, `Add once to ${plan.where}:`) : say('Aggiungi una volta alle impostazioni MCP dell’agente, se le ha:', 'Add once to the agent’s MCP settings, if it has them:')
  const access = write ? say('Scrittura', 'Write') : say('Sola lettura', 'Read-only')
  return (
    <div className="hub-agent-body">
      <div className="hub-agent-bar">
        <select aria-label={say('Agente', 'Agent')} value={agentId} disabled={live || busy || installed.length === 0} onChange={(event) => setChosen(event.target.value)}>
          {installed.map((item) => <option key={item.id} value={item.id}>{item.name}</option>)}
          {missing.length > 0 && <optgroup label={say('Non installati', 'Not installed')}>{missing.map((item) => <option key={item.id} value={item.id} disabled>{item.name}</option>)}</optgroup>}
        </select>
        <button type="button" className="hub-agent-access" data-write={write || undefined} aria-pressed={write} disabled={busy} onClick={() => void toggleWrite()}
          title={say('Vale per i tool adOmnia. I permessi propri dell’agente (shell, file) restano quelli della sua configurazione.', 'Applies to the adOmnia tools. The agent’s own permissions (shell, files) stay as configured in the agent.')}>
          {write ? <PencilLine size={13} /> : <Lock size={13} />}adOmnia: {access}
        </button>
        <span className="hub-agent-folder" title={current?.plan.workspace ?? project?.project.rootPath}>{(current ? current.plan.workspace : project?.project.name) || say('Cartella adOmnia (nessun progetto autorizzato)', 'No authorized project: adOmnia folder')}</span>
        <button type="button" aria-expanded={showCommand} disabled={!agentId} onClick={() => setShowCommand((open) => !open)}><ChevronDown size={14} data-open={showCommand || undefined} />{say('Comando', 'Command')}</button>
        {live
          ? <button type="button" disabled={busy} onClick={() => void stop()}><Square size={12} />{say('Chiudi', 'Close')}</button>
          : <button type="button" className="hub-agent-start" disabled={busy || !agentId} onClick={() => void start(write)}>{current ? <RotateCcw size={13} /> : <Play size={13} />}{busy ? say('Avvio…', 'Starting…') : current ? say('Riavvia', 'Restart') : say('Avvia', 'Start')}</button>}
      </div>

      {agents !== null && installed.length === 0 && <p className="hub-empty">{say('Nessun agente trovato nel PATH. Installane uno dell’elenco e riapri adOmnia.', 'No agent found on PATH. Install one from the list and reopen adOmnia.')}</p>}
      {error && <p className="hub-agent-error" role="alert">{error}</p>}
      {manual && !showCommand && (
        <p className="hub-agent-note">
          {say(`${agent.name} legge i server MCP solo dalla propria configurazione: aggiungi adOmnia una volta.`, `${agent.name} reads MCP servers only from its own configuration: add adOmnia once.`)}
          <button type="button" onClick={() => setShowCommand(true)}>{say('Mostra come', 'Show how')}</button>
        </p>
      )}
      {showCommand && plan && (
        <div className="hub-agent-command">
          <pre>{plan.command}</pre>
          {copyButton(plan.command)}
          {plan.connected
            ? <details><summary>{say('Configurazione MCP', 'MCP configuration')}</summary><pre>{plan.config}</pre></details>
            : <><p>{where}</p><pre>{plan.config}</pre>{copyButton(plan.config)}</>}
        </div>
      )}

      {current && (
        <div className="hub-agent-screen">
          <CodeStudioTerminalView key={current.terminal.id} terminalId={current.terminal.id} active={false} onExit={() => setExited(true)} onOpenLink={ignore} onCommand={ignore} onFind={ignore} onFocus={ignore} />
        </div>
      )}
      <div className="hub-agent-prompts" role="group" aria-label={say('Spunti', 'Prompts')}>
        {prompts.map((item) => (
          <button type="button" key={item.id} disabled={!live || busy || (item.needsWrite && !write)} onClick={() => void send(item.prompt)}
            title={item.needsWrite && !write ? say('Richiede accesso in scrittura', 'Requires write access') : item.prompt}>
            {item.needsWrite && !write && <Lock size={11} />}{item.label}
          </button>
        ))}
      </div>
    </div>
  )
}
