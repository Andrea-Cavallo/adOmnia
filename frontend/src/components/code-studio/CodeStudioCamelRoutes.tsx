import { lazy, Suspense, useCallback, useEffect, useMemo, useRef, useState } from 'react'
import './codeStudioCamelRoutes.css'
import { GitBranch, Play, Send, Workflow, AlertTriangle, ArrowRight, BookOpen, List, Loader2, Network, Route as RouteIcon, Search, Shuffle } from 'lucide-react'
import { CodeStudioModal } from './CodeStudioModal'
import { runVisibleInstall } from './codeStudioVisibleInstall'
import { useCodeStudioStore } from '@/stores/codeStudio'
import { getCamelIndex, installCamelCatalog, listGoIDERunConfigurations, previewCamelCatalogInstall, saveGoIDERunConfiguration } from '@/lib/code-studio-api'
import * as GoIDEBindings from '../../../bindings/github.com/Andrea-Cavallo/adOmnia/goide'
import { camelDiagnosticCounts, camelRouteRelations, camelRuntimeSummary, filterCamelRoutes } from '@/lib/code-studio/camelRoutes'
import type { CamelIndex, CamelRoute } from '../../../bindings/github.com/Andrea-Cavallo/adOmnia/internal/languages/java/models'

let openRequest: ((sessionId: string, routeKey?: string) => void) | null = null

/** Salva la run configuration Camel JBang del progetto (la riusa se c'è già) e la avvia nella console Run. */
async function runWithJBang(sessionId: string): Promise<void> {
  const proposed = await GoIDEBindings.CamelJBangConfiguration(sessionId)
  const existing = (await listGoIDERunConfigurations(sessionId)).find((config) => config.name === proposed.name && config.kind === proposed.kind)
  const saved = existing ?? await saveGoIDERunConfiguration(sessionId, proposed)
  await useCodeStudioStore.getState().startConfiguredRun(saved.id, {})
}

/** Apre l'esploratore delle route Apache Camel del progetto, eventualmente su una route. */
export function openCamelRoutes(sessionId: string, routeKey?: string): void {
  openRequest?.(sessionId, routeKey)
}

const BRANCH_KINDS = new Set(['when', 'otherwise', 'doCatch', 'doFinally', 'onFallback'])
/** The diagram brings React Flow and ELK: loaded only when a route is shown as a diagram. */
const CamelFlowDiagram = lazy(() => import('./CamelFlowDiagram').then((module) => ({ default: module.CamelFlowDiagram })))
const CodeStudioCamelTopology = lazy(() => import('./CodeStudioCamelTopology').then((module) => ({ default: module.CodeStudioCamelTopology })))
const FLOW_VIEW_KEY = 'adomnia.codestudio.camelFlowView'

interface State {
  sessionId: string
  index: CamelIndex | null
  error: string
}

/**
 * Le route Camel lette dai sorgenti (Java, YAML, XML DSL) senza build né avvio: elenco a sinistra, flusso della
 * route a destra con rami, endpoint, chi la chiama e chi chiama. Ogni passo apre la sua riga nel sorgente.
 */
export function CodeStudioCamelRoutes() {
  const [state, setState] = useState<State | null>(null)
  const [query, setQuery] = useState('')
  const [selectedKey, setSelectedKey] = useState('')
  const [view, setView] = useState<'routes' | 'topology' | 'overview'>('routes')

  const load = useCallback((sessionId: string) => {
    getCamelIndex(sessionId).then(
      (index) => setState((current) => (current?.sessionId === sessionId ? { ...current, index } : current)),
      (error: unknown) => setState((current) => (current?.sessionId === sessionId ? { ...current, error: error instanceof Error ? error.message : String(error) } : current)),
    )
  }, [])

  useEffect(() => {
    openRequest = (sessionId, routeKey) => {
      setState({ sessionId, index: null, error: '' })
      setQuery('')
      setSelectedKey(routeKey ?? '')
      setView('routes')
      load(sessionId)
    }
    return () => { openRequest = null }
  }, [load])

  const index = state?.index ?? null
  const routes = useMemo(() => filterCamelRoutes(index?.routes ?? [], query), [index, query])
  const counts = useMemo(() => (index ? camelDiagnosticCounts(index) : new Map<string, number>()), [index])
  const selected = routes.find((route) => route.key === selectedKey) ?? routes[0] ?? null
  const relations = useMemo(() => (index && selected ? camelRouteRelations(index, selected.key) : null), [index, selected])
  const activeRow = useRef<HTMLButtonElement>(null)
  const navigate = (key: string) => {
    if (!routes.some((route) => route.key === key)) setQuery('')
    if (view === 'overview') setView('topology')
    setSelectedKey(key)
  }
  useEffect(() => {
    activeRow.current?.scrollIntoView({ block: 'nearest' })
  }, [selected?.key])
  const close = () => setState(null)
  const reveal = (file: string, line: number, column: number) => {
    void useCodeStudioStore.getState().openLocation(file, line || 1, column || 1)
    close()
  }
  const restCount = index?.rest?.length ?? 0
  const catalog = index?.catalog
  const downloadCatalog = () => {
    if (!state) return
    const { sessionId } = state
    void runVisibleInstall(sessionId, {
      preview: () => previewCamelCatalogInstall(sessionId),
      install: () => installCamelCatalog(sessionId),
      confirmLabel: 'Download catalog',
      initialFocus: 'confirm',
      done: `Camel ${catalog?.version ?? ''} catalog ready: endpoint URIs now have documentation, option completion and validation.`,
      onDone: () => {
        void import('./codeStudioCamel').then(({ invalidateCamelIndex }) => invalidateCamelIndex(sessionId))
        load(sessionId)
      },
    })
  }

  return (
    <CodeStudioModal
      open={!!state}
      onClose={close}
      title="Camel routes"
      subtitle={index?.detected ? `${camelRuntimeSummary(index)} · ${index.routes.length} routes · Source analysis` : undefined}
      icon={RouteIcon}
      size="full" className="camel-browser"
      tall
      divided
      flush
      actions={
        <>
        {index?.detected && (
          <div className="camel-tabs" role="tablist">
            {(['routes', 'topology', 'overview'] as const).map((item) => (
              <button key={item} type="button" role="tab" aria-selected={view === item} onClick={() => setView(item)} className={`px-2 py-0.5 capitalize ${view === item ? 'bg-surface-2 text-text-1' : 'text-text-3 hover:text-text-1'}`}>{item}</button>
            ))}
          </div>
        )}
        {catalog && !catalog.installed && (
          <button type="button" onClick={downloadCatalog} className="gs-badge flex cursor-pointer items-center gap-1" title={`Download the official Camel ${catalog.version} catalog from Maven Central: component documentation, URI option completion and validation, offline afterwards`}>
            <BookOpen size={11} />Catalog {catalog.version}
          </button>
        )}
        {index?.detected && state && index.modules.length === 0 && index.routes.length > 0 && (
          <button type="button" onClick={() => void runWithJBang(state.sessionId).then(close, (reason: unknown) => setState((current) => current && { ...current, error: reason instanceof Error ? reason.message : String(reason) }))} className="gs-badge cursor-pointer" title="Run these route files with Camel JBang (camel run …), with camel-debug so the route debugger can attach">
            Run with JBang
          </button>
        )}
        {index?.detected && state && (
          <button type="button" onClick={() => { const id = state.sessionId; setState(null); void import('./CodeStudioCamelDebug').then(({ openCamelDebug }) => openCamelDebug(id)) }} className="gs-badge cursor-pointer" title="Stop the running application on route nodes and inspect the Exchange">
            Debug routes
          </button>
        )}
        {catalog?.installed && <span className="gs-badge flex items-center gap-1 text-success" title={`${catalog.components ?? 0} components: URIs are validated against Camel ${catalog.version}`}><BookOpen size={11} />Catalog {catalog.version}</span>}
        <button
          type="button"
          onClick={() => state && void import('@/lib/devsession/workspaceFlow').then(({ openWorkspaceApi }) => openWorkspaceApi(state.sessionId)).then(close)}
          disabled={!state || restCount === 0}
          className="gs-badge cursor-pointer disabled:cursor-default"
          title="Create an API Workspace collection with one request per HTTP endpoint (Camel REST DSL included)"
        >
          Open API
        </button>
        </>
      }
    >
      <div className="camel-workspace">
        <aside>
          <div className="flex items-center gap-2 border-b border-border-1 px-3 py-2">
            <Search size={14} className="text-text-3" />
            <input data-autofocus value={query} onChange={(event) => setQuery(event.target.value)} placeholder="Route, endpoint, EIP, file" className="gs-input min-w-0 flex-1" />
            {state && !index && !state.error && <Loader2 size={13} className="animate-spin text-text-3" />}
          </div>
          <div className="gs-list min-h-0 flex-1 overflow-auto">
            {routes.map((route) => (
              <button key={route.key} type="button" ref={route.key === selected?.key ? activeRow : null} aria-current={route.key === selected?.key} title={route.from} onClick={() => navigate(route.key)} className={`gs-list-row w-full flex-col items-start gap-0.5 text-left ${route.key === selected?.key ? 'bg-surface-2' : ''}`}>
                <span className="flex w-full items-center gap-1.5">
                  <span className={`truncate text-[12px] font-medium ${route.generatedId ? 'text-text-3 italic' : 'text-text-1'}`}>{route.id}</span>
                  <span className="gs-badge ml-auto shrink-0 uppercase">{route.dsl}</span>
                  {(counts.get(route.key) ?? 0) > 0 && <span className="flex shrink-0 items-center gap-0.5 text-[10.5px] text-warning"><AlertTriangle size={11} />{counts.get(route.key)}</span>}
                </span>
                <span className="w-full truncate font-mono text-[12px] text-text-3">{route.from}</span>
                {index && index.modules.length > 1 && <span className="w-full truncate text-[11px] text-text-3">{route.module}</span>}
              </button>
            ))}
            {state?.error && <p className="px-3 py-3 text-[11px] text-danger">{state.error}</p>}
            {index && !index.detected && <p className="px-3 py-3 text-[11px] text-text-3">This project does not use Apache Camel: no Camel dependency or route was found.</p>}
            {index?.detected && routes.length === 0 && <p className="px-3 py-3 text-[11px] text-text-3">{query ? `No route matches "${query}".` : 'Camel is a dependency, but no route was found in the sources.'}</p>}
          </div>
          {restCount > 0 && (
            <div className="max-h-40 overflow-auto border-t border-border-1 py-1">
              <p className="px-3 py-1 text-[10.5px] font-medium uppercase tracking-wide text-text-4">REST DSL</p>
              {index?.rest.map((endpoint) => (
                <button key={`${endpoint.method} ${endpoint.path} ${endpoint.file}:${endpoint.line}`} type="button" onClick={() => (endpoint.route ? navigate(endpoint.route) : reveal(endpoint.file, endpoint.line, endpoint.column))} className="gs-list-row w-full text-left" title={endpoint.target ?? ''}>
                  <span className="gs-badge w-14 shrink-0 text-center">{endpoint.method}</span>
                  <span className="min-w-0 flex-1 truncate font-mono text-[11px] text-text-1">{endpoint.path}</span>
                </button>
              ))}
            </div>
          )}
        </aside>
        <section key={view === 'routes' ? `${selected?.key}:routes` : 'map'}>
          {selected && index && relations && (view !== 'routes'
            ? <Suspense fallback={<p className="flex items-center gap-2 p-4 text-[12px] text-text-3"><Loader2 size={14} className="animate-spin" />Loading map…</p>}>
                <CodeStudioCamelTopology overview={view === 'overview' ? routes : undefined} index={index} route={selected} onSelect={navigate} onOpen={() => setView('routes')} />
              </Suspense>
            : <CamelRouteFlow route={selected} relations={relations} onSelect={navigate} onReveal={reveal} />)}
        </section>
      </div>
    </CodeStudioModal>
  )
}

interface FlowProps {
  route: CamelRoute
  relations: ReturnType<typeof camelRouteRelations>
  onSelect: (key: string) => void
  onReveal: (file: string, line: number, column: number) => void
}

function CamelRouteFlow({ route, relations, onSelect, onReveal }: FlowProps) {
  const [mode, setMode] = useState<'diagram' | 'list'>(() => (localStorage.getItem(FLOW_VIEW_KEY) === 'list' ? 'list' : 'diagram'))
  const changeMode = (next: 'diagram' | 'list') => { localStorage.setItem(FLOW_VIEW_KEY, next); setMode(next) }
  return (
    <div className="camel-flow" data-view={mode}>
      <header className="camel-heading">
        <h3 className="text-[16px] font-semibold text-text-1">{route.id}</h3>
        {route.generatedId && <span className="text-[10.5px] text-text-4" title="No routeId() in the source: Camel generates one at startup">generated id</span>}
        <span>{route.steps.length} steps</span>
        {route.template && <span className="gs-badge">template</span>}
        <button type="button" onClick={() => onReveal(route.file, route.line, route.column)} title={route.file} className="ml-auto truncate font-mono text-[12px] text-text-3 hover:text-accent">{route.file.split(/[\\/]/).pop()}:{route.line}</button>
        <span className="camel-tabs" role="tablist" aria-label="Route view">
          <button type="button" role="tab" aria-selected={mode === 'diagram'} onClick={() => changeMode('diagram')} className="flex items-center gap-1.5"><Network size={13} />Diagram</button>
          <button type="button" role="tab" aria-selected={mode === 'list'} onClick={() => changeMode('list')} className="flex items-center gap-1.5"><List size={13} />Steps</button>
        </span>
      </header>

      {relations.callers.length > 0 && (
        <p className="mb-2 flex flex-wrap items-center gap-1.5 text-[11px] text-text-3">
          Called by
          {relations.callers.map(({ route: caller, link }) => (
            <button key={caller.key + link.step} type="button" onClick={() => onSelect(caller.key)} className="gs-badge cursor-pointer hover:text-accent">{caller.id}</button>
          ))}
        </p>
      )}

      {mode === 'diagram' ? (
        <Suspense fallback={<p className="flex items-center gap-2 text-[12px] text-text-3"><Loader2 size={14} className="animate-spin" />Loading diagram…</p>}>
          <CamelFlowDiagram route={route} calleesByStep={relations.calleesByStep} onSelect={onSelect} onReveal={onReveal} />
        </Suspense>
      ) : <ol className="camel-steps">
        <li data-tone="start">
          <button type="button" onClick={() => onReveal(route.file, route.line, route.column)}>
            <Play size={16} /><strong>from</strong><code>{route.from}</code>
            {route.fromDynamic && <DynamicBadge />}
            <small>L{route.line}</small>
          </button>
        </li>
        {route.steps.map((step, position) => {
          const callee = relations.calleesByStep.get(position)
          const branch = BRANCH_KINDS.has(step.kind) || ['choice', 'split', 'filter', 'multicast', 'doTry'].includes(step.kind)
          const endpoint = step.uri || step.dynamic
          const Icon = branch ? GitBranch : endpoint ? Send : Workflow
          return (
            <li key={position} data-tone={branch ? 'branch' : endpoint ? 'send' : 'step'}
              style={{ marginInlineStart: Math.min(step.depth * 18, 108) }}>
              <button type="button" title={`Open ${route.file}:${step.line}`} onClick={() => onReveal(route.file, step.line, step.column)}>
                <Icon size={16} /><strong>{step.kind}</strong>
                <code>{step.label}</code>
                {step.dynamic && <DynamicBadge />}
                <small>L{step.line}</small>
              </button>
              {callee && <button className="camel-follow" type="button" onClick={() => onSelect(callee.key)}>
                <ArrowRight size={14} />{callee.id}
              </button>}
            </li>
          )
        })}
      </ol>}

      {relations.diagnostics.length > 0 && (
        <ul className="mt-3 space-y-1 border-t border-border-1 pt-2">
          {relations.diagnostics.map((diagnostic) => (
            <li key={`${diagnostic.line}:${diagnostic.message}`}>
              <button type="button" onClick={() => onReveal(diagnostic.file ?? route.file, diagnostic.line ?? route.line, diagnostic.column ?? 1)} className={`flex items-start gap-1.5 text-left text-[11px] ${diagnostic.severity === 'error' ? 'text-danger' : 'text-warning'} hover:underline`}>
                <AlertTriangle size={12} className="mt-0.5 shrink-0" />{diagnostic.message}
              </button>
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}

function DynamicBadge() {
  return (
    <span className="flex shrink-0 items-center gap-0.5 text-[10px] text-text-4" title="Decided at runtime: the destination is not resolved statically">
      <Shuffle size={10} />dynamic
    </span>
  )
}
