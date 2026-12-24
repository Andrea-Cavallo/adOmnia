import { useEffect, useMemo, useState, type FormEvent } from 'react'
import { AlertCircle, ArrowRight, Copy, ExternalLink, Send, X } from 'lucide-react'
import { Clipboard } from '@wailsio/runtime'
import { useCodeStudioStore } from '@/stores/codeStudio'
import { useRemoteSSHStore, connectionOfSession } from '@/stores/codeStudioRemoteSSH'
import { openInApiWorkspace, portOfURL, sessionTunnels, tunnelURL, useRemotePortsStore } from '@/stores/codeStudioRemotePorts'
import { useCodeStudioDebugStore } from '@/stores/codeStudioDebug'
import { studioToast } from '@/stores/codeStudioToast'
import { openExternal } from '@/lib/openExternal'
import { isRemoteSessionId } from '@/lib/code-studio/remoteSession'
import type { Tunnel } from '../../../bindings/github.com/Andrea-Cavallo/adOmnia/internal/remotessh/client/models'
import { CodeStudioAlert, CodeStudioButton } from './CodeStudioModal'
import { consoleServerURL } from './codeStudioConsoleLines'
import { firstLocalServerURL } from '@/lib/code-studio/runServerURL'

const validPort = (text: string): boolean => /^\d+$/.test(text) && Number(text) >= 1 && Number(text) <= 65535

/** Ports of the server made reachable on 127.0.0.1 of this computer through the SSH connection. */
export function CodeStudioPortsPanel({ sessionId }: { sessionId: string }) {
  const remote = isRemoteSessionId(sessionId)
  const { tunnels: all, errors, busy, open } = useRemotePortsStore()
  const ready = useRemoteSSHStore((state) => state.statuses[connectionOfSession(sessionId) ?? '']?.state === 'ready')
  const [remotePort, setRemotePort] = useState('')
  const [localPort, setLocalPort] = useState('')
  const tunnels = sessionTunnels(all, sessionId)
  const suggested = useLoggedURLs(sessionId).filter((url) => !tunnels.some((tunnel) => tunnel.remotePort === portOfURL(url)))
  useEffect(() => { if (remote) void useRemotePortsStore.getState().refresh(sessionId) }, [remote, sessionId])
  if (!remote) return <p className="p-4 text-[12px] text-text-3">Ports are forwarded only in Remote SSH projects: the programs of this one already listen on this computer.</p>

  const submit = async (event: FormEvent) => {
    event.preventDefault()
    if (await open(sessionId, Number(remotePort), Number(localPort) || 0)) { setRemotePort(''); setLocalPort('') }
  }
  const digits = (value: string) => value.replace(/\D/g, '').slice(0, 5)
  return (
    <div className="flex h-full min-h-0 flex-col gap-3 overflow-auto p-3">
      <form className="flex flex-wrap items-center gap-2 text-[12px] text-text-3" onSubmit={(event) => void submit(event)}>
        <input value={remotePort} onChange={(event) => setRemotePort(digits(event.target.value))} aria-label="Port on the server" placeholder="Server port" inputMode="numeric" className="gs-input gs-mono w-28" />
        <ArrowRight size={13} aria-hidden="true" />
        <span className="gs-mono">127.0.0.1:</span>
        <input value={localPort} onChange={(event) => setLocalPort(digits(event.target.value))} aria-label="Port on this computer" placeholder={remotePort || 'Same port'} inputMode="numeric" className="gs-input gs-mono w-28" />
        <CodeStudioButton small variant="primary" type="submit" loading={busy[sessionId]} disabled={!ready || !validPort(remotePort) || (localPort !== '' && !validPort(localPort))}
          title={ready ? undefined : 'Reconnect to the server first'}>Forward Port</CodeStudioButton>
      </form>
      {errors[sessionId] && <CodeStudioAlert icon={AlertCircle}>{errors[sessionId]}</CodeStudioAlert>}
      {ready && suggested.map((url) => (
        <div key={url} className="flex items-center gap-2 text-[12px] text-text-3">
          <span>A program on the server printed <span className="gs-mono text-text-1">{url}</span></span>
          <CodeStudioButton small disabled={busy[sessionId]} onClick={() => void useRemotePortsStore.getState().reachableURL(sessionId, url)}>Forward…</CodeStudioButton>
        </div>
      ))}
      {tunnels.length > 0
        ? <ul className="gs-list shrink-0" aria-label="Forwarded ports">{tunnels.map((tunnel) => <TunnelRow key={tunnel.localPort} tunnel={tunnel} />)}</ul>
        : <p className="text-[12px] text-text-4">No forwarded ports. They are reachable only from this computer and close with the folder or the connection.</p>}
    </div>
  )
}

function TunnelRow({ tunnel }: { tunnel: Tunnel }) {
  const url = tunnelURL(tunnel)
  const copy = async () => {
    try {
      await Clipboard.SetText(url)
      studioToast(`${url} copied`)
    } catch { studioToast('The URL was not copied: the clipboard is not available', 'info') }
  }
  return (
    <li className="gs-list-row text-[12px]">
      <span className={`h-1.5 w-1.5 shrink-0 rounded-full ${tunnel.error ? 'bg-warning' : 'bg-success'}`} aria-hidden="true" />
      <span className="gs-mono shrink-0 text-text-1">{tunnel.remotePort}</span>
      <ArrowRight size={12} className="shrink-0 text-text-4" aria-hidden="true" />
      <span className="gs-mono shrink-0 text-text-1">{url}</span>
      <span className={`min-w-0 flex-1 truncate ${tunnel.error ? 'text-warning' : 'text-text-4'}`} title={tunnel.error}>{tunnel.error || 'Forwarding'}</span>
      <button type="button" onClick={() => openInApiWorkspace(`${url}/`, tunnel)} aria-label={`Open ${url} in the API Workspace`} title="Open in API Workspace" className="code-studio-icon-button h-7 w-7"><Send size={13} /></button>
      <button type="button" onClick={() => openExternal(url)} aria-label={`Open ${url} in the browser`} title="Open in browser" className="code-studio-icon-button h-7 w-7"><ExternalLink size={13} /></button>
      <button type="button" onClick={() => void copy()} aria-label={`Copy ${url}`} title="Copy URL" className="code-studio-icon-button h-7 w-7"><Copy size={13} /></button>
      <button type="button" onClick={() => void useRemotePortsStore.getState().closeTunnel(tunnel)} aria-label={`Stop forwarding port ${tunnel.remotePort}`} title="Close tunnel" className="code-studio-icon-button h-7 w-7"><X size={13} /></button>
    </li>
  )
}

/** Debug console lines that come from the user, not from the program (Delve reports its output as "console"). */
const USER_LINES = new Set(['input', 'result', 'error'])

/** Server URLs printed by the programs of the session that still run or are being debugged, one per port. */
function useLoggedURLs(sessionId: string): string[] {
  const executions = useCodeStudioStore((state) => state.executions)
  const consoles = useCodeStudioStore((state) => state.consoleByRun)
  const debuggers = useCodeStudioDebugStore((state) => state.debuggers)
  return useMemo(() => {
    const byPort = new Map<number, string>()
    const add = (url: string | null | undefined) => { if (url && !byPort.has(portOfURL(url))) byPort.set(portOfURL(url), url) }
    for (const execution of executions) {
      if (execution.sessionId === sessionId && execution.status === 'running') add(consoleServerURL(consoles[execution.id] ?? []))
    }
    for (const view of Object.values(debuggers)) {
      if (view.info.sessionId !== sessionId || view.info.state === 'terminated') continue
      add(firstLocalServerURL(view.console.filter((line) => !USER_LINES.has(line.category)).map((line) => line.text).join('\n')))
    }
    return [...byPort.values()]
  }, [executions, consoles, debuggers, sessionId])
}
