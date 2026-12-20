import '@/styles/studioNothing.css'
import { AlertTriangle, Check, GitBranch, GitFork, X } from 'lucide-react'
import { matchCatalogRequest, type ApiCatalogRequest } from '@/lib/flowMermaid'
import { type FlowGraphDefinition } from '@/lib/flowStorage'
import { cn } from '@/lib/utils'
import { FlowDockPanel } from './FlowDockPanel'

export function MermaidModal({ value, onChange, onClose, onImport, catalog, graph }: {
  value: string
  onChange: (value: string) => void
  onClose: () => void
  onImport: () => void
  catalog: ApiCatalogRequest[]
  graph: FlowGraphDefinition
}) {
  return (
    <FlowDockPanel title="Import Mermaid" side="right" open initialFloating initialWidth={860} onClose={onClose}>
      <div className="flex min-h-0 flex-1 flex-col overflow-hidden bg-surface-1">
        <div className="flex items-center gap-3 border-b border-border-1 px-5 py-4">
          <span className="grid h-10 w-10 place-items-center rounded-md bg-surface-2 text-text-2"><GitBranch size={18} /></span>
          <div className="min-w-0 flex-1">
            <div className="text-sm font-semibold text-text-1">Import Mermaid Flow</div>
            <div className="text-xs text-text-4">Preview matching against the API catalog before importing.</div>
          </div>
          <button onClick={onClose} className="grid h-8 w-8 place-items-center rounded text-text-3 hover:bg-surface-2 hover:text-text-1"><X size={16} /></button>
        </div>
        <div className="grid min-h-0 flex-1 grid-cols-2 gap-4 overflow-auto p-5">
          <div className="min-h-0">
            <div className="mb-2 text-[10px] font-bold uppercase tracking-[0.12em] text-text-4">Mermaid source</div>
            <textarea value={value} onChange={(event) => onChange(event.target.value)} spellCheck={false} className="h-[360px] w-full resize-none rounded-md border border-border-2 bg-surface-0 p-4 font-mono text-xs leading-6 text-text-1 outline-none focus:border-accent" />
          </div>
          <div className="min-h-0">
            <div className="mb-2 text-[10px] font-bold uppercase tracking-[0.12em] text-text-4">Catalog match preview</div>
            <div className="space-y-2">
              {graph.nodes.map((node) => {
                const match = node.type === 'request' ? matchCatalogRequest(node.label, catalog) : null
                return (
                  <div key={node.id} className="flex items-center gap-3 rounded-md border border-border-1 bg-surface-0 p-3">
                    <span className={cn('grid h-8 w-8 place-items-center rounded', node.type === 'condition' ? 'bg-warning/10 text-warning' : match ? 'bg-accent/10 text-accent' : 'bg-surface-2 text-text-4')}>{node.type === 'condition' ? <GitFork size={15} /> : match ? <Check size={15} /> : <AlertTriangle size={15} />}</span>
                    <div className="min-w-0 flex-1">
                      <div className="truncate text-xs font-semibold text-text-1">{node.label}</div>
                      <div className={cn('truncate text-[10px]', match ? 'text-text-4' : 'text-warning')}>{match ? match.label : node.type === 'request' ? 'No catalog match yet' : node.type}</div>
                    </div>
                  </div>
                )
              })}
            </div>
          </div>
        </div>
        <div className="flex items-center gap-3 border-t border-border-1 px-5 py-4">
          <span className="text-xs text-text-4">{graph.nodes.length} nodes generated</span>
          <span className="flex-1" />
          <button onClick={onClose} className="h-9 rounded border border-border-2 px-4 text-xs font-semibold text-text-2 hover:bg-surface-2 hover:text-text-1">Cancel</button>
          <button onClick={onImport} className="flex h-9 items-center gap-2 rounded bg-accent px-4 text-xs font-semibold text-white hover:bg-accent-hover"><Check size={14} /> Import Flow</button>
        </div>
      </div>
    </FlowDockPanel>
  )
}
