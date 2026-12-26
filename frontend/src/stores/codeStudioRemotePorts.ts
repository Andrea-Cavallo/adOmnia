import { create } from 'zustand'
import { Events } from '@wailsio/runtime'
import * as RemoteSSH from '../../bindings/github.com/Andrea-Cavallo/adOmnia/remotessh'
import type { Tunnel } from '../../bindings/github.com/Andrea-Cavallo/adOmnia/internal/remotessh/client/models'
import { confirm } from '@/lib/confirmDialog'
import { isRemoteSessionId } from '@/lib/code-studio/remoteSession'
import { showModule } from '@/lib/moduleRouting'
import { blankRequest } from '@/lib/types'
import { studioToast } from './codeStudioToast'
import { useSettingsStore } from './settings'

interface RemotePortsState {
  /** Open tunnels, by connection. */
  tunnels: Record<string, Tunnel[]>
  errors: Record<string, string | null>
  busy: Record<string, boolean>
  refresh: (sessionId: string) => Promise<void>
  /** Forwards a server port; localPort 0 is the same number. Asks before using another one. Null = not opened. */
  open: (sessionId: string, remotePort: number, localPort?: number) => Promise<Tunnel | null>
  closeTunnel: (tunnel: Tunnel) => Promise<void>
  /** The address that reaches a URL printed by a program of the session, or null when the user refuses the tunnel. */
  reachableURL: (sessionId: string, url: string) => Promise<string | null>
}

const message = (error: unknown): string => (error instanceof Error ? error.message : String(error))
const connectionOf = (sessionId: string): string => sessionId.split('~')[1] ?? ''

/** The listener is on IPv4 only: `localhost` could reach another program on ::1. */
export const tunnelURL = (tunnel: Tunnel): string => `http://127.0.0.1:${tunnel.localPort}`

/** Local port of the last request opened in the API Workspace, by session and server port. */
const requestPorts = new Map<string, number>()
const portKey = (sessionId: string, remotePort: number): string => `${sessionId}:${remotePort}`

/** Opens a GET to a local URL in a new API Workspace tab, not sent. For a tunnel, a later change of port is reported. */
export function openInApiWorkspace(url: string, tunnel?: Tunnel): void {
  const { defaultTimeoutMs, followRedirects } = useSettingsStore.getState().settings.requests
  if (tunnel) requestPorts.set(portKey(tunnel.sessionId, tunnel.remotePort), tunnel.localPort)
  showModule('collections', { kind: 'open-request', request: { ...blankRequest('GET', `GET ${new URL(url).pathname}`), url, timeout: defaultTimeoutMs, followRedirects } })
}

/** Requests already open keep the old address: say so when the same server port gets another local one. */
function reportPortChange({ sessionId, remotePort, localPort }: Tunnel): void {
  const key = portKey(sessionId, remotePort)
  const used = requestPorts.get(key)
  if (used === undefined || used === localPort) return
  requestPorts.delete(key)
  studioToast(`Server port ${remotePort} is now on 127.0.0.1:${localPort}. Requests open in the API Workspace still use port ${used}: change their URL.`, 'info')
}

export function sessionTunnels(tunnels: Record<string, Tunnel[]>, sessionId: string): Tunnel[] {
  return (tunnels[connectionOf(sessionId)] ?? []).filter((tunnel) => tunnel.sessionId === sessionId)
}

/** Port of a URL, with the default one of its scheme. */
export function portOfURL(url: string): number {
  const { port, protocol } = new URL(url)
  return Number(port) || (protocol === 'https:' ? 443 : 80)
}

export const useRemotePortsStore = create<RemotePortsState>((set, get) => ({
  tunnels: {}, errors: {}, busy: {},

  refresh: async (sessionId) => {
    const connectionId = connectionOf(sessionId)
    try {
      const tunnels = await RemoteSSH.Tunnels(connectionId)
      set((state) => ({ tunnels: { ...state.tunnels, [connectionId]: tunnels ?? [] } }))
    } catch (error) { set((state) => ({ errors: { ...state.errors, [sessionId]: message(error) } })) }
  },

  open: async (sessionId, remotePort, localPort = 0) => {
    set((state) => ({ busy: { ...state.busy, [sessionId]: true }, errors: { ...state.errors, [sessionId]: null } }))
    try {
      const result = await RemoteSSH.OpenTunnel(sessionId, remotePort, localPort)
      if (result.tunnel) {
        reportPortChange(result.tunnel)
        return result.tunnel
      }
      if (!result.suggestedPort) return null
      const approved = await confirm({
        title: `Port ${localPort || remotePort} is not available on this computer`,
        message: `Another program uses it, or the system reserves it. Port ${result.suggestedPort} is free.`,
        confirmLabel: `Use ${result.suggestedPort}`,
      })
      return approved ? await get().open(sessionId, remotePort, result.suggestedPort) : null
    } catch (error) {
      set((state) => ({ errors: { ...state.errors, [sessionId]: message(error) } }))
      return null
    } finally {
      set((state) => ({ busy: { ...state.busy, [sessionId]: false } }))
    }
  },

  closeTunnel: async (tunnel) => {
    try { await RemoteSSH.CloseTunnel(tunnel.sessionId, tunnel.localPort) }
    catch (error) { set((state) => ({ errors: { ...state.errors, [tunnel.sessionId]: message(error) } })) }
  },

  reachableURL: async (sessionId, url) => {
    if (!isRemoteSessionId(sessionId)) return url
    set((state) => ({ errors: { ...state.errors, [sessionId]: null } })) // a refusal must not show an older failure
    const port = portOfURL(url)
    let tunnel: Tunnel | null | undefined = sessionTunnels(get().tunnels, sessionId).find((item) => item.remotePort === port)
    if (!tunnel) {
      const approved = await confirm({
        title: `Forward port ${port} of the server?`,
        message: 'The program runs on the server. A tunnel through the SSH connection makes this port reachable on 127.0.0.1 of this computer only, until you close it or the folder.',
        details: [{ label: 'Printed by the program', value: url, mono: true }],
        confirmLabel: 'Forward Port',
      })
      tunnel = approved ? await get().open(sessionId, port) : null
    }
    if (!tunnel) return null
    const target = new URL(url)
    target.hostname = '127.0.0.1'
    target.port = String(tunnel.localPort)
    return target.href
  },
}))

/** Tunnels opened, closed or failing (internal/remotessh/client). Called once by subscribeRemoteSSHEvents. */
export function subscribeRemotePortsEvents(): void {
  Events.On('remote-ssh:tunnels', (event) => {
    const { connectionId, tunnels } = event.data as { connectionId: string; tunnels: Tunnel[] | null }
    useRemotePortsStore.setState((state) => ({ tunnels: { ...state.tunnels, [connectionId]: tunnels ?? [] } }))
  })
}
