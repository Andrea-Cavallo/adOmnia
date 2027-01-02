import { useEffect, useState } from 'react'
import { X } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { useSshStudio } from '@/lib/ssh-studio-api'
import { useUiTranslation } from '@/lib/uiI18n'
import { useRemotePortsStore } from '@/stores/codeStudioRemotePorts'
import { useRemoteSSHStore } from '@/stores/codeStudioRemoteSSH'
import { TunnelRow, useLiveTraffic } from './SshTunnels'

/** Every port forwarded over SSH: the tunnels of all the hosts and the ports of the remote projects. */
export function SshPorts() {
  const tr = useUiTranslation()
  const { profiles, connections, tunnels } = useSshStudio()
  const statuses = useRemoteSSHStore((state) => state.statuses)
  const remote = useRemotePortsStore((state) => state.tunnels)
  const [error, setError] = useState('')
  const ids = Object.keys(statuses).sort((a, b) => a.localeCompare(b)).join(' ')
  useLiveTraffic(tunnels)
  useEffect(() => {
    for (const id of ids.split(' ').filter(Boolean)) void useRemotePortsStore.getState().refresh(`ssh~${id}~`)
  }, [ids])
  const projects = Object.entries(remote).flatMap(([id, ports]) => ports.map((port) => ({ ...port, server: statuses[id]?.label ?? '' })))
  const ordered = [...tunnels].sort((a, b) => Number(b.active) - Number(a.active))
  return (
    <div className="flex min-h-0 flex-1 flex-col gap-3 overflow-auto p-3 text-xs">
      <h2 className="text-sm font-semibold">{tr('Ports of all the servers')}</h2>
      {error && <p role="alert" className="text-error">{error}</p>}
      <h3 className="font-semibold text-text-2">SSH Studio</h3>
      {ordered.length === 0 && <p className="text-text-3">{tr('No tunnels saved. Add them from the Tunnels view of a host.')}</p>}
      <ul className="flex flex-col gap-1">{ordered.map((tunnel) => <TunnelRow key={tunnel.id} tunnel={tunnel} onError={setError}
        online={connections.some((item) => item.id === tunnel.profileId && item.state === 'connected')}
        host={profiles.find((profile) => profile.id === tunnel.profileId)?.name ?? tr('Removed host')} />)}</ul>
      <h3 className="font-semibold text-text-2">{tr('Remote projects of Code Studio')}</h3>
      {projects.length === 0 && <p className="text-text-3">{tr('No ports forwarded by a remote project.')}</p>}
      <ul className="flex flex-col gap-1">{projects.map(({ server, ...port }) => (
        <li key={`${port.sessionId}:${port.localPort}`} className="flex items-center gap-2 rounded border border-border-1 bg-surface-1 px-2 py-1.5">
          <span aria-hidden className="h-2 w-2 shrink-0 rounded-full bg-success" />
          <span className="w-32 shrink-0 truncate text-text-2">{server}</span>
          <span className="min-w-0 flex-1 break-all font-mono">127.0.0.1:{port.localPort} → {port.remotePort}{port.error && <span className="block font-sans text-error">{port.error}</span>}</span>
          <Button size="sm" variant="ghost" onClick={() => void useRemotePortsStore.getState().closeTunnel(port)}><X size={12} className="mr-1" />{tr('Close')}</Button>
        </li>
      ))}</ul>
    </div>
  )
}
