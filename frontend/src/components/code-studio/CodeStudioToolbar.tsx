import { useLiveGit, applies } from '@/lib/git/liveActivity'
import { REMOTE_NO_DEBUGGER, REMOTE_UNAVAILABLE } from './codeStudioCommands'
import { isRemoteSessionId, sessionMenuLabel } from '@/lib/code-studio/remoteSession'
import { connectionOfSession, useRemoteSSHStore } from '@/stores/codeStudioRemoteSSH'
import { FEATURE_REGISTRY, RAIL_CATEGORIES, getFeatureLabel } from '@/lib/featureRegistry'
import { canDetachPanel } from '@/lib/panel-windows-api'
import { codeStudioWindowContext } from '@/lib/code-studio-window-api'
import { CodeStudioModal } from './CodeStudioModal'
import { templateFor } from '@/lib/code-studio/runFormSchema'
import { configurationTestTarget, needsGoToolchain } from '@/lib/code-studio/runToolbarActions'
import { useEffect, useMemo, useState } from 'react'
import { useCodeStudioWindowsStore } from '@/stores/codeStudioWindows'
import { FolderGit2, GitBranch, FolderOpen, FolderPlus, FolderX, History, PackageCheck, PackageSearch, RefreshCw, Settings2, Terminal } from 'lucide-react'
import { AlertCircle, Bug, Check, ChevronDown, Hammer, Loader2, Maximize2, PanelLeft, PanelLeftClose, PanelLeftOpen, PanelBottom, PanelRight, Play, Plus, Search, Square } from 'lucide-react'
import { Container, Database, Layers, LayoutGrid, LayoutList, Send, Server, ServerCog } from 'lucide-react'
import type { RailItem } from '@/lib/navigation'
import { openRailItemInWindow, usePanelWindowsStore } from '@/stores/panelWindows'
import { ContextMenu, type ContextMenuItem } from '@/components/ui/ContextMenu'
import type { GoIDEExecution, GoIDERunConfiguration, GoIDESession, GoIDEToolchainInfo, GoIDERecentProject } from '@/lib/code-studio-api'
import { CodeStudioFolderIcon } from './CodeStudioFolderIcon'
import { projectProfile } from '@/lib/code-studio/projectProfile'
import { ideLanguage, IDE_LANGUAGE_NAMES } from '@/components/ide/languages'
import { LanguageBrandIcon } from '@/components/ide/LanguageBrandIcon'
import { useCodeStudioStore } from '@/stores/codeStudio'
import { useCodeStudioLspStore } from '@/stores/codeStudioLsp'
import { useAppStore } from '@/stores/app'
import { useDevSessionStore } from '@/stores/devSession'
import { groupConfigurationsByUnit, unitOfConfiguration } from '@/lib/code-studio/runUnits'
import { useDetectedRunItems } from './useDetectedRunItems'
import { useCodeStudioTitlebar, CodeStudioWindowControls } from './CodeStudioTitlebar'

interface CodeStudioToolbarProps {
  sessions: GoIDESession[]
  /** Progetti recenti non aperti: il menu del progetto permette di riaprirli. */
  recentProjects?: GoIDERecentProject[]
  onOpenRecent?: (path: string) => void
  activeSession: GoIDESession
  /** Linguaggio del file attivo: in un progetto misto gli strumenti Go si nascondono su un file Python o Java. */
  activeLanguage?: string
  /** Menu principale ☰ (vedi CodeStudioMenuBar). */
  mainMenu: React.ReactNode
  /** Controlli aggiuntivi mostrati accanto al progetto (es. branch Git). */
  extra?: React.ReactNode
  /** Selettore del workspace Code Studio, a destra. */
  trailing?: React.ReactNode
  activeExecution: GoIDEExecution | null
  toolchain: GoIDEToolchainInfo | null
  loading: boolean
  runConfigurations: GoIDERunConfiguration[]
  activeConfigId: string | null
  onSelectConfiguration: (configId: string | null) => void
  onSelect: (sessionId: string) => void
  onOpenProject: () => void
  onCreateProject: () => void
  onClone: () => void
  onDetectToolchain: () => void
  onToolchainSettings: () => void
  onDependencies: () => void
  onConfigure: () => void
  onSearchEverywhere: () => void
  onBuild: () => void
  onRun: () => void
  onDebug: () => void
  onTest: () => void
  onTidy: () => void
  onStop: () => void
  onClose: () => void
  /** Solo nella finestra principale: Code Studio a tutta finestra senza rail né intestazione di adOmnia. */
  maximized?: boolean
  onToggleMaximize?: () => void
}

type ToolbarMenu = 'project' | 'config' | 'more' | 'studios' | 'running'

/** The adOmnia modules you use next to the code: each opens in its own window, beside the IDE. */
const STUDIOS: ReadonlyArray<{ rail: RailItem; label: string; icon: typeof Send }> = [
  { rail: 'collections', label: 'API Workspace', icon: LayoutList },
  { rail: 'database', label: 'Database Studio', icon: Database },
  { rail: 'broker', label: 'Broker Studio', icon: Server },
  { rail: 'mock', label: 'Mock Server', icon: ServerCog },
  { rail: 'grpc', label: 'gRPC Client', icon: Send },
  { rail: 'dockerlab', label: 'Docker Lab', icon: Container },
]
const STUDIO_PREFIX = 'studio:'

interface OpenMenu {
  kind: ToolbarMenu
  x: number
  y: number
}

const SESSION_PREFIX = 'session:'
const RECENT_PREFIX = 'recent:'
const MAX_RECENT_IN_MENU = 8
const CONFIG_PREFIX = 'config:'
const DETECTED_PREFIX = 'detected:'
const RUN_FOCUS_PREFIX = 'run-focus:'
const RUN_STOP_PREFIX = 'run-stop:'

function goVersion(toolchain: GoIDEToolchainInfo | null): string {
  if (!toolchain?.available) return 'Go not detected'
  return (toolchain.version ?? 'Go ready').replace(/^go version\s+/, '')
}

/** Toolbar unica di Code Studio: menu, progetto, branch, ricerca e gruppo Run su una sola riga. */
export function CodeStudioToolbar(props: CodeStudioToolbarProps) {
  const { sessions, activeSession, mainMenu, extra, trailing, activeExecution, toolchain, loading, runConfigurations, activeConfigId } = props
  const [menu, setMenu] = useState<OpenMenu | null>(null)
  const [workspacesOpen, setWorkspacesOpen] = useState(false)
  const canSwitchWorkspaces = !!trailing && !codeStudioWindowContext().pinnedSessionId
  const detected = useDetectedRunItems(activeSession.id, (menu?.kind === 'config' || menu?.kind === 'more') && runConfigurations.length === 0)
  const detachedStudios = usePanelWindowsStore((state) => state.detached)
  const startPanelWindows = usePanelWindowsStore((state) => state.start)
  useEffect(() => { startPanelWindows() }, [startPanelWindows])
  // The desktop toolchain settings and the debuggers other than Delve do not reach a Remote SSH server, trusted or not.
  const notices = useLiveGit(s => s.notices)
  const projectActivity = (session: typeof activeSession) => {
    if (isRemoteSessionId(session.id)) return ''
    const hit = notices.find(item => applies(item, session.project.rootPath))
    return hit ? '● ' + (hit.actor ? '@' + hit.actor : 'Author ' + hit.Author) + ' · ' : ''
  }
  const remote = isRemoteSessionId(activeSession.id)
  const authorized = activeSession.project.authorization === 'tooling-permitted'
  const untrustedReason = 'Trust the project first'
  const localToolsReason = remote ? 'Click the SSH indicator in the status bar to manage the tools of the server' : untrustedReason
  const running = activeExecution?.status === 'running'
  const executions = useCodeStudioStore(state => state.executions)
  const liveSessions = useDevSessionStore(state => state.sessions)
  const runningRuns = useMemo(() => executions.filter(execution => execution.sessionId === activeSession.id && execution.status === 'running'), [executions, activeSession.id])
  // Service name and port come from the live session linked to the run; a plain program shows its command.
  const runLabel = (execution: GoIDEExecution) => {
    const live = Object.values(liveSessions).find(session => session.resourceId === execution.id && !session.endedAt)
    return { name: live?.service ?? execution.command, port: live?.port ? `:${live.port}` : undefined }
  }
  const failed = activeExecution?.status === 'failed'
  const profile = useMemo(() => projectProfile(activeSession.project, IDE_LANGUAGE_NAMES), [activeSession.project])
  // Il toolchain Go serve solo ai progetti con unità Go: un'app Node si avvia con Node, non con `go`.
  const activeConfig = runConfigurations.find((config) => config.id === activeConfigId) ?? null
  const activeLanguage = props.activeLanguage
  const showGoTools = profile.hasGo && (!activeLanguage || activeLanguage === 'go' || !(activeLanguage in IDE_LANGUAGE_NAMES))
  const requiresGoTools = needsGoToolchain(activeConfig, profile.hasGo)
  const toolsReady = !!(authorized && (!requiresGoTools || toolchain?.available))
  const capabilities = useCodeStudioStore(state => state.capabilities)
  const remoteStatuses = useRemoteSSHStore(state => state.statuses)
  const language = activeConfig?.language || (activeConfig ? unitOfConfiguration(activeConfig, activeSession.project)?.language : null) || activeSession.project.units?.[0]?.language
  const provider = capabilities?.languages?.find(item => item.id === language)
  const debugReason = remote && !ideLanguage(language ?? '')?.remoteDebug ? REMOTE_NO_DEBUGGER : !toolsReady ? 'Trust the project and configure its toolchain first' : !provider?.capabilities.debug ? 'This provider does not offer debugging' : activeConfig && !ideLanguage(language ?? '')?.canDebugRun?.(activeConfig) ? 'Debug is not available for this configuration type' : ''
  const testReason = !authorized ? untrustedReason : !configurationTestTarget(activeSession.project, activeConfig) ? 'No structured test target for this configuration' : ''

  const openMenu = (kind: ToolbarMenu, target: HTMLElement) => {
    if (menu?.kind === kind) return setMenu(null)
    const rect = target.getBoundingClientRect()
    setMenu({ kind, x: rect.left, y: rect.bottom + 4 })
  }

  // Sempre visibile: vuota resta una voce disabilitata, non sparisce.
  const recentItems = (): ContextMenuItem[] => {
    const recent = (props.recentProjects ?? []).slice(0, MAX_RECENT_IN_MENU)
    if (recent.length === 0) return [{ id: 'recent-empty', label: 'Recent Projects', icon: History, disabled: true, disabledReason: 'No other recent projects yet', separatorBefore: true }]
    return recent.map((project, index) => ({
      id: `${RECENT_PREFIX}${project.rootPath}`,
      label: `${project.name} · ${project.rootPath}`,
      icon: History,
      disabled: !project.available,
      disabledReason: 'Folder no longer available',
      separatorBefore: index === 0,
    }))
  }

  const menuItems = (kind: ToolbarMenu): ContextMenuItem[] => {
    if (kind === 'project') return [
      ...sessions.map((session) => ({ id: `${SESSION_PREFIX}${session.id}`, label: projectActivity(session) + sessionMenuLabel(session, sessions, remoteStatuses[connectionOfSession(session.id) ?? '']?.label), icon: FolderGit2, checked: session.id === activeSession.id || undefined, disabled: session.id === activeSession.id })),
      ...recentItems(),
      ...(canSwitchWorkspaces ? [{ id: 'workspaces', label: 'Code Studio workspaces…', icon: Layers, separatorBefore: true }] : []),
      { id: 'open', label: 'Open Project…', shortcut: 'Ctrl+O', icon: FolderOpen, separatorBefore: true },
      { id: 'new', label: 'New Project…', icon: FolderPlus },
      { id: 'project-window', label: 'Open Project in New Window', icon: Maximize2 },
      { id: 'clone', label: 'Clone Repository…', icon: GitBranch },
      { id: 'close', label: `Close “${activeSession.project.name}”`, icon: FolderX, separatorBefore: true },
    ]
    if (kind === 'studios') {
      const item = (rail: RailItem, label: string, icon?: typeof Send): ContextMenuItem => ({
        id: `${STUDIO_PREFIX}${rail}`, label: detachedStudios.includes(rail) ? `${label} · show window` : label,
        icon, iconClassName: detachedStudios.includes(rail) ? 'text-accent' : undefined,
        checked: detachedStudios.includes(rail) || undefined,
      })
      const shortcuts = new Set(STUDIOS.map(studio => studio.rail))
      const more = RAIL_CATEGORIES.flatMap(category => {
        const rails = [...new Set([...(category.directItem ? [category.directItem] : []), ...category.groups.flatMap(group => group.items.map(entry => entry.id))])]
          .filter(rail => canDetachPanel(rail) && !shortcuts.has(rail))
        return rails.length ? [{ id: `tools-group:${category.key}`, label: category.label, submenu: rails.map(rail => item(rail, getFeatureLabel(rail))) }] : []
      })
      return [...STUDIOS.map(studio => item(studio.rail, studio.label, studio.icon)), ...(more.length ? [{ id: 'more-adomnia-tools', label: 'More adOmnia tools', icon: LayoutGrid, separatorBefore: true, submenu: more }] : [])]
    }
    if (kind === 'running') return [
      ...runningRuns.map((execution) => {
        const { name, port } = runLabel(execution)
        return {
          id: `${RUN_FOCUS_PREFIX}${execution.id}`, label: name, shortcut: port, icon: Play, iconClassName: 'text-success',
          checked: execution.id === activeExecution?.id || undefined,
          submenu: [
            { id: `${RUN_FOCUS_PREFIX}${execution.id}`, label: 'Show console', icon: Terminal },
            { id: `${RUN_STOP_PREFIX}${execution.id}`, label: 'Stop', icon: Square, danger: true },
          ],
        }
      }),
      ...(runningRuns.length > 1 ? [{ id: 'run-stop-all', label: `Stop all (${runningRuns.length})`, icon: Square, danger: true, separatorBefore: true }] : []),
    ]
    if (kind === 'config') return [
      // Monorepo: le configurazioni sono raggruppate per unità ("orders · Go") e l'unità è scritta a destra della voce.
      ...groupConfigurationsByUnit(runConfigurations, activeSession.project, IDE_LANGUAGE_NAMES).flatMap((group, groupIndex) => group.items.map((config, index) => ({
        id: `${CONFIG_PREFIX}${config.id}`, label: config.name, icon: Play, iconClassName: 'text-success',
        iconElement: group.language ? <LanguageBrandIcon id={group.language} /> : undefined,
        checked: config.id === activeConfigId || undefined,
        shortcut: group.label || undefined, separatorBefore: index === 0 && groupIndex > 0 && group.label !== '' || undefined,
      }))),
      ...(profile.hasGo ? [{ id: `${CONFIG_PREFIX}`, label: 'Project root · go run . (no configuration)', icon: Terminal, checked: !activeConfigId || undefined, separatorBefore: runConfigurations.length > 0 }] : []),
      ...detected.suggestions.map((item, index) => ({ id: `${DETECTED_PREFIX}${item.id}`, label: `Add ${item.title}`, icon: Plus, iconClassName: 'text-accent', separatorBefore: index === 0 })),
      { id: 'configure', label: 'Edit Configurations…', icon: Settings2, separatorBefore: true },
    ]
    return [
      { id: 'active-configuration', label: `Configuration: ${activeConfig?.name ?? (profile.hasGo ? 'go run .' : 'Choose…')}`, icon: Terminal, submenu: menuItems('config') },
      { id: 'debug', label: 'Debug', icon: Bug, disabled: !!debugReason || loading, disabledReason: debugReason || 'An operation is in progress', separatorBefore: true },
      { id: 'build', label: 'Build', icon: Hammer, disabled: !toolsReady || loading, disabledReason: !authorized ? untrustedReason : loading ? 'An operation is in progress' : 'Configure the toolchain first' },
      { id: 'test', label: 'Test project unit', icon: Check, disabled: !!testReason || loading, disabledReason: testReason || 'An operation is in progress' },
      { id: 'studios', label: 'Open studio in a window', icon: LayoutGrid, submenu: menuItems('studios'), separatorBefore: true },
      ...(showGoTools ? [{ id: 'go-tools', label: 'Go tools', icon: Settings2, submenu: [
        { id: 'detect', label: `Detect Go Toolchain · ${goVersion(toolchain)}`, icon: RefreshCw, disabled: remote || !authorized, disabledReason: localToolsReason },
        { id: 'toolchain', label: 'Go Binary and Environment…', icon: Settings2, disabled: remote || !authorized, disabledReason: localToolsReason },
        { id: 'dependencies', label: 'Module Dependencies…', icon: PackageSearch, disabled: remote, disabledReason: REMOTE_UNAVAILABLE },
        { id: 'tidy', label: 'go mod tidy…', icon: PackageCheck, disabled: !toolsReady || running, disabledReason: running ? 'A process is running' : 'Go tools are not ready' },
      ] }] : []),
      { id: 'close', label: 'Close Project', icon: FolderX, separatorBefore: true, disabled: loading, disabledReason: 'An operation is in progress' },
    ]
  }

  const select = (id: string) => {
    setMenu(null)
    if (id.startsWith(SESSION_PREFIX)) return props.onSelect(id.slice(SESSION_PREFIX.length))
    if (id.startsWith(RECENT_PREFIX)) return props.onOpenRecent?.(id.slice(RECENT_PREFIX.length))
    if (id.startsWith(STUDIO_PREFIX)) {
      const studio = FEATURE_REGISTRY.find(item => `${STUDIO_PREFIX}${item.id}` === id)
      return studio && canDetachPanel(studio.id) ? openRailItemInWindow(studio.id, getFeatureLabel(studio.id)) : undefined
    }
    if (id.startsWith(DETECTED_PREFIX)) return void detected.add(id.slice(DETECTED_PREFIX.length))
    if (id.startsWith(CONFIG_PREFIX)) return props.onSelectConfiguration(id.slice(CONFIG_PREFIX.length) || null)
    if (id.startsWith(RUN_FOCUS_PREFIX)) {
      const runId = id.slice(RUN_FOCUS_PREFIX.length)
      return useCodeStudioStore.setState(state => ({ activeRunBySession: { ...state.activeRunBySession, [activeSession.id]: runId } }))
    }
    if (id.startsWith(RUN_STOP_PREFIX)) return void useCodeStudioStore.getState().stopRun(id.slice(RUN_STOP_PREFIX.length))
    if (id === 'run-stop-all') return void Promise.all(runningRuns.map(execution => useCodeStudioStore.getState().stopRun(execution.id)))
    switch (id) {
      case 'workspaces': return setWorkspacesOpen(true)
      case 'build': return props.onBuild()
      case 'debug': return props.onDebug()
      case 'test': return props.onTest()
      case 'open': return props.onOpenProject()
      case 'new': return props.onCreateProject()
      case 'project-window': return void useCodeStudioWindowsStore.getState().moveToNewWindow(activeSession.id)
      case 'clone': return props.onClone()
      case 'close': return props.onClose()
      case 'configure': return props.onConfigure()
      case 'detect': return props.onDetectToolchain()
      case 'toolchain': return props.onToolchainSettings()
      case 'dependencies': return props.onDependencies()
      case 'tidy': return props.onTidy()
    }
  }

  const titlebar = useCodeStudioTitlebar()
  return (
    <div role="toolbar" aria-label="Code Studio toolbar" {...titlebar.props} className={`code-studio-toolbar flex h-11 shrink-0 items-center gap-1.5 pl-2 ${titlebar.active ? 'code-studio-titlebar' : 'pr-2'}`}>
      <div className="code-studio-header-start">
      <RailToggle />
      {mainMenu}
      {([{ key: 'projectOpen', label: 'Toggle project pane', icon: PanelLeft }, { key: 'bottomOpen', label: 'Toggle bottom pane', icon: PanelBottom }, { key: 'structureOpen', label: 'Toggle structure pane', icon: PanelRight }] as const).map(({ key, label, icon: Icon }) => (
        <button key={key} type="button" aria-label={label} title={label} className="code-studio-icon-button h-8 w-8" onClick={() => { if (key === 'bottomOpen') return useCodeStudioLspStore.getState().toggleBottomPane(); const state = useCodeStudioStore.getState(); state.updateLayout({ [key]: !state.layout[key] }) }}><Icon size={16} /></button>
      ))}
      </div>
      <div className="code-studio-header-center">
      <span className="mx-1 h-5 w-px shrink-0 bg-border-1" aria-hidden="true" />
      <button type="button" aria-haspopup="menu" aria-expanded={menu?.kind === 'project'} disabled={loading} onClick={(event) => openMenu('project', event.currentTarget)} title={activeSession.project.rootPath} className={`code-studio-widget max-w-60 pl-1.5 ${menu?.kind === 'project' ? 'is-active' : ''}`}>
        <span aria-hidden="true" className="code-studio-project-tile"><CodeStudioFolderIcon open size={16} /></span>
        <span className="truncate text-[13.5px] font-semibold tracking-[-0.01em] text-text-1">{activeSession.project.name}</span>
        <ChevronDown size={12} className="shrink-0 text-text-4" />
      </button>
      {extra}
      </div>
      <div className="code-studio-header-end">
      <div className="code-studio-header-search">
        <button type="button" aria-label="Search Everywhere" onClick={props.onSearchEverywhere} title="Search Everywhere · Ctrl/Cmd+K" className="code-studio-search-control">
          <Search size={15} className="shrink-0" />
          <span className="flex-1 truncate text-left text-[13px]">Search files, symbols, actions…</span>
          <span className="flex shrink-0 items-center gap-1"><kbd className="code-studio-key">Ctrl</kbd><kbd className="code-studio-key">K</kbd></span>
        </button>
      </div>

      <div className={`code-studio-run-group ${running ? 'is-running' : loading ? 'is-starting' : failed ? 'is-failed' : ''}`} role="group" aria-label="Run" data-a11y-click-exempt
        // Tasto destro sul Run (anche disabilitato: il bottone non riceve eventi, il gruppo sì) = scegli, aggiungi o modifica la configurazione.
        onContextMenu={(event) => { event.preventDefault(); setMenu({ kind: 'config', x: event.clientX, y: event.clientY }) }}>
        <span className="mx-0.5 h-4 w-px bg-border-1" aria-hidden="true" />
        <button type="button" className="code-studio-widget flex min-w-0 max-w-[clamp(90px,14vw,220px)] items-center gap-1 px-2 text-xs"
          aria-haspopup="menu" aria-expanded={menu?.kind === 'config'} aria-label={`Run configuration: ${activeConfig?.name ?? 'Automatic'}`}
          title={activeConfig?.name ?? 'Select a run configuration'} onClick={event => openMenu('config', event.currentTarget)}>
          <span className="truncate">{activeConfig?.name ?? (profile.hasGo ? 'go run .' : 'Select configuration')}</span><ChevronDown size={13} className="shrink-0" />
        </button>
        <button type="button" onClick={props.onRun} disabled={!toolsReady || loading || running || (!!activeConfig && templateFor(activeConfig).run === false)} aria-label="Run" title={(!!activeConfig && templateFor(activeConfig).run === false) ? 'Attach configurations use Debug' : `Run ${activeConfig?.name ?? 'project'} · Ctrl/Cmd+F5`} className="code-studio-icon-button code-studio-run-action h-[28px] px-2">
          {loading ? <Loader2 size={15} className="animate-spin" /> : running ? <span className="h-2 w-2 rounded-full bg-success" aria-hidden="true" /> : failed ? <AlertCircle size={15} /> : <Play size={15} fill="currentColor" />}
          <span className="code-studio-run-label">{loading ? 'Starting' : running ? 'Running' : failed ? 'Retry' : 'Run'}</span>
        </button>
        {runningRuns.length > 0 && <button type="button" aria-haspopup="menu" aria-expanded={menu?.kind === 'running'} onClick={(event) => openMenu('running', event.currentTarget)} title="Running services" className={`code-studio-widget code-studio-running-count h-[28px] gap-1 px-1.5 text-success ${menu?.kind === 'running' ? 'is-active' : ''}`}>
          <span className="font-mono text-[12px] tabular-nums">{runningRuns.length}</span><ChevronDown size={12} />
        </button>}
        <span role="status" aria-live="polite" className="sr-only">{activeExecution ? `${activeExecution.kind}: ${activeExecution.status}` : 'Ready to run'}</span>
        {running && <button type="button" onClick={props.onStop} aria-label="Stop" title="Stop process tree · Shift+F5" className="code-studio-icon-button h-[28px] w-[32px] bg-danger/15 text-danger"><Square size={12} fill="currentColor" /></button>}
      </div>
      <span className="mx-1 h-5 w-px shrink-0 bg-border-1" aria-hidden="true" />
      <button type="button" aria-label="More actions" aria-haspopup="menu" aria-expanded={menu?.kind === 'more'} onClick={(event) => openMenu('more', event.currentTarget)} title={`Run configuration: ${activeConfig?.name ?? (profile.hasGo ? 'go run .' : 'Choose a configuration')} · Build, debug and tools`} className={`code-studio-icon-button h-8 w-8 ${menu?.kind === 'more' ? 'is-active' : ''}`}><Settings2 size={16} /></button>
      <span className="mx-1 h-5 w-px shrink-0 bg-border-1" aria-hidden="true" />
      <button type="button" aria-label="adOmnia tools" aria-haspopup="menu" aria-expanded={menu?.kind === 'studios'} onClick={event => openMenu('studios', event.currentTarget)} title="adOmnia tools · API, Database, Broker and more" className={`code-studio-icon-button h-8 w-8 ${menu?.kind === 'studios' ? 'is-active' : ''}`}><Layers size={16} /></button>
      {/* Nella barra della finestra la X è quella della finestra: Close Project resta nel menu File. */}
      <CodeStudioWindowControls />
      </div>
      {workspacesOpen && canSwitchWorkspaces && <CodeStudioModal open onClose={() => setWorkspacesOpen(false)} size="sm" title="Code Studio workspaces"><p className="mb-3 text-xs text-text-3">Switch, create or manage Code Studio workspaces.</p>{trailing}</CodeStudioModal>}
      {menu && <ContextMenu appearance="studio" x={menu.x} y={menu.y} items={menuItems(menu.kind)} onSelect={select} onClose={() => setMenu(null)} />}
    </div>
  )
}

/** Nasconde/mostra la rail di adOmnia a sinistra, per avere tutto lo spazio al codice. */
function RailToggle() {
  const hidden = useAppStore((state) => state.codeStudioRailHidden)
  const toggle = useAppStore((state) => state.toggleCodeStudioRail)
  const label = hidden ? 'Show adOmnia sidebar' : 'Hide adOmnia sidebar'
  const Icon = hidden ? PanelLeftOpen : PanelLeftClose
  return <button type="button" aria-label={label} aria-pressed={hidden} title={label} className="code-studio-icon-button h-8 w-8" onClick={toggle}><Icon size={16} /></button>
}
