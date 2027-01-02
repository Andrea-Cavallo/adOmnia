import { useEffect } from 'react'
import { ChevronUp, Monitor } from 'lucide-react'
import { CodeStudioRemoteSSHDialog } from '@/components/code-studio/CodeStudioRemoteSSHDialog'
import { SSH, errorText, hostOfRoute, routeOf, startSshStudio, useSshStudio } from '@/lib/ssh-studio-api'
import { subscribeRemoteSSHEvents, useRemoteSSHStore } from '@/stores/codeStudioRemoteSSH'
import { useUiTranslation } from '@/lib/uiI18n'

const CONNECT = ':connect' // no connection id starts with a colon

/** Where API requests, load tests, brokers and network tools connect from: this computer or an SSH server. */
export function RequestRoutePicker() {
  const tr = useUiTranslation()
  const { route, statuses, busy, routeRequests, reconnect, show } = useRemoteSSHStore()
  const connections = useSshStudio((state) => state.connections)
  useEffect(() => { subscribeRemoteSSHEvents(); startSshStudio() }, [])
  const ready = Object.values(statuses).filter((status) => status.state === 'ready' || status.connectionId === route)
  const studio = hostOfRoute(route) // a host of SSH Studio
  const hosts = connections.filter((item) => item.state === 'connected' || item.id === studio)
  const lost = studio !== null ? !connections.some((item) => item.id === studio && item.state === 'connected') : route !== '' && statuses[route]?.state !== 'ready'
  const known = studio !== null ? hosts.some((item) => item.id === studio) : !!statuses[route]
  const studioCall = (work: Promise<unknown>) => void work.catch((reason) => useRemoteSSHStore.setState({ error: errorText(reason), open: true, step: 'connect' }))
  const choose = (value: string) => {
    if (value === CONNECT) void show('connect', null, true)
    else if (hostOfRoute(value) !== null) studioCall(SSH.RouteRequests(hostOfRoute(value) ?? ''))
    else void routeRequests(value)
  }
  return (
    <div className={`flex items-center gap-1 ${lost ? 'text-error' : route ? 'text-accent' : 'text-text-3'}`}
      title={tr('API requests, load tests, brokers and network tools start from here. On a server, localhost is the server.')}>
      <div className="relative flex min-w-0 items-center rounded-lg border border-border-2 bg-surface-1 shadow-sm hover:bg-surface-3 focus-within:ring-1 focus-within:ring-accent">
      <Monitor size={14} aria-hidden="true" className={`pointer-events-none absolute left-2.5 ${lost ? 'text-error' : route ? 'text-accent' : 'text-success'}`} />
      <select value={route} onChange={(event) => choose(event.target.value)} aria-label={tr('Requests start from')}
        className="h-6 max-w-56 cursor-pointer appearance-none truncate rounded-lg border-0 bg-transparent pl-8 pr-7 font-mono text-[11px] text-text-1">
        <option value="">{tr('Requests: this computer')}</option>
        {route && !known && <option value={route}>SSH</option>}
        {ready.map((status) => <option key={status.connectionId} value={status.connectionId}>SSH · {status.label}</option>)}
        {hosts.map((item) => <option key={item.id} value={routeOf(item.id)}>SSH · {item.label}</option>)}
        <option value={CONNECT}>{tr('Connect to an SSH host…')}</option>
      </select>
      <ChevronUp size={13} aria-hidden="true" className="pointer-events-none absolute right-2 text-text-2" />
      </div>
      {lost && <button type="button" disabled={busy} onClick={() => studio !== null ? studioCall(SSH.Connect(studio)) : void reconnect(route)} className="rounded px-1 underline hover:bg-surface-3 disabled:opacity-50">{tr('Reconnect to the server')}</button>}
    </div>
  )
}

/** The Remote SSH dialog, one per window: Code Studio and the picker open the same one. */
export { CodeStudioRemoteSSHDialog as RemoteSSHDialogHost }
