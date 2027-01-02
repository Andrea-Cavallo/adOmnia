import { GitActivity } from '../GitActivity'
import { useCallback, useEffect, useState } from 'react'
import { Window } from '@wailsio/runtime'
import { ChevronRight, PanelLeft, Search, FolderOpen, Grid2x2, Maximize2, Minimize2, PanelTop, Plus, Save, X } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Prompt } from '@/components/ui/prompt'
import { confirm } from '@/lib/confirmDialog'
import { agentSpace, type SpaceAgent } from '@/lib/agent-space-api'
import { snapshotRail } from '@/lib/agentSpaceSnapshot'
import { cn } from '@/lib/utils'
import { useAgentSpaceStore } from '@/stores/agentSpace'
import { useErrorToast } from '@/hooks/useErrorToast'
import { useAppStore } from '@/stores/app'
import { useSettingsStore } from '@/stores/settings'
import { useTabsStore } from '@/stores/tabs'
import './agentWorkspace.css'
import { agentFolders } from './agentFolders'
import { useCollectionsStore } from '@/stores/collections'
import { AgentForm } from './AgentForm'
import { STATUS_LABEL, type AgentStatus } from './agentStatus'
import { AgentPane } from './AgentPane'
import type { Say } from './agentUi'
import { ProjectRefs } from './ProjectRefs'

const SHORTCUT_KEY = 'adomnia.agents.fullscreenShortcut'
const DEFAULT_SHORTCUT = 'F11'
const readShortcut = () => { try { return localStorage.getItem(SHORTCUT_KEY) || DEFAULT_SHORTCUT } catch { return DEFAULT_SHORTCUT } }

function shortcutOf(event: KeyboardEvent): string {
  if (['Control', 'Shift', 'Alt', 'Meta'].includes(event.key)) return ''
  return [event.ctrlKey && 'Ctrl', event.metaKey && 'Meta', event.altKey && 'Alt', event.shiftKey && 'Shift', event.key.length === 1 ? event.key.toUpperCase() : event.key].filter(Boolean).join('+')
}

interface Ask { title: string; value: string; done: (value: string) => Promise<unknown> }

export function AgentWorkspacePanel() {
  const italian = useSettingsStore((state) => state.settings.appearance.language === 'it')
  const say = useCallback<Say>((it, en) => (italian ? it : en), [italian])
  const store = useAgentSpaceStore()
  const { refresh, run } = store
  useErrorToast(store.error || null, () => useAgentSpaceStore.setState({ error: '' }))
  const [ask, setAsk] = useState<Ask | null>(null)
  const workspace = useCollectionsStore(state => state.activeWorkspaceId)
  const recentKey = 'adomnia.agents.recent.' + workspace
  const [recent, setRecent] = useState('')
  useEffect(() => {
    let cancelled = false
    void run(async () => {
      await refresh()
      const state = useAgentSpaceStore.getState()
      if (cancelled || state.current) return
      setRecent('')
      let id = ''
      try { id = localStorage.getItem(recentKey) ?? '' } catch { return }
      if (!id || !state.projects.some(p => p.sessions?.some(session => session.id === id))) return
      setRecent(id)
      if (!useTabsStore.getState().tabs.length && useAppStore.getState().activeRail === 'agents') await state.open(id)
    })
    return () => { cancelled = true }
  }, [run, refresh, recentKey])
  const sessionId = store.current?.session.id
  useEffect(() => {
    if (!sessionId) return
    setRecent(sessionId)
    try { localStorage.setItem(recentKey, sessionId) } catch { /* Session data still lives in the store. */ }
  }, [sessionId, recentKey])
  const act = (work: () => Promise<unknown>) => run(async () => { await work(); await refresh() })

  const openSession = (id: string) => act(async () => {
    // Without an open session these tabs are saved nowhere: opening one replaces them.
    if (!store.current && useTabsStore.getState().tabs.some((tab) => tab.dirty) && !await confirm({
      title: say('Richieste non salvate', 'Unsaved requests'),
      message: say('Se la sessione contiene richieste, sostituiscono le schede aperte, comprese quelle non salvate.', 'If the session holds requests, they replace the open tabs, unsaved ones included.'),
      confirmLabel: say('Apri sessione', 'Open session'), cancelLabel: say('Annulla', 'Cancel'),
    })) return
    await store.open(id)
  })
  const newProject = () => act(async () => {
    const folder = await agentSpace.PickFolder(say('Cartella del progetto', 'Project folder'))
    if (!folder) return
    setAsk({ title: say('Nome del progetto', 'Project name'), value: folder.split(/[\\/]/).pop() ?? '', done: async (name) => {
      const project = await agentSpace.CreateProject(name, folder)
      await store.open((await agentSpace.CreateSession(project.id, say('Prima sessione', 'First session'))).id)
    } })
  })
  const moveProject = (id: string) => act(async () => {
    const folder = await agentSpace.PickFolder(say('Nuova cartella del progetto', 'New project folder'))
    if (!folder) return
    await agentSpace.SetProjectFolder(id, folder)
    await store.syncRunning()
  })
  const remove = (name: string, work: () => Promise<unknown>) => act(async () => {
    if (await confirm({ title: say('Rimuovere?', 'Remove?'), message: say(`"${name}" esce dall’elenco e i suoi agenti si fermano. I file del progetto restano dove sono.`, `"${name}" leaves the list and its agents stop. The project files stay where they are.`), confirmLabel: say('Rimuovi', 'Remove'), cancelLabel: say('Annulla', 'Cancel'), variant: 'danger' })) await work()
  })

  const lastSession = store.projects.flatMap(item => item.sessions ?? []).find(item => item.id === recent)
  const link = 'text-text-3 hover:text-text-1 hover:underline'
  return (
    <div className="flex min-h-0 flex-1 flex-col bg-surface-0">
      {store.current ? <SessionView key={sessionId} openSession={openSession} onClosed={() => { try { localStorage.removeItem(recentKey) } catch { /* storage unavailable */ } }} say={say} act={act} moveProject={moveProject} ask={setAsk} /> : (
        <div className="mx-auto flex w-full max-w-4xl flex-1 flex-col gap-4 overflow-auto p-6">
          <div className="flex items-center gap-2"><h1 className="flex-1 text-base font-semibold text-text-1">{say('Apri recente', 'Open recent')}</h1><Button size="sm" onClick={() => void newProject()}><Plus size={12} />{say('Nuovo progetto', 'New project')}</Button></div>
          {lastSession && <button className="aw-resume" onClick={() => void openSession(lastSession.id)}><PanelTop size={16} />{say('Riprendi', 'Continue')} · {lastSession.name}</button>}
          {store.projects.length === 0 && <p className="text-sm text-text-3">{say('Crea un progetto da una cartella. Ogni sessione conserva agenti, richieste aperte e filtri.', 'Create a project from a folder. Each session keeps its agents, open requests and filters.')}</p>}
          {store.projects.map(({ project, folderMissing, sessions }) => (
            <section key={project.id} className="rounded border border-border-1 bg-surface-1">
              <header className="flex flex-wrap items-center gap-3 border-b border-border-1 px-3 py-2 text-[11px]">
                <strong className="text-sm text-text-1">{project.name}</strong><GitActivity path={project.folder} watch /><span className="min-w-0 flex-1 truncate font-mono text-text-3" title={project.folder}>{project.folder}</span>
                {folderMissing && <button type="button" className="text-warning hover:underline" onClick={() => void moveProject(project.id)}>{say('Cartella mancante: ricollega', 'Folder missing: relink')}</button>}
                <button type="button" className={link} onClick={() => setAsk({ title: say('Nuova sessione', 'New session'), value: '', done: async (name) => store.open((await agentSpace.CreateSession(project.id, name)).id) })}>{say('Nuova sessione', 'New session')}</button>
                <button type="button" className={link} onClick={() => setAsk({ title: say('Rinomina progetto', 'Rename project'), value: project.name, done: (name) => agentSpace.RenameProject(project.id, name) })}>{say('Rinomina', 'Rename')}</button>
                <button type="button" className={link} onClick={() => void remove(project.name, () => agentSpace.RemoveProject(project.id))}>{say('Rimuovi', 'Remove')}</button>
              </header>
              {sessions?.map((session) => (
                <div key={session.id} className="flex items-center gap-3 px-3 py-1.5 text-[11px] hover:bg-surface-2">
                  <button type="button" className="min-w-0 flex-1 truncate text-left text-xs text-text-1" onClick={() => void openSession(session.id)}>{session.name}<span className="ml-2 text-text-4">{new Date(String(session.updatedAt)).toLocaleString()} · {session.agents?.length ?? 0} {say('agenti', 'agents')}</span></button>
                  <button type="button" className="text-accent hover:underline" onClick={() => void openSession(session.id)}>{say('Riprendi sessione', 'Resume session')}</button>
                  <button type="button" className={link} onClick={() => setAsk({ title: say('Rinomina sessione', 'Rename session'), value: session.name, done: (name) => agentSpace.RenameSession(session.id, name) })}>{say('Rinomina', 'Rename')}</button>
                  <button type="button" className={link} onClick={() => setAsk({ title: say('Duplica sessione', 'Duplicate session'), value: `${session.name} 2`, done: (name) => agentSpace.DuplicateSession(session.id, name) })}>{say('Duplica', 'Duplicate')}</button>
                  <button type="button" className={link} onClick={() => void remove(session.name, () => agentSpace.RemoveSession(session.id))}>{say('Rimuovi', 'Remove')}</button>
                </div>
              ))}
            </section>
          ))}
        </div>
      )}
      {ask && <Prompt open title={ask.title} defaultValue={ask.value} onCancel={() => setAsk(null)} onConfirm={(value) => { setAsk(null); void act(() => ask.done(value)) }} />}
    </div>
  )
}

interface SessionViewProps { openSession: (id: string) => Promise<boolean>; onClosed: () => void; say: Say; act: (work: () => Promise<unknown>) => Promise<boolean>; moveProject: (id: string) => Promise<boolean>; ask: (ask: Ask) => void }

function SessionView({ say, act, moveProject, ask, openSession, onClosed }: SessionViewProps) {
  const store = useAgentSpaceStore()
  const [form, setForm] = useState<{ agent: SpaceAgent | null } | null>(null)
  /** 'all' is the grid; an agent id is that terminal alone. */
  const [full, setFull] = useState<string | null>(null)
  const [shortcut, setShortcut] = useState(readShortcut)
  const [statuses, setStatuses] = useState<Record<string, AgentStatus>>({})
  const reportStatus = useCallback((id: string, value: AgentStatus) => {
    setStatuses(old => old[id] === value ? old : { ...old, [id]: value })
  }, [])
  const [searchCollapsed, setSearchCollapsed] = useState<string[]>([])
  const [query, setQuery] = useState('')
  const [switching, setSwitching] = useState(false)
  const [recording, setRecording] = useState(false)
  const visible = useAppStore((state) => state.activeRail === 'agents')
  const { current, layout } = store
  const agents = current?.session.agents ?? []
  const active = agents.find((item) => item.id === layout.active)?.id ?? agents[0]?.id ?? ''

  const toggleFull = useCallback((target: string) => setFull((value) => {
    const next = value === null ? target : null
    void (next ? Window.Fullscreen() : Window.UnFullscreen()).catch(() => undefined)
    return next
  }), [])
  useEffect(() => {
    if (!visible) return
    const onKey = (event: KeyboardEvent) => {
      const pressed = shortcutOf(event)
      if (!pressed || (!recording && pressed !== shortcut)) return
      event.preventDefault()
      event.stopPropagation()
      if (!recording) { toggleFull('all'); return }
      setRecording(false)
      setShortcut(pressed)
      try { localStorage.setItem(SHORTCUT_KEY, pressed) } catch { /* the choice just does not persist */ }
    }
    window.addEventListener('keydown', onKey, true)
    return () => window.removeEventListener('keydown', onKey, true)
  }, [visible, recording, shortcut, toggleFull])

  if (!current) return null
  const { project, session } = current
  const rail = snapshotRail(current.content.state)
  const single = full !== null && full !== 'all' ? full : layout.view === 'tabs' ? active : null
  const sidebar = layout.sidebar !== false && !full
  const match = (text: string) => text.toLowerCase().includes(query.trim().toLowerCase())
  const collapsed = query.trim() ? searchCollapsed : layout.collapsedFolders ?? []
  const folders = agentFolders(agents, project.project.folder, current.running).map(group => ({
    ...group,
    agents: group.agents.filter(item => match([item.name, item.cli, item.model, group.path].join(' '))),
  })).filter(group => group.agents.length)
  const sessions = store.projects.flatMap(group => (group.sessions ?? []).map(item => ({ item, name: group.project.name })))
    .filter(({ item, name }) => match(name + ' ' + item.name))
    .sort((a, b) => Date.parse(String(b.item.updatedAt)) - Date.parse(String(a.item.updatedAt)))
  const fullLabel = full ? say('Esci da schermo intero', 'Exit full screen') : say('Schermo intero', 'Full screen')
  const newAgent = say('Nuovo agente', 'New agent')
  const search = say('Cerca agenti e sessioni', 'Search agents and sessions')
  const select = (id: string) => {
    store.setLayout({ active: id, view: 'tabs' })
    if (full && full !== 'all') setFull(id)
  }
  return (
    <div className={cn('aw-shell', full && visible && 'fixed inset-0 z-50 bg-surface-0')}>
      {sidebar && <aside className="aw-side" aria-label={say('Navigazione agenti', 'Agent navigation')}>
        <div className="aw-head">
          <strong>{say('Agenti', 'Agents')}</strong><span>{agents.length}</span>
          <button type="button" aria-label={newAgent} title={newAgent} onClick={() => setForm({ agent: null })}><Plus size={16} /></button>
        </div>
        <label className="aw-search"><Search size={15} /><input type="search" aria-label={search} placeholder={say('Cerca…', 'Search…')} value={query} onChange={event => { setQuery(event.target.value); setSearchCollapsed([]) }} /></label>
        <div className="aw-list">
          {folders.map(group => {
            const expanded = !collapsed.includes(group.key)
            return <div key={group.key} className="aw-folder">
              <button type="button" className="aw-folder-head" title={group.path} aria-expanded={expanded}
                onClick={() => {
                  const others = collapsed.filter(key => key !== group.key)
                  const next = expanded ? [...others, group.key] : others
                  if (query.trim()) setSearchCollapsed(next)
                  else store.setLayout({ collapsedFolders: next })
                }}>
                <ChevronRight size={12} /><FolderOpen size={14} />
                <span dir="auto">{group.name}</span><small>{group.agents.length}</small><GitActivity path={group.path} watch compact embedded />
              </button>
              {expanded && group.agents.map(item => {
                const live = current.running.some(run => run.agentId === item.id && run.terminal.status === 'running')
                const status = statuses[item.id] ?? 'ready'
                const label = live && status === 'ready' ? say('Attivo', 'Live') : say(...STATUS_LABEL[status])
                const details = [item.name, item.cli, item.model, label].filter(Boolean).join(' · ')
                return <button type="button" className="aw-agent" key={item.id} aria-current={active === item.id}
                  aria-label={details} title={details} onClick={() => select(item.id)}>
                  <b>{item.cli.slice(0, 2).toUpperCase()}</b>
                  <strong>{item.name}</strong>
                  <span className="aw-state" data-live={live} data-state={status}>{status === 'waiting' && say('Attesa', 'Waiting')}</span>
                </button>
              })}
            </div>
          })}
          {!folders.length && <p>{agents.length ? say('Nessun agente trovato', 'No matching agents') : say('Nessun agente', 'No agents yet')}</p>}
        </div>
        <div className="aw-head aw-sessions">
          <strong>{say('Sessioni', 'Sessions')}</strong>
          <button type="button" aria-label={say('Nuova sessione', 'New session')} title={say('Nuova sessione', 'New session')} onClick={() => ask({ title: say('Nuova sessione', 'New session'), value: '', done: async name => store.open((await agentSpace.CreateSession(project.project.id, name)).id) })}><Plus size={16} /></button>
        </div>
        <div className="aw-list aw-history">
          {sessions.map(({ item, name }) => <button key={item.id} type="button" disabled={switching} aria-current={item.id === session.id}
            title={name + ' / ' + item.name} onClick={async () => {
              if (item.id === session.id) return
              setSwitching(true)
              try { await openSession(item.id) } finally { setSwitching(false) }
            }}>
            <span className="aw-meta">{name}<time>{new Date(String(item.updatedAt)).toLocaleDateString(undefined, { day: 'numeric', month: 'short' })}</time></span>
            <strong>{item.name}</strong>
          </button>)}
          {!sessions.length && <p>{say('Nessuna sessione trovata', 'No matching sessions')}</p>}
        </div>
      </aside>}
      <div className="aw-main">
      <div className="aw-toolbar">
        {!full && <button type="button" aria-label={say('Barra laterale', 'Sidebar')} aria-pressed={sidebar} onClick={() => store.setLayout({ sidebar: !sidebar })}><PanelLeft size={16} /></button>}
        <strong className="text-xs text-text-1">{project.project.name} / {session.name}</strong>
        <GitActivity path={project.project.folder} watch />
        <button type="button" onClick={() => void moveProject(project.project.id)} title={say('Cambia cartella progetto', 'Change project folder')} className={cn('flex min-w-0 max-w-md items-center gap-1 rounded px-1 font-mono hover:bg-surface-3', project.folderMissing ? 'text-warning' : 'text-text-3')}><FolderOpen size={11} /><span className="truncate">{project.folderMissing ? say('Cartella mancante: ricollega', 'Folder missing: relink') : project.project.folder}</span></button>
        <ProjectRefs say={say} project={project.project} />
        {rail && rail !== 'agents' && <button type="button" className="text-accent hover:underline" onClick={() => useAppStore.getState().setActiveRail(rail)}>{say('Torna al modulo salvato', 'Go to the saved module')}</button>}
        <span className="flex-1" />
        {!sidebar && <Button size="sm" onClick={() => setForm({ agent: null })}><Plus size={12} />{newAgent}</Button>}
        <Button variant="ghost" size="sm" aria-pressed={layout.view === 'tabs'} title={say('Griglia o schede', 'Grid or tabs')} aria-label={say('Griglia o schede', 'Grid or tabs')} onClick={() => store.setLayout({ view: layout.view === 'grid' ? 'tabs' : 'grid' })}>{layout.view === 'grid' ? <PanelTop size={13} /> : <Grid2x2 size={13} />}</Button>
        <button type="button" className="aw-icon" aria-label={fullLabel} title={fullLabel} onClick={() => toggleFull('all')}>{full ? <Minimize2 size={15} /> : <Maximize2 size={15} />}</button>
        <button type="button" className="rounded border border-border-2 px-1.5 py-0.5 font-mono text-text-3" title={say('Cambia scorciatoia', 'Change shortcut')} onClick={() => setRecording(true)}>{recording ? say('Premi i tasti…', 'Press the keys…') : shortcut}</button>
        <button type="button" className="aw-icon" aria-label={say('Salva con nome', 'Save as')} title={say('Salva con nome', 'Save as')} onClick={() => ask({ title: say('Salva sessione con nome', 'Save session as'), value: session.name, done: async (name) => { await store.saveNow(); store.apply(await agentSpace.RenameSession(session.id, name)) } })}><Save size={16} /></button>
        <button type="button" className="aw-icon" aria-label={say('Chiudi sessione', 'Close session')} title={say('Chiudi sessione', 'Close session')} onClick={() => void act(async () => {
          const alive = current.running.filter((item) => item.terminal.status === 'running').length
          if (alive && !await confirm({ title: say('Chiudere la sessione?', 'Close the session?'), message: say(`${alive} agenti in esecuzione verranno fermati.`, `${alive} running agents will be stopped.`), confirmLabel: say('Ferma e chiudi', 'Stop and close'), cancelLabel: say('Annulla', 'Cancel'), variant: 'danger' })) return
          if (full) toggleFull('all')
          await store.close()
          onClosed()
        })}><X size={16} /></button>
      </div>
      {store.missing.length > 0 && <p role="status" className="border-b border-border-1 px-3 py-1.5 text-xs text-warning">{say('Da ricollegare, il resto è ripristinato:', 'To relink, the rest is restored:')} {store.missing.join(', ')}</p>}
      {single && !sidebar && (
        <div role="tablist" className="flex shrink-0 gap-1 overflow-x-auto whitespace-nowrap border-b border-border-1 px-2 pt-1">
          {agents.map((item) => <button key={item.id} type="button" role="tab" aria-selected={item.id === single} className={cn('rounded-t px-3 py-1 text-xs', item.id === single ? 'bg-surface-2 text-text-1' : 'text-text-3 hover:text-text-1')} onClick={() => select(item.id)}>{item.name}</button>)}
        </div>
      )}
      {agents.length === 0 && <p className="p-6 text-sm text-text-3">{say('Aggiungi il primo agente: scegli CLI, modello, cartella e permessi.', 'Add the first agent: choose CLI, model, folder and permissions.')}</p>}
      {/* Every terminal stays mounted: changing layout never loses output or half-typed input. */}
      <div className="aw-terminals grid min-h-0 flex-1 gap-2 overflow-auto" data-single={!!single} style={{ gridTemplateColumns: single ? 'minmax(0, 1fr)' : 'repeat(auto-fit, minmax(min(100%, 480px), 1fr))', gridAutoRows: single ? 'minmax(260px, 1fr)' : 'minmax(380px, 1fr)' }}>
        {agents.map((item) => (
          <div key={item.id} className={cn('min-h-0 min-w-0', single && item.id !== single ? 'hidden' : 'grid')}>
            <AgentPane onStatus={reportStatus} say={say} agent={item} projectFolder={project.project.folder} full={full === item.id} onFull={() => toggleFull(item.id)} onEdit={() => setForm({ agent: item })} />
          </div>
        ))}
      </div>
      </div>
      {form && <AgentForm say={say} agent={form.agent} projectFolder={project.project.folder} onClose={() => setForm(null)} />}
    </div>
  )
}
