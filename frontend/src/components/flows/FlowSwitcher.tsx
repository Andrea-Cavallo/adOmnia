import '@/styles/studioNothing.css'
import { useEffect, useRef, useState } from 'react'
import { ChevronDown, GitBranch, Plus, Search, Server, Trash2 } from 'lucide-react'
import { type SavedFlowDefinition } from '@/lib/flowStorage'
import { cn } from '@/lib/utils'

export function FlowSwitcher({
  flowName,
  setFlowName,
  savedFlows,
  activeFlowId,
  onNew,
  onCreateMockDemo,
  onLoad,
  onDelete,
}: {
  flowName: string
  setFlowName: (value: string) => void
  savedFlows: SavedFlowDefinition[]
  activeFlowId: string | null
  onNew: () => void
  onCreateMockDemo: () => void
  onLoad: (flow: SavedFlowDefinition) => void
  onDelete: (id: string) => void
}) {
  const [open, setOpen] = useState(false)
  const [query, setQuery] = useState('')
  const rootRef = useRef<HTMLDivElement>(null)
  const filtered = savedFlows.filter((flow) => flow.name.toLowerCase().includes(query.trim().toLowerCase()))

  useEffect(() => {
    if (!open) return
    const onPointer = (event: PointerEvent) => { if (!rootRef.current?.contains(event.target as Node)) setOpen(false) }
    const onKey = (event: KeyboardEvent) => { if (event.key === 'Escape') setOpen(false) }
    document.addEventListener('pointerdown', onPointer)
    document.addEventListener('keydown', onKey)
    return () => { document.removeEventListener('pointerdown', onPointer); document.removeEventListener('keydown', onKey) }
  }, [open])

  return (
    <div ref={rootRef} className="relative min-w-0">
      <button
        onClick={() => setOpen((value) => !value)}
        aria-expanded={open}
        title="Switch or rename flow"
        className={cn('flex h-[34px] min-w-0 max-w-[340px] items-center gap-2.5 rounded border px-2.5 transition-colors', open ? 'border-border-2 bg-surface-2' : 'border-border-1 bg-surface-0 hover:border-border-3 hover:bg-surface-2')}
      >
        <GitBranch size={13} className="shrink-0 text-accent" />
        <span className="nothing-studio-title truncate text-text-1">{flowName || 'Untitled API flow'}</span>
        <span className="shrink-0 text-[11px] text-text-3">{savedFlows.length} saved</span>
        <ChevronDown size={12} className={cn('shrink-0 text-text-3 transition-transform', open && 'rotate-180')} />
      </button>

      {open && (
        <div className="absolute left-0 top-[calc(100%+6px)] z-50 w-[340px] overflow-hidden rounded-md border border-border-1 bg-surface-1 shadow-[0_24px_48px_rgba(0,0,0,0.28)]">
          <div className="border-b border-border-1 p-3">
            <label htmlFor="flow-name" className="text-[10px] font-bold uppercase tracking-[0.14em] text-text-4">Flow name</label>
            <input
              id="flow-name"
              value={flowName}
              onChange={(event) => setFlowName(event.target.value)}
              placeholder="Untitled API flow"
              className="mt-1.5 h-8 w-full rounded border border-border-2 bg-surface-0 px-2.5 text-xs font-medium text-text-1 outline-none focus:border-accent"
            />
          </div>

          <div className="flex h-9 items-center gap-2 border-b border-border-1 px-3">
            <Search size={12} className="text-text-4" />
            <input value={query} onChange={(event) => setQuery(event.target.value)} placeholder="Search saved flows..." className="min-w-0 flex-1 bg-transparent text-xs text-text-1 outline-none placeholder:text-text-4" />
          </div>

          <div className="max-h-[280px] overflow-y-auto p-1.5">
            {filtered.map((flow) => (
              <div key={flow.id} className={cn('group flex items-center gap-2 rounded px-2 py-1.5', flow.id === activeFlowId ? 'bg-accent/10' : 'hover:bg-surface-2')}>
                <button onClick={() => { onLoad(flow); setOpen(false) }} className="min-w-0 flex-1 text-left">
                  <div className="truncate text-xs font-medium text-text-1">{flow.name}</div>
                  <div className="truncate text-[10px] text-text-3">{flow.graph.nodes.length} nodes · {new Date(flow.updatedAt).toLocaleDateString()}</div>
                </button>
                <button onClick={() => onDelete(flow.id)} title="Delete flow" className="grid h-6 w-6 shrink-0 place-items-center rounded-md text-text-4 opacity-0 hover:bg-error/10 hover:text-error group-hover:opacity-100">
                  <Trash2 size={12} />
                </button>
              </div>
            ))}
            {filtered.length === 0 && <div className="px-3 py-6 text-center text-[11px] text-text-3">No saved flow matches this search.</div>}
          </div>

          <div className="grid grid-cols-2 gap-1.5 border-t border-border-1 p-2">
            <button onClick={() => { onNew(); setOpen(false) }} className="flex h-8 items-center justify-center gap-1.5 rounded bg-accent text-[11px] font-semibold text-white hover:bg-accent-hover"><Plus size={13} /> New flow</button>
            <button onClick={() => { onCreateMockDemo(); setOpen(false) }} className="flex h-8 items-center justify-center gap-1.5 rounded border border-border-2 bg-surface-0 text-[11px] font-semibold text-text-2 hover:border-border-3 hover:text-text-1"><Server size={13} /> Mock demo</button>
          </div>
        </div>
      )}
    </div>
  )
}
