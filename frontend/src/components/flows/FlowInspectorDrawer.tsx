import '@/styles/studioNothing.css'
import { useEffect, useState } from 'react'
import { CheckCircle2, GitFork, Play, Plus, Search, X, XCircle } from 'lucide-react'
import { type ApiCatalogRequest } from '@/lib/flowMermaid'
import { type RunEntry, type RuntimeByNode } from '@/lib/flowRunner'
import { type FlowCondition, type FlowGraphDefinition, type FlowNodeDefinition } from '@/lib/flowStorage'
import { type RequestItem, uid } from '@/lib/types'
import { cn } from '@/lib/utils'
import { Composer } from '@/components/composer/Composer'
import { ScopedVarsContext } from '@/lib/flowScopeVars'

import { INSPECTOR_TABS, graphStepLabel, methodTone, statusTheme, type InspectorTab } from './flowsPanelHelpers'
export function FlowInspectorDrawer({
  node,
  graph,
  runtime,
  lastEntry,
  catalog,
  activeEnvName,
  search,
  setSearch,
  onBindRequest,
  onPatchNodeConfig,
  onPatchCondition,
  onRunStep,
  scopeVars,
}: {
  node: FlowNodeDefinition
  graph: FlowGraphDefinition
  scopeVars: Record<string, string>
  runtime?: RuntimeByNode[string]
  lastEntry?: RunEntry
  catalog: ApiCatalogRequest[]
  activeEnvName: string
  search: string
  setSearch: (value: string) => void
  onBindRequest: (nodeId: string, request: RequestItem) => void
  onPatchNodeConfig: (nodeId: string, patch: Partial<FlowNodeDefinition['config']>) => void
  onPatchCondition: (nodeId: string, patch: Partial<FlowCondition>) => void
  onRunStep: (nodeId: string) => void
}) {
  const [tab, setTab] = useState<InspectorTab>('request')
  const condition = node.config.condition
  const request = node.config.request
  const status = runtime?.status ?? 'idle'

  useEffect(() => {
    setTab(node.type === 'condition' ? 'conditions' : 'request')
  }, [node.id, node.type])

  const q = search.trim().toLowerCase()
  const filteredCatalog = catalog
    .filter((item) => !q || `${item.label} ${item.source} ${item.request.method} ${item.request.url}`.toLowerCase().includes(q))
    .slice(0, 9)

  return (
    <aside className="flex min-h-0 min-w-0 flex-1 flex-col bg-surface-1">
        <header className="flex h-[60px] flex-shrink-0 items-center gap-3 border-b border-border-1 px-4">
          <div className="min-w-0 flex-1">
            <div className="flex items-center gap-2.5">
              {node.type === 'condition'
                ? <GitFork size={13} className="shrink-0 text-warning" />
                : <span className={cn('shrink-0 font-mono text-[11px] font-medium', methodTone(request?.method))}>{request?.method ?? node.type.toUpperCase()}</span>}
              <span className="truncate text-[15px] font-medium text-text-1">{node.label}</span>
              <span className={cn('shrink-0 rounded-md border px-1.5 py-0.5 text-[10px] font-semibold uppercase', statusTheme(status))}>{status}</span>
            </div>
            <div className="truncate pt-0.5 text-[11px] text-text-3">{graphStepLabel(node)} · {activeEnvName}</div>
          </div>
          <button onClick={() => onRunStep(node.id)} className="flex h-[30px] shrink-0 items-center gap-1.5 rounded border border-border-2 bg-surface-0 px-2.5 text-xs text-text-2 hover:border-border-3 hover:text-text-1">
            <Play size={11} /> Run step
          </button>
        </header>

        <nav className="flex h-10 flex-shrink-0 items-stretch gap-4 overflow-x-auto border-b border-border-1 px-3">
          {INSPECTOR_TABS.map((item) => (
            <button
              key={item.id}
              onClick={() => setTab(item.id)}
              className={cn('relative text-xs transition-colors', tab === item.id ? 'text-text-1' : 'text-text-3 hover:text-text-1')}
            >
              {item.label}
              {tab === item.id && <span className="absolute inset-x-0 -bottom-px h-0.5 rounded-full bg-accent" />}
            </button>
          ))}
        </nav>

        {runtime?.message && <div className="flex-shrink-0 border-b border-border-1 px-4 py-2 text-[11px] text-text-3">{runtime.message}</div>}

        <div className="min-h-0 flex-1 overflow-y-auto">
          {tab === 'request' && (
            node.type === 'request' && request ? (
              <div className="flex min-h-full flex-col">
                <div className="flex min-h-[560px] flex-col">
                  {/* Vars extracted by other steps resolve at run time; show them as defined. */}
                  <ScopedVarsContext.Provider value={scopeVars}>
                    <Composer
                      tabId={`flow-node-${node.id}`}
                      request={request}
                      onChange={(next) => onBindRequest(node.id, next)}
                      onSend={() => onRunStep(node.id)}
                      onSave={() => onBindRequest(node.id, request)}
                      loading={runtime?.status === 'running'}
                    />
                  </ScopedVarsContext.Provider>
                </div>

                <div className="grid grid-cols-2 gap-3 border-t border-border-1 p-4">
                  <label className="space-y-1.5">
                    <span className="block text-[10px] font-bold uppercase tracking-[0.12em] text-text-4">Delay (ms)</span>
                    <input type="number" min="0" value={node.config.delayMs ?? 0} onChange={(event) => onPatchNodeConfig(node.id, { delayMs: Math.max(0, Number(event.target.value) || 0) })} className="h-8 w-full rounded border border-border-2 bg-surface-0 px-2.5 font-mono text-xs text-text-1 outline-none focus:border-accent" />
                  </label>
                  <label className="space-y-1.5">
                    <span className="block text-[10px] font-bold uppercase tracking-[0.12em] text-text-4">Retry attempts</span>
                    <input type="number" min="0" max="9" value={node.config.retryCount ?? 0} onChange={(event) => onPatchNodeConfig(node.id, { retryCount: Math.min(9, Math.max(0, Number(event.target.value) || 0)) })} className="h-8 w-full rounded border border-border-2 bg-surface-0 px-2.5 font-mono text-xs text-text-1 outline-none focus:border-accent" />
                  </label>
                  <label className="col-span-2 flex items-center gap-2 text-xs text-text-2">
                    <input type="checkbox" checked={node.config.stopOnFailure ?? graph.settings.failOnHttpError} onChange={(event) => onPatchNodeConfig(node.id, { stopOnFailure: event.target.checked })} />
                    Stop the flow when this step fails
                  </label>
                </div>

                <div className="border-t border-border-1 p-4">
                  <div className="mb-2 flex items-center justify-between">
                    <span className="text-[10px] font-bold uppercase tracking-[0.12em] text-text-4">Bind from API catalog</span>
                    <span className="text-[10px] text-text-4">{catalog.length}</span>
                  </div>
                  <div className="mb-2 flex h-8 items-center gap-2 rounded border border-border-2 bg-surface-0 px-2.5">
                    <Search size={12} className="text-text-4" />
                    <input value={search} onChange={(event) => setSearch(event.target.value)} placeholder="Find request..." className="min-w-0 flex-1 bg-transparent text-xs text-text-1 outline-none placeholder:text-text-4" />
                  </div>
                  <div className="space-y-1.5">
                    {filteredCatalog.map((item) => (
                      <button key={item.id} onClick={() => onBindRequest(node.id, item.request)} className="w-full rounded border border-border-1 bg-surface-0 px-2.5 py-2 text-left hover:border-accent/50 hover:bg-accent/5">
                        <div className="flex items-center gap-2.5">
                          <span className={cn('w-12 shrink-0 font-mono text-[10px] font-medium', methodTone(item.request.method))}>{item.request.method}</span>
                          <span className="min-w-0 flex-1 truncate text-[11px] font-medium text-text-1">{item.label}</span>
                        </div>
                        <div className="mt-1 truncate font-mono text-[10px] text-text-3">{item.request.url || 'Missing URL'}</div>
                      </button>
                    ))}
                    {filteredCatalog.length === 0 && <div className="rounded border border-dashed border-border-2 px-3 py-5 text-center text-[11px] text-text-3">No catalog request matches this search.</div>}
                  </div>
                </div>
              </div>
            ) : (
              <div className="p-4 text-xs text-text-3">This node has no HTTP request.</div>
            )
          )}

          {tab === 'response' && (
            <div className="flex flex-col gap-3 p-4">
              {!lastEntry ? (
                <div className="rounded-md border border-dashed border-border-2 py-12 text-center text-xs text-text-3">Run this flow to capture a response for this step.</div>
              ) : (
                <>
                  <div className="flex items-center gap-3.5">
                    <span className={cn('inline-flex h-7 items-center rounded px-2.5 font-mono text-xs', lastEntry.status === 'success' ? 'bg-success/10 text-success' : 'bg-error/10 text-error')}>
                      {lastEntry.httpStatus ?? lastEntry.status}
                    </span>
                    <span className="text-xs text-text-2">{Math.round(lastEntry.durationMs)} ms</span>
                    <span className="flex-1" />
                    <span className="text-[11px] text-text-3">{lastEntry.nodeLabel}</span>
                  </div>
                  {lastEntry.response?.body && <pre className="max-h-[420px] overflow-auto rounded-md border border-border-2 bg-surface-0 p-3.5 font-mono text-[12px] leading-6 text-text-2">{lastEntry.response.body}</pre>}
                  {lastEntry.error && <div className="rounded-md border border-error/30 bg-error/10 p-3 text-xs text-error">{lastEntry.error}</div>}
                </>
              )}
            </div>
          )}

          {tab === 'tests' && (
            <div className="space-y-2 p-4">
              {(request?.assertions ?? []).length === 0 && <div className="rounded-md border border-dashed border-border-2 px-4 py-10 text-center text-xs text-text-3">No assertions configured for this request.</div>}
              {(lastEntry?.assertions ?? []).map((assertion) => (
                <div key={assertion.assertionId} className="flex items-center gap-2.5 rounded-md border border-border-1 bg-surface-0 p-3">
                  {assertion.passed ? <CheckCircle2 size={14} className="shrink-0 text-success" /> : <XCircle size={14} className="shrink-0 text-error" />}
                  <div className="min-w-0 flex-1">
                    <div className="truncate text-xs font-medium text-text-1">{assertion.label}</div>
                    <div className="truncate font-mono text-[10px] text-text-3">actual {assertion.actual} · expected {assertion.expected}</div>
                  </div>
                </div>
              ))}
            </div>
          )}

          {tab === 'variables' && (
            <div className="p-4">
              <div className="flex items-center justify-between">
                <span className="text-[10px] font-bold uppercase tracking-[0.12em] text-text-4">Extracted from this step</span>
                {node.type === 'request' && (
                  <button
                    onClick={() => onPatchNodeConfig(node.id, { extractions: [...(node.config.extractions ?? []), { id: uid(), name: `var${(node.config.extractions?.length ?? 0) + 1}`, source: 'body', path: '' }] })}
                    className="inline-flex h-7 items-center gap-1.5 rounded border border-dashed border-border-2 px-2.5 text-[11px] text-text-2 hover:border-border-3 hover:text-text-1"
                  >
                    <Plus size={11} /> Extract variable
                  </button>
                )}
              </div>
              {(node.config.extractions ?? []).length === 0 && <div className="mt-3 rounded-md border border-dashed border-border-2 px-4 py-8 text-center text-xs text-text-3">This step extracts no variables.</div>}
              {(node.config.extractions ?? []).map((mapping, index) => (
                <div key={mapping.id} className="mt-2 grid grid-cols-[1fr_92px_28px] gap-2">
                  <input value={mapping.name} onChange={(event) => onPatchNodeConfig(node.id, { extractions: (node.config.extractions ?? []).map((item, itemIndex) => itemIndex === index ? { ...item, name: event.target.value } : item) })} className="h-8 min-w-0 rounded border border-border-2 bg-surface-0 px-2.5 font-mono text-xs text-text-1 outline-none focus:border-accent" placeholder="variable" />
                  <select value={mapping.source} onChange={(event) => onPatchNodeConfig(node.id, { extractions: (node.config.extractions ?? []).map((item, itemIndex) => itemIndex === index ? { ...item, source: event.target.value as typeof item.source } : item) })} className="h-8 rounded border border-border-2 bg-surface-0 px-2 text-[11px] text-text-1">
                    <option value="body">body</option><option value="header">header</option><option value="status">status</option><option value="expression">expr</option>
                  </select>
                  <button onClick={() => onPatchNodeConfig(node.id, { extractions: (node.config.extractions ?? []).filter((_, itemIndex) => itemIndex !== index) })} className="grid h-8 w-7 place-items-center rounded text-text-4 hover:bg-error/10 hover:text-error"><X size={13} /></button>
                  <input value={mapping.path} onChange={(event) => onPatchNodeConfig(node.id, { extractions: (node.config.extractions ?? []).map((item, itemIndex) => itemIndex === index ? { ...item, path: event.target.value } : item) })} className="col-span-3 h-8 rounded border border-border-2 bg-surface-0 px-2.5 font-mono text-xs text-text-1 outline-none focus:border-accent" placeholder="access_token or response.body.token" />
                </div>
              ))}
            </div>
          )}

          {tab === 'conditions' && (
            <div className="space-y-3.5 p-4">
              {node.type === 'condition' && condition ? (
                <div className="rounded-md border border-border-2 bg-surface-0 p-3.5">
                  <div className="grid grid-cols-2 gap-2.5">
                    <label className="space-y-1.5">
                      <span className="block text-[11px] text-text-3">Source</span>
                      <select value={condition.source} onChange={(event) => onPatchCondition(node.id, { source: event.target.value as FlowCondition['source'] })} className="h-8 w-full rounded border border-border-2 bg-surface-1 px-2 text-xs text-text-1">
                        <option value="body">response body</option>
                        <option value="status">status</option>
                        <option value="header">header</option>
                        <option value="variable">variable</option>
                        <option value="expression">expression</option>
                      </select>
                    </label>
                    <label className="space-y-1.5">
                      <span className="block text-[11px] text-text-3">Field</span>
                      <input value={condition.path} onChange={(event) => onPatchCondition(node.id, { path: event.target.value })} className="h-8 w-full rounded border border-border-2 bg-surface-1 px-2.5 font-mono text-xs text-text-1 outline-none focus:border-accent" placeholder="user.active" />
                    </label>
                    <label className="space-y-1.5">
                      <span className="block text-[11px] text-text-3">Operator</span>
                      <select value={condition.operator} onChange={(event) => onPatchCondition(node.id, { operator: event.target.value as FlowCondition['operator'] })} className="h-8 w-full rounded border border-border-2 bg-surface-1 px-2 font-mono text-xs text-text-1">
                        <option value="exists">exists</option><option value="not_exists">not exists</option><option value="eq">equals</option><option value="neq">not equals</option><option value="contains">contains</option><option value="gt">greater than</option><option value="lt">less than</option><option value="gte">at least</option><option value="lte">at most</option>
                      </select>
                    </label>
                    <label className="space-y-1.5">
                      <span className="block text-[11px] text-text-3">Value</span>
                      <input value={condition.value} onChange={(event) => onPatchCondition(node.id, { value: event.target.value })} className="h-8 w-full rounded border border-border-2 bg-surface-1 px-2.5 font-mono text-xs text-text-1 outline-none focus:border-accent" placeholder="true" />
                    </label>
                  </div>
                </div>
              ) : (
                <div className="rounded-md border border-border-1 bg-surface-0 p-4 text-xs text-text-3">Outgoing edges from this node define the next execution path.</div>
              )}

              <div className="rounded-md border border-border-1 bg-surface-0 p-3.5">
                <div className="text-[10px] font-bold uppercase tracking-[0.12em] text-text-4">Branches</div>
                <div className="mt-2 space-y-1.5">
                  {graph.edges.filter((edge) => edge.source === node.id).map((edge) => {
                    const errorEdge = edge.branch === 'false' || edge.branch === 'else' || edge.branch === 'error'
                    return (
                      <div key={edge.id} className="flex items-center gap-2.5 rounded border border-border-1 bg-surface-1 px-2.5 py-2 text-xs">
                        <span className={cn('h-[5px] w-[5px] shrink-0 rounded-full', errorEdge ? 'bg-error' : 'bg-success')} />
                        <span className="shrink-0 text-text-2">{edge.label || edge.branch || 'next'}</span>
                        <span className="min-w-0 flex-1 truncate text-right text-text-3">{graph.nodes.find((item) => item.id === edge.target)?.label ?? edge.target}</span>
                      </div>
                    )
                  })}
                  {graph.edges.filter((edge) => edge.source === node.id).length === 0 && <div className="py-3 text-center text-[11px] text-text-3">This node has no outgoing branch.</div>}
                </div>
              </div>
            </div>
          )}
        </div>
    </aside>
  )
}
