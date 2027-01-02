import { useState } from 'react'
import { Play, Square, Trash2 } from 'lucide-react'
import { Tunnel } from '../../../bindings/github.com/Andrea-Cavallo/adOmnia/internal/sshstudio/models'
import { Button } from '@/components/ui/button'
import { SSH, errorText, useSshStudio } from '@/lib/ssh-studio-api'
import { useUiTranslation } from '@/lib/uiI18n'
import { FIELD } from './HostForm'

const KINDS = { local: 'Local: a port here reaches the server', remote: 'Remote: a port of the server reaches here', socks: 'SOCKS5 proxy from the server' } as const

export function SshTunnels({ host, online }: { host: string; online: boolean }) {
  const tr = useUiTranslation()
  const tunnels = useSshStudio((state) => state.tunnels).filter((tunnel) => tunnel.profileId === host)
  const [kind, setKind] = useState<keyof typeof KINDS>('local')
  const [listen, setListen] = useState('127.0.0.1:8080')
  const [target, setTarget] = useState('127.0.0.1:80')
  const [open, setOpen] = useState(false)
  const [error, setError] = useState('')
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
      <ul className="flex flex-col gap-1">{tunnels.map((tunnel) => (
        <li key={tunnel.id} className="flex items-center gap-2 rounded border border-border-1 bg-surface-1 px-2 py-1.5">
          <span aria-hidden className={`h-2 w-2 shrink-0 rounded-full ${tunnel.active ? 'bg-success' : 'bg-border-2'}`} />
          <span className="w-14 shrink-0 uppercase text-text-3">{tunnel.kind}</span>
          <span className="min-w-0 flex-1 break-all font-mono">{tunnel.listen}{tunnel.target && ` → ${tunnel.target}`}{tunnel.error && <span className="block font-sans text-error">{tunnel.error}</span>}</span>
          {tunnel.active && <span className="text-text-3">{tunnel.connections} {tr('active connections')}</span>}
          {tunnel.active
            ? <Button size="sm" variant="ghost" onClick={() => void SSH.StopTunnel(tunnel.id)}><Square size={12} className="mr-1" />{tr('Stop')}</Button>
            : <Button size="sm" variant="ghost" disabled={!online} onClick={() => void attempt(() => SSH.StartTunnel(tunnel.id))}><Play size={12} className="mr-1" />{tr('Start')}</Button>}
          <Button size="icon" variant="ghost" aria-label={tr('Remove')} title={tr('Remove')} onClick={() => void attempt(() => SSH.DeleteTunnel(tunnel.id))}><Trash2 size={12} /></Button>
        </li>
      ))}</ul>
    </div>
  )
}
