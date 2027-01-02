import { useEffect, useState } from 'react'
import { Cable, Columns2, FolderCode, Import, ListPlus, Pencil, Plug, Plus, Send, Server, Square, SquareTerminal, Trash2, Unplug, X } from 'lucide-react'
import { Profile } from '../../../bindings/github.com/Andrea-Cavallo/adOmnia/internal/remotessh/client/models'
import { Button } from '@/components/ui/button'
import { CodeStudioTerminalView, closeTerminal } from '@/components/code-studio/CodeStudioTerminalView'
import { startCodeStudioTerminalBus } from '@/components/code-studio/codeStudioTerminalBus'
import { confirm } from '@/lib/confirmDialog'
import { MAX_PANES, SSH, errorText, groupHosts, routeOf, showPane, startSshStudio, useSshStudio } from '@/lib/ssh-studio-api'
import { subscribeRemoteSSHEvents, useRemoteSSHStore } from '@/stores/codeStudioRemoteSSH'
import { useRemotePortsStore } from '@/stores/codeStudioRemotePorts'
import { registerItalianMessages, useUiTranslation } from '@/lib/uiI18n'
import { ITALIAN_SSH_MESSAGES } from '@/lib/translations/ui.it.ssh'
import { showModule } from '@/lib/moduleRouting'
import { cn } from '@/lib/utils'
import { ImportHosts } from './ImportHosts'
import { SshCommands } from './SshCommands'
import { SshFiles } from './SshFiles'
import { SshMonitor } from './SshMonitor'
import { SshPorts } from './SshPorts'
import { SshTunnels } from './SshTunnels'
import { HostForm } from './HostForm'

startCodeStudioTerminalBus()
registerItalianMessages(ITALIAN_SSH_MESSAGES)

interface TerminalTab { id: string; host: string; name: string; ended: boolean }
const VIEWS = { terminal: 'Terminal', files: 'Files', tunnels: 'Tunnels', monitor: 'Monitor' } as const
type View = keyof typeof VIEWS
const DOT: Record<string, string> = { connected: 'bg-success', connecting: 'bg-warning animate-pulse' }
const ignore = () => undefined

/** Daily SSH client: terminals, files, tunnels and load of a server on one shared connection. */
export function SshStudioPanel() {
  const tr = useUiTranslation()
  const { profiles, aliases, connections, tunnels, load, save, remove } = useSshStudio()
  const [selected, setSelected] = useState('')
  const [query, setQuery] = useState('')
  const [editing, setEditing] = useState<Profile | null>(null)
  const [importing, setImporting] = useState(false)
  const [commands, setCommands] = useState(false)
  const [chosenView, setView] = useState<View>('terminal')
  const [tabs, setTabs] = useState<TerminalTab[]>([])
  const [panes, setPanes] = useState<Record<string, string[]>>({}) // terminals side by side, by host
  const [focused, setFocused] = useState<Record<string, string>>({})
  const projectPorts = useRemotePortsStore((state) => state.tunnels)
  const route = useRemoteSSHStore((state) => state.route)
  const [error, setError] = useState('')

  useEffect(() => {
    startSshStudio()
    subscribeRemoteSSHEvents()
    load().catch((reason) => setError(errorText(reason)))
  }, [load])

  const host = profiles.find((profile) => profile.id === selected)
  const limited = !!host?.terminalOnly
  const view = limited ? 'terminal' : chosenView
  const connection = connections.find((item) => item.id === selected)
  const online = connection?.state === 'connected'
  const hostTabs = tabs.filter((tab) => tab.host === selected)
  const kept = (panes[selected] ?? []).filter((id) => hostTabs.some((tab) => tab.id === id))
  const visible = kept.length ? kept : hostTabs.slice(-1).map((tab) => tab.id)
  const active = visible.includes(focused[selected]) ? focused[selected] : visible[visible.length - 1]
  const routed = route === routeOf(selected)
  const unsavedAliases = aliases.filter((alias) => !profiles.some((profile) => profile.alias === alias) && alias.toLowerCase().includes(query.trim().toLowerCase()))

  const attempt = async (work: () => Promise<unknown>) => {
    setError('')
    try { await work() } catch (reason) { setError(errorText(reason)) }
  }
  const show = (id: string) => {
    setPanes((current) => ({ ...current, [selected]: showPane(visible, active, id) }))
    setFocused((current) => ({ ...current, [selected]: id }))
  }
  const openTerminal = async (id: string, beside = false) => {
    const session = await SSH.OpenTerminal(id, 'ssh')
    setTabs((items) => [...items, { id: session.id, host: id, name: `${items.filter((tab) => tab.host === id).length + 1}`, ended: false }])
    setPanes((current) => {
      const open = id === selected ? visible : current[id] ?? []
      return { ...current, [id]: beside ? [...open, session.id] : showPane(open, id === selected ? active : focused[id], session.id) }
    })
    setFocused((current) => ({ ...current, [id]: session.id }))
  }
  const connect = (id: string) => attempt(async () => {
    setSelected(id)
    await SSH.Connect(id)
    if (useSshStudio.getState().connections.find((item) => item.id === id)?.state === 'connected') await openTerminal(id)
  })
  const closeTab = (id: string) => {
    setTabs((items) => items.filter((tab) => tab.id !== id))
    void attempt(() => closeTerminal(id))
  }
  const forget = async (profile: Profile) => {
    if (!await confirm({ title: tr('Remove this saved host?'), message: profile.name, confirmLabel: tr('Remove'), variant: 'danger' })) return
    await attempt(() => remove(profile.id))
    if (selected === profile.id) setSelected('')
  }

  return (
    <div className="flex min-h-0 flex-1 bg-surface-0 text-text-1">
      <aside className="flex w-60 shrink-0 flex-col border-r border-border-1 bg-surface-1">
        <div className="flex items-center gap-1 p-2">
          <input value={query} onChange={(event) => setQuery(event.target.value)} placeholder={tr('Search hosts')} aria-label={tr('Search hosts')}
            className="h-7 min-w-0 flex-1 rounded border border-border-2 bg-surface-0 px-2 text-xs outline-none focus:border-accent" />
          <Button size="icon" variant="ghost" title={tr('New host')} aria-label={tr('New host')} onClick={() => setEditing(new Profile())}><Plus size={14} /></Button>
          <Button size="icon" variant="ghost" title={tr('Import hosts from PuTTY or MobaXterm')} aria-label={tr('Import hosts from PuTTY or MobaXterm')} onClick={() => setImporting(true)}><Import size={14} /></Button>
        </div>
        <nav aria-label={tr('SSH hosts')} className="min-h-0 flex-1 overflow-auto px-1 pb-2">
          {groupHosts(profiles, query).map(([group, items]) => (
            <section key={group}>
              {group && <h3 className="px-2 pb-1 pt-3 text-[10px] font-semibold uppercase tracking-wider text-text-3">{group}</h3>}
              {items.map((profile) => (
                <div key={profile.id} className={cn('group flex items-center rounded', selected === profile.id ? 'bg-surface-3' : 'hover:bg-surface-2')}>
                  <button type="button" onClick={() => setSelected(profile.id)} onDoubleClick={() => void connect(profile.id)} aria-current={selected === profile.id}
                    className="flex min-w-0 flex-1 items-center gap-2 px-2 py-1.5 text-left text-xs">
                    <span aria-hidden className={cn('h-2 w-2 shrink-0 rounded-full', DOT[connections.find((item) => item.id === profile.id)?.state ?? ''] ?? 'bg-border-2')} />
                    {profile.color && <span aria-hidden className="h-4 w-1 shrink-0 rounded-full" style={{ backgroundColor: profile.color }} />}
                    <span className="min-w-0"><span className="block truncate">{profile.name}</span>
                      {!!profile.tags?.length && <span className="block truncate text-[10px] text-text-3">{profile.tags.join(' · ')}</span>}</span>
                  </button>
                  <button type="button" title={tr('Edit')} aria-label={`${tr('Edit')} ${profile.name}`} onClick={() => setEditing(profile)} className="p-1 text-text-3 opacity-0 hover:text-text-1 focus:opacity-100 group-hover:opacity-100"><Pencil size={12} /></button>
                  <button type="button" title={tr('Remove')} aria-label={`${tr('Remove')} ${profile.name}`} onClick={() => void forget(profile)} className="p-1 pr-2 text-text-3 opacity-0 hover:text-error focus:opacity-100 group-hover:opacity-100"><Trash2 size={12} /></button>
                </div>
              ))}
            </section>
          ))}
          {unsavedAliases.length > 0 && <h3 className="px-2 pb-1 pt-3 text-[10px] font-semibold tracking-wider text-text-3">~/.ssh/config</h3>}
          {unsavedAliases.map((alias) => (
            <button key={alias} type="button" onClick={() => void attempt(async () => { const saved = await save(new Profile({ alias, name: alias })); await connect(saved.id) })}
              className="block w-full truncate rounded px-2 py-1.5 text-left font-mono text-xs text-text-2 hover:bg-surface-2">{alias}</button>
          ))}
        </nav>
        <button type="button" aria-pressed={!host} onClick={() => setSelected('')} className={cn('flex items-center gap-2 border-t border-border-1 px-3 py-2 text-left text-xs', host ? 'text-text-2 hover:bg-surface-2' : 'bg-surface-3')}>
          <Cable size={13} />{tr('Ports of all the servers')}<span className="ml-auto text-text-3">{tunnels.filter((tunnel) => tunnel.active).length + Object.values(projectPorts).flat().length || ''}</span></button>
      </aside>

      <section className="flex min-w-0 flex-1 flex-col">
        {host ? (
          <header className="flex h-10 shrink-0 items-center gap-2 border-b border-border-1 px-3">
            {host.color && <span aria-hidden className="h-5 w-1 shrink-0 rounded-full" style={{ backgroundColor: host.color }} />}
            <span className="truncate text-sm font-semibold">{host.name}</span>
            {host.tags?.map((tag) => <button key={tag} type="button" title={tr('Show the hosts with this tag')} onClick={() => setQuery(tag)} className="shrink-0 rounded bg-surface-2 px-1.5 py-0.5 text-[10px] text-text-2 hover:bg-surface-3">{tag}</button>)}
            <div role="tablist" className="ml-3 flex gap-1">
              {(Object.keys(VIEWS) as View[]).filter((id) => !limited || id === 'terminal').map((id) => (
                <button key={id} type="button" role="tab" aria-selected={view === id} onClick={() => setView(id)}
                  className={cn('rounded px-2 py-1 text-xs', view === id ? 'bg-surface-3 text-text-1' : 'text-text-3 hover:text-text-1')}>
                  {tr(VIEWS[id])}
                </button>
              ))}
            </div>
            <span className="flex-1" />
            {!limited && <Button size="sm" variant="ghost" title={tr('Open a folder of this server in Code Studio, with debugger and Git. It signs in again with the system OpenSSH.')} onClick={() => showModule('codestudio', { kind: 'ssh-project', profileId: host.id })}><FolderCode size={13} className="mr-1" />{tr('Open as project')}</Button>}
            {((online && !limited) || routed) && <Button size="sm" variant="ghost" aria-pressed={routed} className={cn(routed && (online ? 'text-accent' : 'text-error'))}
              title={tr('API requests, load tests, brokers and network tools start from here. On a server, localhost is the server.')}
              onClick={() => void attempt(() => routed ? useRemoteSSHStore.getState().routeRequests('') : SSH.RouteRequests(host.id))}>
              <Send size={13} className="mr-1" />{tr(routed ? 'API requests start here' : 'Send API requests from here')}</Button>}
            {connection?.state === 'connecting' ? <Button size="sm" variant="ghost" onClick={() => void SSH.Disconnect(host.id)}>{tr('Cancel connection')}</Button>
              : online ? <Button size="sm" variant="ghost" onClick={() => void SSH.Disconnect(host.id)}><Unplug size={13} className="mr-1" />{tr('Disconnect')}</Button>
                : <Button size="sm" onClick={() => void connect(host.id)}><Plug size={13} className="mr-1" />{tr(connection ? 'Reconnect' : 'Connect')}</Button>}
          </header>
        ) : (
          <div className="flex shrink-0 flex-col items-center gap-3 border-b border-border-1 p-8 text-center">
            <Server size={24} className="text-text-3" />
            <p className="max-w-sm text-sm text-text-2">{tr('Choose a host, or add one. Terminals, files and tunnels share one connection: you sign in once.')}</p>
            <Button size="sm" onClick={() => setEditing(new Profile())}><Plus size={13} className="mr-1" />{tr('New host')}</Button>
          </div>
        )}
        {!host && <SshPorts />}
        {(error || connection?.error) && <p role="alert" className="flex items-start gap-2 whitespace-pre-wrap border-b border-error/30 bg-error/10 px-3 py-2 text-xs text-error"><span className="flex-1 break-words">{error || connection?.error}</span>
          {error && <button type="button" aria-label={tr('Close')} onClick={() => setError('')}><X size={12} /></button>}</p>}

        {host && view === 'terminal' && (
          <div className="flex h-8 shrink-0 items-center gap-1 border-b border-border-1 px-2">
            {hostTabs.map((tab) => (
              <span key={tab.id} className={cn('flex items-center rounded text-xs', tab.id === active ? 'bg-surface-3' : visible.includes(tab.id) ? 'bg-surface-2' : 'text-text-3 hover:bg-surface-2')}>
                <button type="button" onClick={() => show(tab.id)} className={cn('flex items-center gap-1 py-1 pl-2', tab.ended && 'line-through opacity-60')}><SquareTerminal size={12} />{tab.name}</button>
                <button type="button" aria-label={`${tr('Close')} ${tab.name}`} onClick={() => closeTab(tab.id)} className="p-1 hover:text-error"><X size={11} /></button>
              </span>
            ))}
            <Button size="icon" variant="ghost" disabled={!online} title={tr('New terminal')} aria-label={tr('New terminal')} onClick={() => void attempt(() => openTerminal(host.id))}><Plus size={13} /></Button>
            <Button size="icon" variant="ghost" disabled={!online || visible.length === 0 || visible.length >= MAX_PANES} title={tr('New terminal beside')} aria-label={tr('New terminal beside')} onClick={() => void attempt(() => openTerminal(host.id, true))}><Columns2 size={13} /></Button>
            {visible.length > 1 && active && <Button size="icon" variant="ghost" title={tr('Show only this terminal')} aria-label={tr('Show only this terminal')} onClick={() => setPanes((current) => ({ ...current, [selected]: [active] }))}><Square size={12} /></Button>}
            <span className="flex-1" />
            <Button size="sm" variant="ghost" aria-pressed={commands} className={cn(commands && 'text-accent')} onClick={() => setCommands(!commands)}><ListPlus size={13} className="mr-1" />{tr('Commands')}</Button>
          </div>
        )}
        {/* Every terminal stays mounted: its text survives a change of host, tab or view, and a lost connection. */}
        <div className={cn('flex min-h-0 flex-1', (!host || view !== 'terminal') && 'hidden')}>
        <div className={cn('flex min-h-0 min-w-0 flex-1 gap-px bg-border-1', (!host || view !== 'terminal') && 'hidden')}>
          {tabs.map((tab) => (
            <div key={tab.id} style={{ order: visible.indexOf(tab.id) }} className={cn('h-full min-w-0 flex-1 overflow-hidden border-t-2 bg-surface-0 p-1', tab.id === active && visible.length > 1 ? 'border-accent' : 'border-transparent', !visible.includes(tab.id) && 'hidden')}>
              <CodeStudioTerminalView terminalId={tab.id} active={tab.id === active && view === 'terminal'} onOpenLink={ignore} onCommand={ignore} onFind={ignore} onFocus={(id) => setFocused((current) => ({ ...current, [tab.host]: id }))}
                onExit={(id) => setTabs((items) => items.map((item) => item.id === id ? { ...item, ended: true } : item))} />
            </div>
          ))}
        </div>
        {commands && host && <SshCommands active={active} visible={visible} />}
        </div>
        {host && view === 'files' && <SshFiles key={host.id} host={host.id} online={online} terminal={hostTabs.find((tab) => tab.id === active && !tab.ended)?.id} />}
        {host && view === 'monitor' && <SshMonitor key={host.id} host={host.id} online={online} />}
        {host && view === 'tunnels' && <SshTunnels key={host.id} host={host.id} online={online} />}
      </section>
      {editing && <HostForm profile={editing} groups={[...new Set(profiles.map((profile) => profile.group ?? '').filter(Boolean))]} onClose={() => setEditing(null)}
        onSave={async (profile, password) => { const saved = await save(profile); if (password) await SSH.SetPassword(saved.id, password); setSelected(saved.id); setEditing(null) }} />}
      {importing && <ImportHosts onClose={() => setImporting(false)} onDone={async () => { await load(); setImporting(false) }} />}
    </div>
  )
}
