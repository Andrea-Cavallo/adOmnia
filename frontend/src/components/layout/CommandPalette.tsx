import { useEffect, useMemo, useRef, useState } from 'react'
import type { ElementType, KeyboardEvent as ReactKeyboardEvent } from 'react'
import { ArrowRight, CornerDownLeft, Play, Search, Server, Settings2, SquarePlus } from 'lucide-react'
import { AiStudioIcon } from '@/components/ai/AiStudioIcon'
import type { Collection, RequestItem, TreeNode } from '@/lib/types'
import { COMMAND_PALETTE_PANELS, COMMAND_PALETTE_DEEP_LINKS, fuzzyScore } from '@/lib/commandPalette'
import { isFeatureVisible } from '@/lib/featureRegistry'
import { cn } from '@/lib/utils'
import { dispatchToPanel } from '@/lib/entities/dispatch'
import { useAppStore } from '@/stores/app'
import { useCollectionsStore } from '@/stores/collections'
import { useEnvironmentsStore } from '@/stores/environments'
import { useTabsStore } from '@/stores/tabs'
import { useSettingsStore } from '@/stores/settings'
import { useNavigationTranslation, useUiTranslation } from '@/lib/uiI18n'
import { Braces, Database, FileCode, Package, Radio, Route, Table, Variable } from 'lucide-react'
import type { EntityKind, EntityRef } from '@/lib/entities/types'
import { actionsFor, openEntity } from '@/lib/entities/router'
import { entityPaletteItems, symbolPaletteItems, type EntityPaletteItem } from '@/lib/entities/paletteItems'
import { requestWorkspaceSymbols, type GoIDEWorkspaceSymbol } from '@/lib/code-studio-lsp-api'
import { useDevContextStore } from '@/stores/devcontext'
import { useDevSessionStore, useLiveCore } from '@/stores/devSession'
import { devSessionCommands } from '@/lib/devsession/paletteCommands'
import { useCodeStudioStore } from '@/stores/codeStudio'
import { Puzzle } from 'lucide-react'
import { ExecuteAction } from '../../../bindings/github.com/Andrea-Cavallo/adOmnia/pluginmanager'
import { getPluginContributions } from '@/lib/pluginAssets'
import { usePluginsStore } from '@/stores/plugins'
import type { Contribution } from '../../../bindings/github.com/Andrea-Cavallo/adOmnia/internal/plugins/models'

interface CommandPaletteProps {
  open: boolean
  onClose: () => void
}

interface PaletteCommand {
  id: string
  title: string
  subtitle?: string
  group: string
  keywords: string
  icon: ElementType
  ref?: EntityRef
  run: () => void
}

const NO_SYMBOLS: GoIDEWorkspaceSymbol[] = []

const KIND_ICONS: Record<EntityKind, ElementType> = {
  module: Package, route: Route, service: Server, datasource: Database, envvar: Variable,
  contract: FileCode, table: Table, topic: Radio, grpc: Server, websocket: Radio, symbol: Braces, artifact: FileCode,
}

function collectionRequests(collection: Collection): RequestItem[] {
  const requests: RequestItem[] = []
  const walk = (nodes: TreeNode[]) => {
    for (const node of nodes) {
      if (node.type === 'folder') walk(node.children)
      else requests.push(node)
    }
  }
  walk(collection.children)
  return requests
}

export function CommandPalette({ open, onClose }: CommandPaletteProps) {
  const tr = useUiTranslation()
  const nav = useNavigationTranslation()
  const [query, setQuery] = useState('')
  const [selectedIndex, setSelectedIndex] = useState(0)
  const [pluginCommands, setPluginCommands] = useState<Contribution[]>([])
  const inputRef = useRef<HTMLInputElement>(null)
  const collections = useCollectionsStore((s) => s.collections)
  const activeWorkspaceId = useCollectionsStore((s) => s.activeWorkspaceId)
  const environments = useEnvironmentsStore((s) => s.environments)
  const activeEnvId = useEnvironmentsStore((s) => s.activeEnvId)
  const setActiveEnv = useEnvironmentsStore((s) => s.setActiveEnv)
  const tabs = useTabsStore((s) => s.tabs)
  const openTab = useTabsStore((s) => s.openTab)
  const newTab = useTabsStore((s) => s.newTab)
  const openToolTab = useTabsStore((s) => s.openToolTab)
  const setActiveRail = useAppStore((s) => s.setActiveRail)
  const featureFlags = useSettingsStore((s) => s.settings.features)
  const goSessionId = useCodeStudioStore((s) => s.activeSessionId)
  const snapshot = useDevContextStore((s) => (goSessionId ? s.snapshots[goSessionId] : undefined))
  const [symbolResult, setSymbolResult] = useState<{ sessionId: string; items: GoIDEWorkspaceSymbol[] } | null>(null)
  const [actionRef, setActionRef] = useState<EntityRef | null>(null)

  // Each time the palette opens it starts from a clean slate (adjusted during render, not in an effect).
  const [wasOpen, setWasOpen] = useState(open)
  if (open !== wasOpen) {
    setWasOpen(open)
    if (open) {
      setQuery('')
      setSelectedIndex(0)
      setActionRef(null)
    }
  }

  useEffect(() => {
    if (open && goSessionId) void useDevContextStore.getState().ensure(goSessionId)
  }, [open, goSessionId])

  const symbolsActive = open && !!goSessionId && query.trim().length >= 2
  const symbols = symbolsActive && symbolResult?.sessionId === goSessionId ? symbolResult.items : NO_SYMBOLS
  useEffect(() => {
    if (!open || !goSessionId || query.trim().length < 2) return
    let request: ReturnType<typeof requestWorkspaceSymbols> | undefined
    const timer = window.setTimeout(() => {
      request = requestWorkspaceSymbols(goSessionId, query.trim())
      request.then(
        (items) => setSymbolResult({ sessionId: goSessionId, items }),
        () => setSymbolResult({ sessionId: goSessionId, items: [] }), // language server off → no symbols, no error
      )
    }, 150)
    return () => { window.clearTimeout(timer); void request?.cancel() }
  }, [goSessionId, open, query])
  const contextError = useDevContextStore((s) => (goSessionId ? s.errors[goSessionId] : undefined))

  useEffect(() => {
    if (!open) return
    window.requestAnimationFrame(() => inputRef.current?.focus())
  }, [open])

  useLiveCore()
  const devSession = useDevSessionStore((state) => state)

  // Commands contributed by enabled plugins (contributes.commands) join the palette.
  useEffect(() => {
    let cancelled = false
    const load = () => {
      void getPluginContributions().then(all => {
        if (!cancelled) setPluginCommands(all.filter(c => c.kind === 'command' && c.action))
      })
    }
    load()
    const unsubscribe = usePluginsStore.subscribe((state, previous) => {
      if (state.plugins !== previous.plugins) load()
    })
    return () => {
      cancelled = true
      unsubscribe()
    }
  }, [])

  const commands = useMemo<PaletteCommand[]>(() => {
    const actions: PaletteCommand[] = [
      {
        id: 'action:new-request', title: tr('New Request'), subtitle: tr('Open a blank HTTP request'),
        group: tr('Actions'), keywords: 'create http tab new request nuova richiesta', icon: SquarePlus,
        run: () => { setActiveRail('collections'); newTab() },
      },
      {
        id: 'action:start-mock', title: tr('Start Mock Server'), subtitle: tr('Run the configured local mock'),
        group: tr('Actions'), keywords: 'run serve simulate endpoint mock avvia esegui', icon: Server,
        run: () => dispatchToPanel('mock', 'adomnia:start-mock'),
      },
      {
        id: 'action:start-proxy', title: tr('Start Proxy Interceptor'), subtitle: tr('Capture local HTTP traffic'),
        group: tr('Actions'), keywords: 'run capture intercept traffic proxy avvia acquisisci', icon: Play,
        run: () => dispatchToPanel('proxy', 'adomnia:start-proxy'),
      },
      {
        id: 'action:settings', title: tr('Open Settings'), subtitle: tr('Configure adOmnia'),
        group: tr('Actions'), keywords: 'preferences appearance configuration impostazioni configura', icon: Settings2,
        run: () => setActiveRail('settings'),
      },
      {
        id: 'action:ai-studio', title: tr('Open AI Studio'), subtitle: tr('Saved AI requests, agent chat and AI stress tests'),
        group: tr('Actions'), keywords: 'ai requests agent chat stress test llm openai anthropic intelligenza artificiale',
        icon: AiStudioIcon,
        run: () => { setActiveRail('collections'); openToolTab('ai'); onClose() },
      },
    ]
    const panels = COMMAND_PALETTE_PANELS
      .filter((panel) => isFeatureVisible(panel.id, featureFlags))
      .map<PaletteCommand>((panel) => ({
      id: `panel:${panel.id}`, title: nav(panel.title), subtitle: nav(panel.group),
      group: tr('Panels'), keywords: `${panel.keywords} ${panel.group} ${nav(panel.title)} ${nav(panel.group)}`, icon: ArrowRight,
      run: () => setActiveRail(panel.id),
    }))
    const deepLinks = COMMAND_PALETTE_DEEP_LINKS.map<PaletteCommand>((link) => ({
      id: `deep:${link.rail}:${JSON.stringify(link.detail)}`, title: nav(link.title), subtitle: nav(link.group),
      group: tr('Panels'), keywords: `${link.keywords} ${link.group} ${nav(link.title)} ${nav(link.group)}`, icon: ArrowRight,
      run: () => dispatchToPanel(link.rail, link.event, link.detail),
    }))
    const recentRequests = tabs.filter((tab) => (tab.workspaceId ?? activeWorkspaceId) === activeWorkspaceId).reverse().map<PaletteCommand>((tab) => ({
      id: `recent:${tab.id}`, title: tab.request.name || tab.request.url || tr('Untitled Request'),
      subtitle: `${tab.request.method} ${tab.request.url || tr('No URL')}`, group: tr('Recent Requests'),
      keywords: `${tab.request.method} ${tab.request.url} ${tab.request.name}`, icon: ArrowRight,
      run: () => { setActiveRail('collections'); openTab(tab.request, tab.collectionId) },
    }))
    const collectionEntries = collections.flatMap<PaletteCommand>((collection) => {
      const collectionCommand: PaletteCommand = {
        id: `collection:${collection.id}`, title: collection.name, subtitle: tr('Collection'),
        group: tr('Collections'), keywords: `collection folder raccolta cartella ${collection.name}`, icon: ArrowRight,
        run: () => setActiveRail('collections'),
      }
      const requests = collectionRequests(collection).map<PaletteCommand>((request) => ({
        id: `request:${collection.id}:${request.id}`, title: request.name,
        subtitle: `${request.method} ${request.url || collection.name}`, group: tr('Collections'),
        keywords: `${collection.name} ${request.method} ${request.url} ${request.name}`, icon: ArrowRight,
        run: () => { setActiveRail('collections'); openTab(request, collection.id) },
      }))
      return [collectionCommand, ...requests]
    })
    const environmentEntries = environments.map<PaletteCommand>((environment) => ({
      id: `environment:${environment.id}`, title: environment.name,
      subtitle: environment.id === activeEnvId ? tr('Active environment') : tr('Switch environment'),
      group: tr('Environments'), keywords: `environment variables switch ambiente variabili cambia ${environment.name}`, icon: ArrowRight,
      run: () => setActiveEnv(environment.id),
    }))
    const toCommand = (group: string) => (item: EntityPaletteItem): PaletteCommand => ({
      id: item.id, title: item.title, subtitle: item.subtitle, group, keywords: item.keywords,
      icon: KIND_ICONS[item.ref.kind], ref: item.ref, run: () => void openEntity(item.ref),
    })
    const projectEntries = snapshot ? entityPaletteItems(snapshot).map(toCommand(tr('Project'))) : []
    const symbolEntries = goSessionId ? symbolPaletteItems(symbols, goSessionId).map(toCommand(tr('Symbols'))) : []
    const liveEntries = devSessionCommands(devSession).map<PaletteCommand>((command) => ({ ...command, group: 'Live session', icon: ArrowRight }))
    const pluginEntries: PaletteCommand[] = pluginCommands.map((c) => ({
      id: `plugin:${c.pluginId}:${c.id}`,
      title: c.title,
      subtitle: c.pluginName,
      group: 'Plugins',
      keywords: `${c.title} ${c.pluginName} plugin`,
      icon: Puzzle,
      run: () => {
        void ExecuteAction(c.pluginId, c.action ?? '', {})
          .then((result) => { if (!result.success) console.error(`[plugin-command] ${c.pluginId}/${c.id}:`, result.error) })
          .catch((error) => console.error(`[plugin-command] ${c.pluginId}/${c.id}:`, error))
      },
    }))
    return [...liveEntries, ...actions, ...deepLinks, ...panels, ...recentRequests, ...collectionEntries, ...environmentEntries, ...projectEntries, ...symbolEntries, ...pluginEntries]
  }, [devSession, activeEnvId, activeWorkspaceId, collections, environments, featureFlags, goSessionId, nav, newTab, openTab, pluginCommands, setActiveEnv, setActiveRail, snapshot, symbols, tabs, tr])

  const results = useMemo(() => {
    if (actionRef) {
      return actionsFor(actionRef).map<PaletteCommand>((opener) => ({
        id: `intent:${opener.intent}`, title: opener.title, subtitle: actionRef.label, group: tr('Actions'),
        keywords: opener.intent, icon: ArrowRight, run: () => void openEntity(actionRef, opener.intent),
      }))
    }
    return commands
      .map((command) => ({ command, score: fuzzyScore(query, `${command.title} ${command.subtitle ?? ''} ${command.keywords}`) }))
      .filter((entry): entry is { command: PaletteCommand; score: number } => entry.score !== null)
      .sort((a, b) => query.trim() ? b.score - a.score : 0)
      .slice(0, 18)
      .map((entry) => entry.command)
  }, [actionRef, commands, query, tr])

  if (!open) return null

  const execute = (command: PaletteCommand | undefined) => {
    if (!command) return
    onClose()
    command.run()
  }
  const handleKeyDown = (event: ReactKeyboardEvent<HTMLInputElement>) => {
    if (event.key === 'Escape') {
      event.preventDefault()
      if (actionRef) setActionRef(null)
      else onClose()
    } else if (event.key === 'ArrowDown') {
      event.preventDefault()
      setSelectedIndex((index) => Math.min(index + 1, Math.max(results.length - 1, 0)))
    } else if (event.key === 'ArrowUp') {
      event.preventDefault()
      setSelectedIndex((index) => Math.max(index - 1, 0))
    } else if (event.key === 'Tab') {
      event.preventDefault()
      const ref = results[selectedIndex]?.ref
      if (actionRef || event.shiftKey) setActionRef(null)
      else if (ref) { setActionRef(ref); setSelectedIndex(0) }
    } else if (event.key === 'Enter') {
      event.preventDefault()
      execute(results[selectedIndex])
    }
  }

  return (
    <div className="fixed inset-0 z-[300] flex items-start justify-center bg-black/[0.62] pt-[12vh] palette-backdrop-enter" role="presentation" onMouseDown={onClose}>
      <section
        role="dialog"
        aria-label={tr('Command palette')}
        data-testid="command-palette"
        className="glass-panel palette-surface-enter flex max-h-[70vh] w-[min(720px,calc(100vw-32px))] flex-col overflow-hidden rounded-lg border border-border-2 shadow-2xl shadow-black/50 ring-1 ring-white/5"
        onMouseDown={(event) => event.stopPropagation()}
      >
        <label className="flex h-14 items-center gap-3 border-b border-border-1 bg-surface-2/60 px-4">
          <span className="grid h-7 w-7 place-items-center rounded-md border border-border-2 bg-surface-1">
            <Search size={15} className="shrink-0 text-accent" />
          </span>
          <input
            ref={inputRef}
            value={query}
            onChange={(event) => { setQuery(event.target.value); setSelectedIndex(0) }}
            onKeyDown={handleKeyDown}
            placeholder={tr('Search panels, requests, routes, tables, topics, symbols...')}
            className="h-full flex-1 border-0 bg-transparent text-sm text-text-1 shadow-none outline-none placeholder:text-text-4 focus:shadow-none"
          />
          <kbd className="rounded border border-border-2 bg-surface-1 px-2 py-1 text-[10px] text-text-3">ESC</kbd>
        </label>
        <div className="flex-1 overflow-y-auto bg-surface-1 p-2">
          {results.length === 0 && (
            <div className="px-4 py-9 text-center text-xs text-text-3">{tr('No commands match')} <span className="text-text-2">"{query}"</span>.</div>
          )}
          {results.map((command, index) => {
            const Icon = command.icon
            return (
              <button
                key={command.id}
                type="button"
                onMouseMove={() => { if (selectedIndex !== index) setSelectedIndex(index) }}
                onClick={() => execute(command)}
                className={cn(
                  'group flex w-full items-center gap-3 rounded-md border px-3 py-2 text-left',
                  selectedIndex === index
                    ? 'border-accent/35 bg-accent/12 text-text-1 shadow-[inset_3px_0_0_var(--color-accent)]'
                    : 'border-transparent text-text-2 hover:border-border-2 hover:bg-surface-2',
                )}
              >
                <span className={cn(
                  'grid h-7 w-7 shrink-0 place-items-center rounded-md border',
                  selectedIndex === index ? 'border-accent/35 bg-accent/12' : 'border-border-1 bg-surface-2 group-hover:border-border-2',
                )}>
                  <Icon size={14} className={selectedIndex === index ? 'text-accent' : 'text-text-4'} />
                </span>
                <span className="min-w-0 flex-1">
                  <span className="block truncate text-xs font-medium">{command.title}</span>
                  {command.subtitle && <span className="block truncate text-[10px] text-text-4">{command.subtitle}</span>}
                </span>
                <span className="rounded border border-border-1 bg-surface-2 px-2 py-0.5 text-[9px] uppercase tracking-wide text-text-4">{command.group}</span>
                <CornerDownLeft size={12} className={selectedIndex === index ? 'text-text-3 opacity-100' : 'text-text-4 opacity-0'} />
              </button>
            )
          })}
          {!actionRef && goSessionId && (snapshot?.warnings?.length || contextError) ? (
            <div className="px-3 pb-1 pt-2 text-[10px] text-text-4">
              {tr('Project context')}: {contextError ?? snapshot!.warnings[0]}
              {!contextError && snapshot!.warnings.length > 1 ? ` (+${snapshot!.warnings.length - 1})` : ''}
            </div>
          ) : null}
        </div>
        <footer className="flex items-center gap-4 border-t border-border-1 bg-surface-2/50 px-4 py-2 text-[10px] text-text-4">
          <span><kbd className="text-text-3">Up/Down</kbd> {tr('select')}</span>
          <span><kbd className="text-text-3">Enter</kbd> {tr('open')}</span>
          <span><kbd className="text-text-3">Tab</kbd> {tr('actions')}</span>
          <span className="ml-auto">Ctrl/Cmd + K or P</span>
        </footer>
      </section>
    </div>
  )
}
