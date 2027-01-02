import { useEffect, useState } from 'react'
import { Play, Square, Trash2 } from 'lucide-react'
import { Tunnel } from '../../../bindings/github.com/Andrea-Cavallo/adOmnia/internal/sshstudio/models'
import { Button } from '@/components/ui/button'
import { SSH, errorText, formatBytes, refreshSshStudio, useSshStudio } from '@/lib/ssh-studio-api'
import { useUiTranslation } from '@/lib/uiI18n'
import { FIELD } from './HostForm'

const KINDS = { local: 'Local: a port here reaches the server', remote: 'Remote: a port of the server reaches here', socks: 'SOCKS5 proxy from the server' } as const

/** Reads the traffic again every 2 seconds while a tunnel is open. */
export function useLiveTraffic(tunnels: Tunnel[]) {
  const live = tunnels.some((tunnel) => tunnel.active)
  useEffect(() => {
    if (!live) return
    const timer = setInterval(() => void refreshSshStudio().catch(() => undefined), 2000) // the next reading may work
    return () => clearInterval(timer)
  }, [live])
}

export function TunnelRow({ tunnel, online, host, onError }: { tunnel: Tunnel; online: boolean; host?: string; onError: (text: string) => void }) {
  const tr = useUiTranslation()
  const attempt = (work: Promise<unknown>) => { onError(''); work.catch((reason) => onError(errorText(reason))) }
  return (
    <li className="flex items-center gap-2 rounded border border-border-1 bg-surface-1 px-2 py-1.5">
      <span aria-hidden className={`h-2 w-2 shrink-0 rounded-full ${tunnel.active ? 'bg-success' : 'bg-border-2'}`} />
      {host && <span className="w-32 shrink-0 truncate text-text-2">{host}</span>}
      <span className="w-14 shrink-0 uppercase text-text-3">{tunnel.kind}</span>
      <span className="min-w-0 flex-1 break-all font-mono">{tunnel.listen}{tunnel.target && ` → ${tunnel.target}`}{tunnel.error && <span className="block font-sans text-error">{tunnel.error}</span>}</span>
      {(tunnel.active || tunnel.sent + tunnel.received > 0) && <span className="whitespace-nowrap font-mono text-text-3" title={tr('Sent to and received from the server since the tunnel started')}>↑ {formatBytes(tunnel.sent)} ↓ {formatBytes(tunnel.received)}</span>}
      {tunnel.active && <span className="whitespace-nowrap text-text-3">{tunnel.connections} {tr('active connections')}</span>}
      {tunnel.active
        ? <Button size="sm" variant="ghost" onClick={() => attempt(SSH.StopTunnel(tunnel.id))}><Square size={12} className="mr-1" />{tr('Stop')}</Button>
        : <Button size="sm" variant="ghost" disabled={!online} onClick={() => attempt(SSH.StartTunnel(tunnel.id))}><Play size={12} className="mr-1" />{tr('Start')}</Button>}
      <Button size="icon" variant="ghost" aria-label={tr('Remove')} title={tr('Remove')} onClick={() => attempt(SSH.DeleteTunnel(tunnel.id))}><Trash2 size={12} /></Button>
    </li>
  )
}

export function SshTunnels({ host, online }: { host: string; online: boolean }) {
  const tr = useUiTranslation()
  const tunnels = useSshStudio((state) => state.tunnels).filter((tunnel) => tunnel.profileId === host)
  const [kind, setKind] = useState<keyof typeof KINDS>('local')
  const [listen, setListen] = useState('127.0.0.1:8080')
  const [target, setTarget] = useState('127.0.0.1:80')
  const [open, setOpen] = useState(false)
  const [error, setError] = useState('')
  useLiveTraffic(tunnels)
  const attempt = async (work: () => Promise<unknown>) => {
    setError('')
    try { await work() } catch (reason) { setError(errorText(reason)) }
  }
  const add = () => attempt(() => SSH.SaveTunnel(new Tunnel({ profileId: host, kind, listen: listen.trim(), target: kind === 'socks' ? '' : target.trim(), public: open })))
  return (
    <div className="flex min-h-0 flex-1 flex-col gap-3 overflow-auto p-3 text-xs">
      <form className="flex flex-wrap items-end gap-2" onSubmit={(event) => { event.preventDefault(); void add() }}>
        <label className="flex flex-col gap-1 text-[11px] text-text-3">{tr('Type')}
          <select value={kind} onChange={(event) => setKind(event.target.value as keyof typeof KINDS)} className={FIELD}>{Object.entries(KINDS).map(([id, label]) => <option key={id} value={id}>{tr(label)}</option>)}</select></label>
        <label className="flex flex-col gap-1 text-[11px] text-text-3">{tr('Listens on')}<input required value={listen} onChange={(event) => setListen(event.target.value)} className={`${FIELD} font-mono`} /></label>
        {kind !== 'socks' && <label className="flex flex-col gap-1 text-[11px] text-text-3">{tr('Reaches')}<input required value={target} onChange={(event) => setTarget(event.target.value)} className={`${FIELD} font-mono`} /></label>}
        <label className="flex h-8 items-center gap-1.5 text-text-2"><input type="checkbox" checked={open} onChange={(event) => setOpen(event.target.checked)} />{tr('Allow other computers')}</label>
        <Button type="submit" size="sm">{tr('Add tunnel')}</Button>
      </form>
      {error && <p role="alert" className="text-error">{error}</p>}
      {tunnels.length === 0 && <p className="text-text-3">{tr('No tunnels saved for this host. A tunnel never starts by itself.')}</p>}
      <ul className="flex flex-col gap-1">{tunnels.map((tunnel) => <TunnelRow key={tunnel.id} tunnel={tunnel} online={online} onError={setError} />)}</ul>
    </div>
  )
}
