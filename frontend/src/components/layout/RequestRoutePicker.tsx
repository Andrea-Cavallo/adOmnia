import { useEffect } from 'react'
import { MonitorUp } from 'lucide-react'
import { CodeStudioRemoteSSHDialog } from '@/components/code-studio/CodeStudioRemoteSSHDialog'
import { subscribeRemoteSSHEvents, useRemoteSSHStore } from '@/stores/codeStudioRemoteSSH'
import { useUiTranslation } from '@/lib/uiI18n'

const CONNECT = ':connect' // no connection id starts with a colon

/** Where API requests, load tests, brokers and network tools connect from: this computer or an SSH server. */
export function RequestRoutePicker() {
  const tr = useUiTranslation()
  const { route, statuses, busy, routeRequests, reconnect, show } = useRemoteSSHStore()
  useEffect(() => { subscribeRemoteSSHEvents() }, [])
  const ready = Object.values(statuses).filter((status) => status.state === 'ready' || status.connectionId === route)
  const lost = route !== '' && statuses[route]?.state !== 'ready'
  const choose = (value: string) => {
    if (value === CONNECT) void show('connect', null, true)
    else void routeRequests(value)
  }
  return (
    <div className={`flex items-center gap-1 ${lost ? 'text-error' : route ? 'text-accent' : 'text-text-3'}`}
      title={tr('API requests, load tests, brokers and network tools start from here. On a server, localhost is the server.')}>
      <MonitorUp size={11} aria-hidden="true" />
      <select value={route} onChange={(event) => choose(event.target.value)} aria-label={tr('Requests start from')}
        className="h-5 max-w-56 cursor-pointer truncate rounded border-0 bg-surface-1 px-1 text-[10px] hover:bg-surface-3" style={{ color: 'inherit' }}>
        <option value="">{tr('Requests: this computer')}</option>
        {route && !statuses[route] && <option value={route}>SSH</option>}
        {ready.map((status) => <option key={status.connectionId} value={status.connectionId}>SSH · {status.label}</option>)}
        <option value={CONNECT}>{tr('Connect to an SSH host…')}</option>
      </select>
      {lost && <button type="button" disabled={busy} onClick={() => void reconnect(route)} className="rounded px-1 underline hover:bg-surface-3 disabled:opacity-50">{tr('Reconnect to the server')}</button>}
    </div>
  )
}

/** The Remote SSH dialog, one per window: Code Studio and the picker open the same one. */
export { CodeStudioRemoteSSHDialog as RemoteSSHDialogHost }
