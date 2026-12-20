import '@/styles/studioNothing.css'
import { AlertTriangle, CheckCircle2, GitFork, Loader2, XCircle } from 'lucide-react'
import { type RuntimeByNode } from '@/lib/flowRunner'
import { type FlowNodeDefinition } from '@/lib/flowStorage'
import { cn } from '@/lib/utils'
import { flowNodeSize as nodeSize } from '@/lib/flowLayout'

import { graphStepLabel, methodTone, nodeFrame, nodeStatusDot } from './flowsPanelHelpers'
export function FlowBoardNode({
  node,
  runtime,
  selected,
  onPointerDown,
  onSelect,
  onContextMenu,
}: {
  node: FlowNodeDefinition
  runtime?: RuntimeByNode[string]
  selected: boolean
  onPointerDown: (event: React.PointerEvent, node: FlowNodeDefinition) => void
  onSelect: (id: string) => void
  onContextMenu: (event: React.MouseEvent) => void
}) {
  const size = nodeSize(node)
  const request = node.config.request
  const status = runtime?.status ?? (node.type === 'request' && !request?.url.trim() ? 'missing-binding' : 'idle')
  const common = {
    'data-flow-node': node.id,
    onContextMenu,
    onPointerDown: (event: React.PointerEvent) => onPointerDown(event, node),
    onClick: (event: React.MouseEvent) => { event.stopPropagation(); if (event.detail === 0) onSelect(node.id) },
  }
  // Details stay folded until hover or selection so the canvas reads as a flow,
  // not as a wall of cards.
  const detail = cn(
    'overflow-hidden text-left transition-all duration-200 ease-out',
    selected ? 'max-h-24 opacity-100' : 'max-h-0 opacity-0 group-hover:max-h-24 group-hover:opacity-100',
  )

  if (node.type === 'start') {
    return (
      <button {...common} style={{ left: node.x, top: node.y, width: size.w, height: size.h }} className={cn('group absolute touch-none z-[1] flex select-none items-center gap-2.5 rounded-md px-3.5 transition-colors hover:bg-surface-2', nodeFrame(status, selected))}>
        <span className="h-[7px] w-[7px] rounded-full bg-success" />
        <span className="truncate text-[13px] font-medium text-text-1">{node.label}</span>
      </button>
    )
  }

  if (node.type === 'end') {
    const failed = node.config.endState === 'failed'
    return (
      <button
        {...common}
        style={{ left: node.x, top: node.y, width: size.w, height: size.h }}
        className={cn(
          'group absolute touch-none z-[1] flex select-none items-center gap-2.5 rounded-md px-3.5 transition-colors hover:bg-surface-2',
          selected ? nodeFrame(status, true) : failed ? 'border border-error/40 bg-surface-1' : 'border border-border-2 bg-surface-1 hover:border-border-3',
        )}
      >
        {failed ? <XCircle size={13} className="shrink-0 text-error" /> : <CheckCircle2 size={13} className="shrink-0 text-success" />}
        <span className="truncate text-[13px] font-medium text-text-1">{node.label}</span>
      </button>
    )
  }

  if (node.type === 'condition') {
    const condition = node.config.condition
    return (
      <button {...common} style={{ left: node.x, top: node.y, width: size.w }} className={cn('group absolute touch-none z-[1] select-none rounded-md px-3.5 py-3 text-left transition-colors hover:z-20 hover:bg-surface-2', nodeFrame(status, selected))}>
        <div className="flex items-center gap-2.5">
          <GitFork size={13} className="shrink-0 text-warning" />
          <span className="truncate text-[13px] font-medium text-text-1">{node.label}</span>
          <span className="flex-1" />
          <span className="shrink-0 text-[11px] text-text-4">{graphStepLabel(node)}</span>
        </div>
        <div className={detail}>
          <div className="truncate pt-2 font-mono text-[11px] text-text-3">
            {condition ? `${condition.source}${condition.path ? `.${condition.path}` : ''} ${condition.operator} ${condition.value}` : 'No condition configured'}
          </div>
        </div>
      </button>
    )
  }

  return (
    <button {...common} style={{ left: node.x, top: node.y, width: size.w }} className={cn('group absolute touch-none z-[1] select-none rounded-md px-3.5 py-3 text-left transition-colors hover:z-20 hover:bg-surface-2', nodeFrame(status, selected))}>
      <div className="flex items-center gap-2.5">
        <span className={cn('min-w-[52px] shrink-0 font-mono text-[11px] font-medium', methodTone(request?.method))}>{request?.method ?? 'REQ'}</span>
        <span className="truncate text-[13px] font-medium text-text-1">{node.label}</span>
        <span className="flex-1" />
        {runtime?.durationMs !== undefined && <span className="shrink-0 font-mono text-[10px] text-text-3">{Math.round(runtime.durationMs)}ms</span>}
        {runtime?.status === 'running'
          ? <Loader2 size={11} className="shrink-0 animate-spin text-accent" />
          : <span className={cn('h-[6px] w-[6px] shrink-0 rounded-full', nodeStatusDot(status))} />}
        <span className="shrink-0 text-[11px] text-text-4">{graphStepLabel(node)}</span>
      </div>
      <div className={detail}>
        <div className="truncate pt-2 font-mono text-[11px] text-text-3">{request?.url || 'Missing URL'}</div>
        <div className="flex items-center gap-2.5 pt-2 text-[11px]">
          {request?.url
            ? <span className="inline-flex shrink-0 items-center gap-1.5 text-text-2"><span className="h-[5px] w-[5px] rounded-full bg-success" /> Mapped</span>
            : <span className="inline-flex shrink-0 items-center gap-1.5 text-warning"><AlertTriangle size={11} /> Missing binding</span>}
          {!!node.config.extractions?.length && <span className="truncate text-text-3">{node.config.extractions.length} output · {node.config.extractions.map(mapping => mapping.name).join(', ')}</span>}
        </div>
      </div>
    </button>
  )
}
