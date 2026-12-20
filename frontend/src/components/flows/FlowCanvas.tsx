import { ContextMenu } from '@/components/ui/ContextMenu'
import '@/styles/studioNothing.css'
import { useEffect, useState } from 'react'
import { Grid3X3, Maximize2, ZoomIn, ZoomOut } from 'lucide-react'
import { type RuntimeByNode } from '@/lib/flowRunner'
import { type FlowEdgeDefinition, type FlowGraphDefinition } from '@/lib/flowStorage'
import { cn } from '@/lib/utils'
import { useFlowCanvasInteraction } from './useFlowCanvasInteraction'
import { flowEdgePath, flowNodeSize as nodeSize } from '@/lib/flowLayout'

import { FlowBoardNode } from './FlowBoardNode'
export function FlowCanvas({
  graph,
  runtime,
  selectedNodeId,
  positions,
  zoom,
  onZoom,
  onSelect,
  onMove,
  onArrange,
  onDelete,
  editingDisabled,
  fitVersion,
}: {
  graph: FlowGraphDefinition
  runtime: RuntimeByNode
  selectedNodeId: string | null
  positions: Record<string, { x: number; y: number }>
  zoom: number
  onZoom: (value: number) => void
  onSelect: (id: string | null) => void
  onMove: (id: string, position: { x: number; y: number }) => void
  onArrange: () => void
  fitVersion: number
  onDelete: (id: string) => void
  editingDisabled: boolean
}) {
  const { scrollRef, panning, changeZoom, resetScroll, startPan, startDrag } = useFlowCanvasInteraction({ zoom, onZoom, onSelect, onMove })
  const [nodeMenu, setNodeMenu] = useState<{ id: string; x: number; y: number } | null>(null)
  const menuNode = graph.nodes.find(node => node.id === nodeMenu?.id)
  const liveNodes = graph.nodes.map((node) => ({ ...node, x: positions[node.id]?.x ?? node.x, y: positions[node.id]?.y ?? node.y }))
  const byId = new Map(liveNodes.map((node) => [node.id, node]))
  const maxX = Math.max(900, ...liveNodes.map((node) => node.x + nodeSize(node).w + 180))
  const maxY = Math.max(520, ...liveNodes.map((node) => node.y + nodeSize(node).h + 220))

  const fit = () => {
    if (!scrollRef.current || liveNodes.length === 0) return
    const width = Math.max(...liveNodes.map(node => node.x + nodeSize(node).w)) + 64
    const height = Math.max(...liveNodes.map(node => node.y + nodeSize(node).h)) + 120
    onZoom(Math.max(0.2, Math.min(1, scrollRef.current.clientWidth / width, scrollRef.current.clientHeight / height)))
    resetScroll()
  }
  const graphIdentity = graph.nodes.map(node => node.id).join('|')
  useEffect(() => { fit() }, [graphIdentity, fitVersion])
  useEffect(() => {
    if (!selectedNodeId) return
    scrollRef.current?.querySelector('[data-flow-node="' + CSS.escape(selectedNodeId) + '"]')?.scrollIntoView({ block: 'nearest', inline: 'nearest', behavior: 'smooth' })
  }, [selectedNodeId])

  const edgePath = (edge: FlowEdgeDefinition) => flowEdgePath(edge, byId)

  return (
    <div className="relative min-h-0 flex-1 overflow-hidden bg-surface-0">
      <div
        ref={scrollRef}
        tabIndex={0} // NOSONAR -- role="application" is deliberate: the F/0/+/- canvas shortcuts need key passthrough and S6845 accepts no such role; dropping tabIndex would break those documented shortcuts and keyboard scrolling
        role="application"
        aria-label="Flow canvas. Drag to pan, Ctrl scroll to zoom, F to fit, Shift drag to snap."
        onKeyDown={event => {
          if (event.target !== event.currentTarget) return
          if (event.key.toLowerCase() === 'f') { event.preventDefault(); fit() }
          if (event.key === '0') { event.preventDefault(); changeZoom(1) }
          if (event.key === '+' || event.key === '=') { event.preventDefault(); changeZoom(zoom + .1) }
          if (event.key === '-') { event.preventDefault(); changeZoom(zoom - .1) }
        }}
        onPointerDown={startPan}
        style={{ cursor: panning ? 'grabbing' : 'grab' }}
        className="absolute inset-0 touch-none overflow-auto outline-none bg-[radial-gradient(var(--color-border-1)_1px,transparent_1px)] bg-[size:24px_24px]"
      >
        <div style={{ width: maxX * zoom, height: maxY * zoom }}>
        <div className="relative origin-top-left" style={{ width: maxX, height: maxY, transform: `scale(${zoom})` }}>
          <svg className="pointer-events-none absolute inset-0 overflow-visible" width={maxX} height={maxY}>
            <defs>
              <marker id="flow-arrow" markerUnits="userSpaceOnUse" markerWidth="12" markerHeight="12" viewBox="0 0 9 9" refX="7" refY="4.5" orient="auto">
                <path d="M1 1 L7 4.5 L1 8 Z" fill="var(--color-text-3)" />
              </marker>
              <marker id="flow-arrow-ok" markerUnits="userSpaceOnUse" markerWidth="12" markerHeight="12" viewBox="0 0 9 9" refX="7" refY="4.5" orient="auto">
                <path d="M1 1 L7 4.5 L1 8 Z" fill="var(--color-success)" />
              </marker>
              <marker id="flow-arrow-error" markerUnits="userSpaceOnUse" markerWidth="12" markerHeight="12" viewBox="0 0 9 9" refX="7" refY="4.5" orient="auto">
                <path d="M1 1 L7 4.5 L1 8 Z" fill="var(--color-error)" />
              </marker>
            </defs>
            {graph.edges.map((edge) => {
              const path = edgePath(edge)
              if (!path) return null
              const targetStatus = runtime[edge.target]?.status
              const errorEdge = edge.branch === 'false' || edge.branch === 'else' || edge.branch === 'error'
              const active = targetStatus && targetStatus !== 'idle' && targetStatus !== 'pending' && targetStatus !== 'skipped'
              const stroke = active
                ? (errorEdge ? 'var(--color-error)' : 'var(--color-success)')
                : errorEdge ? 'color-mix(in srgb, var(--color-error) 45%, transparent)' : 'var(--color-text-3)'
              return (
                <path
                  key={edge.id}
                  d={path.d}
                  fill="none"
                  stroke={stroke}
                  strokeWidth="1.5"
                  vectorEffect="non-scaling-stroke"
                  strokeDasharray={runtime[edge.target]?.status === 'running' ? '6 5' : undefined}
                  markerEnd={`url(#${active ? (errorEdge ? 'flow-arrow-error' : 'flow-arrow-ok') : 'flow-arrow'})`}
                />
              )
            })}
          </svg>

          {graph.edges.map((edge) => {
            const path = edgePath(edge)
            if (!path || (!edge.label && edge.branch === 'next')) return null
            const errorEdge = edge.branch === 'false' || edge.branch === 'else' || edge.branch === 'error'
            return (
              <div
                key={`${edge.id}-label`}
                className={cn('pointer-events-none absolute -translate-x-1/2 -translate-y-1/2 rounded bg-surface-0/90 px-1.5 py-0.5 text-[10px] font-medium', errorEdge ? 'text-error' : 'text-success')}
                style={{ left: path.labelX, top: path.labelY }}
              >
                {edge.label || edge.branch}
              </div>
            )
          })}

          {liveNodes.map((node) => (
            <FlowBoardNode
              key={node.id}
              node={node}
              runtime={runtime[node.id]}
              selected={selectedNodeId === node.id}
              onPointerDown={startDrag}
              onSelect={onSelect}
              onContextMenu={(event) => { event.preventDefault(); event.stopPropagation(); setNodeMenu({ id: node.id, x: event.clientX, y: event.clientY }) }}
            />
          ))}
        </div>
        </div>
      </div>

      {nodeMenu && menuNode && <ContextMenu x={nodeMenu.x} y={nodeMenu.y} appearance="studio" compact items={[{ id: 'delete', label: 'Delete block', danger: true, disabled: editingDisabled || menuNode.type === 'start' || menuNode.type === 'end', disabledReason: editingDisabled ? 'Stop execution before editing the flow.' : 'Start and end blocks are required.' }]} onSelect={() => { onDelete(nodeMenu.id); setNodeMenu(null) }} onClose={() => setNodeMenu(null)} />}
      <div className="absolute bottom-4 left-4 z-20 flex h-[34px] items-center gap-0.5 rounded border border-border-1 bg-surface-1 px-1">
        <button title="Zoom out" onClick={() => changeZoom(zoom - 0.1)} className="grid h-[26px] w-[26px] place-items-center rounded-md text-text-3 hover:bg-surface-2 hover:text-text-1"><ZoomOut size={13} /></button>
        <button title="Reset zoom" onClick={() => changeZoom(1)} className="min-w-[42px] rounded-md px-1 text-center text-[12px] text-text-2 hover:bg-surface-2 hover:text-text-1">{Math.round(zoom * 100)}%</button>
        <button title="Zoom in" onClick={() => changeZoom(zoom + 0.1)} className="grid h-[26px] w-[26px] place-items-center rounded-md text-text-3 hover:bg-surface-2 hover:text-text-1"><ZoomIn size={13} /></button>
        <span className="mx-1 h-4 w-px bg-border-1" />
        <button title="Fit flow to view" onClick={fit} className="grid h-[26px] w-[26px] place-items-center rounded-md text-text-3 hover:bg-surface-2 hover:text-text-1"><Maximize2 size={13} /></button>
        <button title="Arrange nodes in execution order" onClick={onArrange} className="grid h-[26px] w-[26px] place-items-center rounded-md text-text-3 hover:bg-surface-2 hover:text-text-1"><Grid3X3 size={13} /></button>
      </div>
      <div className="pointer-events-none absolute right-3 bottom-4 rounded bg-surface-1/90 px-2 py-1 text-[10px] text-text-3">Ctrl + scroll: zoom · F: fit · Shift + drag: snap</div>
    </div>
  )
}
