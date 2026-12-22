import { createElement, memo, useEffect, useMemo, useRef } from 'react'
import { EdgeLabelRenderer, Handle, Position, type EdgeProps, type Node, type Edge, type NodeProps } from '@xyflow/react'
import {
  ArrowRight, Braces, Clock, Cog, Database, FileText, Filter, GitBranch, Globe, Merge, PenLine, Play, Radio, Repeat,
  ScrollText, Send, Share2, ShieldAlert, Shuffle, Split, Square, Timer, Workflow, type LucideIcon,
} from 'lucide-react'
import type { CamelFlowEdgeRole, CamelFlowNode } from '@/lib/code-studio/camelFlowGraph'
import { stepCaption } from '@/lib/code-studio/camelFlowSummary'
import { camelShortDetail, type CamelTone } from '@/lib/code-studio/camelFlowStyle'
import { pointAlong, polylineLength, roundedPath, type Point } from '@/lib/code-studio/camelFlowLayout'
import { useCamelFlowPlay } from './camelFlowPlayer'

export interface CamelFlowNodeData extends Record<string, unknown> {
  node: CamelFlowNode
  tone: CamelTone
  callee?: { key: string; id: string }
  inspect: (id: string) => void
  inspected: boolean
  onFollow: (routeKey: string) => void
}

export interface CamelFlowEdgeData extends Record<string, unknown> {
  points: Point[]
  role: CamelFlowEdgeRole
  label?: string
  /** The label picks the branch the simulated message takes. */
  choosable: boolean
  /** Topology map: lit as part of the selected route's neighbourhood, or faded out of it. */
  highlighted?: boolean
  dimmed?: boolean
}

export type CamelRFNode = Node<CamelFlowNodeData, 'camel'>
export type CamelRFEdge = Edge<CamelFlowEdgeData, 'camel'>

const EIP_ICONS: ReadonlyMap<string, LucideIcon> = new Map([
  ['choice', GitBranch], ['filter', Filter], ['doTry', ShieldAlert], ['circuitBreaker', ShieldAlert],
  ['split', Split], ['loop', Repeat], ['loopDoWhile', Repeat], ['multicast', Share2], ['aggregate', Merge],
  ['log', ScrollText], ['process', Cog], ['bean', Cog], ['setHeader', PenLine], ['setBody', PenLine], ['setProperty', PenLine],
  ['setVariable', PenLine], ['transform', PenLine], ['removeHeader', PenLine], ['removeHeaders', PenLine], ['convertBodyTo', PenLine],
  ['marshal', Braces], ['unmarshal', Braces], ['delay', Clock], ['throttle', Timer], ['recipientList', Shuffle],
  ['routingSlip', Shuffle], ['dynamicRouter', Shuffle],
])

const TONE_ICONS: Readonly<Record<CamelTone, LucideIcon>> = {
  http: Globe, messaging: Radio, data: Database, internal: Workflow, file: FileText, timer: Timer,
  logic: Cog, decision: GitBranch, loop: Repeat, end: Square,
}

export function camelToneIcon(tone: CamelTone): LucideIcon {
  return TONE_ICONS[tone]
}

function iconOf(node: CamelFlowNode, tone: CamelTone): LucideIcon {
  if (node.kind === 'start') return node.scheme ? TONE_ICONS[tone] : Play
  if (node.kind === 'send') return node.scheme ? TONE_ICONS[tone] : Send
  return EIP_ICONS.get(node.title) ?? TONE_ICONS[tone]
}

const HIDDEN_HANDLE = { opacity: 0, pointerEvents: 'none' } as const

/** A step card: icon tile in the component's color, EIP + component, the argument, the source line. */
export const CamelFlowNodeView = memo(function CamelFlowNodeView({ id, data }: NodeProps<CamelRFNode>) {
  const play = useCamelFlowPlay()
  const { node, tone, callee, inspect, inspected, onFollow } = data
  const state = play?.activeNode === id ? 'active' : play?.visitedNodes.has(id) ? 'visited' : play?.playing || (play?.position ?? 0) > 0 ? 'idle' : undefined
  const icon = createElement(iconOf(node, tone), { size: 17, 'aria-hidden': true })
  const handles = (
    <>
      <Handle type="target" position={Position.Left} isConnectable={false} style={HIDDEN_HANDLE} />
      <Handle type="source" position={Position.Right} isConnectable={false} style={HIDDEN_HANDLE} />
    </>
  )

  if (node.kind === 'end') {
    return (
      <div className="camel-node-end" data-state={state} title="End of route">
        {handles}<Square size={12} aria-hidden="true" />
      </div>
    )
  }
  const kicker = node.scheme ? `${stepCaption(node)} · ${node.scheme}` : stepCaption(node)
  const detail = camelShortDetail(node)
  return (
    <div className="camel-node" data-tone={tone} data-kind={node.kind} data-state={state}>
      {handles}
      <button type="button" className="camel-node-body nodrag nopan" aria-pressed={inspected} onClick={() => inspect(id)}
        title={`${node.title}${node.detail ? ` ${node.detail}` : ''}\nInspect step · line ${node.line}`}>
        <span className="camel-node-icon">{icon}</span>
        <span className="camel-node-text">
          <span className="camel-node-kicker">{kicker}{node.dynamic && <span className="camel-node-dynamic"><Shuffle size={9} />dynamic</span>}</span>
          <code className="camel-node-detail">{detail === 'body().isNotNull()' ? 'Body is not null' : detail || node.title}</code>
        </span>
        <span className="camel-node-line">L{node.line}</span>
      </button>
      {callee && (
        <button type="button" className="camel-node-callee nodrag nopan" onClick={() => onFollow(callee.key)} title={`Open route ${callee.id}`}>
          {callee.id}<ArrowRight size={11} aria-hidden="true" />
        </button>
      )}
    </div>
  )
})

/** Moves the simulated message along the edge it is crossing, outside React's render loop. */
function MessageDot({ points, durationMs }: { points: Point[]; durationMs: number }) {
  const dot = useRef<SVGGElement>(null)
  useEffect(() => {
    const element = dot.current
    if (!element) return
    const total = polylineLength(points)
    const reduce = window.matchMedia('(prefers-reduced-motion: reduce)').matches
    const place = (fraction: number) => {
      const at = pointAlong(points, total * fraction)
      element.setAttribute('transform', `translate(${at.x},${at.y})`)
    }
    if (reduce) { place(1); return }
    let frame = 0
    const started = performance.now()
    const tick = (now: number) => {
      const t = Math.min(1, (now - started) / durationMs)
      place(1 - (1 - t) * (1 - t))
      if (t < 1) frame = requestAnimationFrame(tick)
    }
    frame = requestAnimationFrame(tick)
    return () => cancelAnimationFrame(frame)
  }, [points, durationMs])
  return (
    <g ref={dot} className="camel-message" aria-hidden="true">
      <circle r={9} className="camel-message-halo" />
      <circle r={4.5} className="camel-message-core" />
    </g>
  )
}

/** An orthogonal edge routed by ELK: a calm base line, a flowing overlay, and the branch label. */
export const CamelFlowEdgeView = memo(function CamelFlowEdgeView({ id, source, data }: EdgeProps<CamelRFEdge>) {
  const play = useCamelFlowPlay()
  const points = useMemo(() => data?.points ?? [], [data?.points])
  const d = useMemo(() => roundedPath(points), [points])
  const labelAt = useMemo(() => pointAlong(points, Math.min(polylineLength(points) / 2, 56)), [points])
  if (!data || points.length < 2) return null
  const crossed = play?.visitedEdges.has(id) || data.highlighted
  const active = play?.activeEdge === id
  const chosen = data.choosable && play?.choices[source] === id
  const dimmed = data.dimmed || ((play?.playing || (play?.position ?? 0) > 0) && !crossed)
  return (
    <>
      <g className="camel-edge" data-role={data.role} data-crossed={crossed || undefined} data-dimmed={dimmed || undefined}>
        <path d={d} className="camel-edge-base" markerEnd={`url(#camel-arrow-${data.role === 'error' ? 'error' : crossed ? 'hot' : 'base'})`} />
        <path d={d} className="camel-edge-flow" />
        {active && play && <MessageDot key={`${id}:${play.position}`} points={points} durationMs={play.stepMs * 0.92} />}
      </g>
      {data.label && (
        <EdgeLabelRenderer>
          <button type="button" className="camel-edge-label nodrag nopan" data-role={data.role} data-chosen={chosen || undefined}
            disabled={!data.choosable}
            style={{ transform: `translate(-50%, -50%) translate(${labelAt.x}px, ${labelAt.y}px)` }}
            onClick={() => play?.choose(source, id)}
            title={data.choosable ? `Simulate this branch: ${data.label}` : data.label}>
            {data.label}
          </button>
        </EdgeLabelRenderer>
      )}
    </>
  )
})

/** Arrowheads shared by every edge of the diagram. */
export function CamelFlowMarkers() {
  return (
    <svg className="camel-flow-markers" aria-hidden="true">
      <defs>
        {(['base', 'hot', 'error'] as const).map((kind) => (
          <marker key={kind} id={`camel-arrow-${kind}`} viewBox="0 0 10 10" refX="9" refY="5" markerWidth="7" markerHeight="7" orient="auto-start-reverse">
            <path d="M0,1 L9,5 L0,9 z" className={`camel-arrow-${kind}`} />
          </marker>
        ))}
      </defs>
    </svg>
  )
}
