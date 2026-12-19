/**
 * The diagram connector: straight, Bézier or orthogonal (routed around the nodes in its way),
 * arrowheads at either end, a label edited with a double-click, waypoints dragged, added with the
 * "+" between two points and removed with a double-click, and optional data-flow pulses.
 */
import { memo, useMemo, useRef, useState, type KeyboardEvent, type PointerEvent as ReactPointerEvent } from 'react'
import { BaseEdge, EdgeLabelRenderer, Position, getBezierPath, useInternalNode, useNodesStore, useReactFlow, useViewportStore, type EdgeProps, type InternalNode, type NodesStore } from '@xyflow/react'
import type { Rect } from '@/lib/diagrams/graphOps'
import { DEFAULT_EDGE_DATA, type ArrowHead, type DiagramEdge, type Waypoint } from '@/lib/diagrams/model'
import { EXIT_OFFSET, edgePoints, floatingAnchors, midpoint, pathOf, type Anchor, type Point, type Side } from '@/lib/diagrams/routing'
import { shapeOf } from '@/lib/diagrams/shapes'
import { useDiagramStudio } from '@/stores/diagramStudio'
import { useConnectorDrag } from './useConnectorDrag'
import { useDiagramUi } from '@/stores/diagramStudioUi'

/** Nodes this far outside the box between the two ends can still be in the way of a detour. */
const OBSTACLE_REACH = 160
const PULSES = 3
const PULSE_SECONDS = 2.4
const ARROW_SIZE = 9
const ROW_HANDLE = /^[LR]\d+$/
const MESSAGE_LABEL_LIFT = 11

/**
 * The rectangles of the nodes near this edge, as a string so the edge re-renders only when one of
 * them really moves (React Flow's store changes on every frame of every drag).
 */
function obstacleKey(state: NodesStore, box: Rect): string {
  const parts: string[] = []
  for (const node of state.nodeLookup.values()) {
    if (node.hidden) continue
    const shape = typeof node.data?.shape === 'string' ? shapeOf(node.data.shape) : null
    if (shape?.container) continue
    const { x, y } = node.internals.positionAbsolute
    const width = node.measured.width ?? 0
    const height = node.measured.height ?? 0
    if (x > box.x + box.width || x + width < box.x || y > box.y + box.height || y + height < box.y) continue
    parts.push(`${Math.round(x)},${Math.round(y)},${Math.round(width)},${Math.round(height)}`)
  }
  return parts.join(';')
}

const parseObstacles = (key: string): Rect[] => (key ? key.split(';').map((part) => {
  const [x, y, width, height] = part.split(',').map(Number)
  return { x, y, width, height }
}) : [])

/** An arrowhead at `tip`, pointing away from `from`. */
function Arrow({ tip, from, kind, color, thickness }: { tip: Point; from: Point; kind: ArrowHead; color: string; thickness: number }) {
  if (kind === 'none') return null
  const angle = Math.atan2(tip.y - from.y, tip.x - from.x)
  const size = ARROW_SIZE + thickness
  const at = (along: number, across: number) => ({
    x: tip.x - Math.cos(angle) * along - Math.sin(angle) * across,
    y: tip.y - Math.sin(angle) * along + Math.cos(angle) * across,
  })
  const points = (list: Point[]) => list.map((point) => `${point.x},${point.y}`).join(' ')
  if (kind === 'circle') {
    const center = at(size / 2, 0)
    return <circle cx={center.x} cy={center.y} r={size / 2.6} fill="var(--diagram-canvas)" stroke={color} strokeWidth={thickness} />
  }
  if (kind === 'diamond') {
    return <polygon points={points([tip, at(size * 0.7, size * 0.4), at(size * 1.4, 0), at(size * 0.7, -size * 0.4)])} fill={color} stroke={color} strokeWidth={1} />
  }
  if (kind === 'open') {
    return <polyline points={points([at(size, size * 0.5), tip, at(size, -size * 0.5)])} fill="none" stroke={color} strokeWidth={thickness} strokeLinejoin="round" />
  }
  return <polygon points={points([tip, at(size, size * 0.45), at(size * 0.8, 0), at(size, -size * 0.45)])} fill={color} />
}

const rectOf = (node: InternalNode): Rect => ({
  ...node.internals.positionAbsolute, width: node.measured.width ?? 0, height: node.measured.height ?? 0,
})

/**
 * The two ends: the handles the user attached to, or, for a connector created without handles
 * (templates, generated diagrams), the facing sides of the two nodes.
 */
function useAnchors(props: EdgeProps<DiagramEdge>): [Anchor, Anchor] {
  const sourceNode = useInternalNode(props.source)
  const targetNode = useInternalNode(props.target)
  // React Flow reports the outer edge of a handle. Our ports are centred on the
  // shape outline, so put the arrow tip at that centre even at fractional zoom.
  const port = (node: InternalNode | undefined, id: string | null | undefined, fallback: Anchor): Anchor => {
    const handle = id && node?.internals.handleBounds?.source?.find(item => item.id === id)
    if (!node || !handle) return fallback
    return {
      side: fallback.side,
      x: node.internals.positionAbsolute.x + handle.x + handle.width / 2,
      y: node.internals.positionAbsolute.y + handle.y + handle.height / 2,
    }
  }
  const handles: [Anchor, Anchor] = [
    port(sourceNode, props.sourceHandleId, { x: props.sourceX, y: props.sourceY, side: props.sourcePosition as Side }),
    port(targetNode, props.targetHandleId, { x: props.targetX, y: props.targetY, side: props.targetPosition as Side }),
  ]
  if ((props.sourceHandleId && props.targetHandleId) || !sourceNode || !targetNode) return handles
  const floating = floatingAnchors(rectOf(sourceNode), rectOf(targetNode))
  return [props.sourceHandleId ? handles[0] : floating[0], props.targetHandleId ? handles[1] : floating[1]]
}

const POSITION: Record<Side, Position> = { top: Position.Top, right: Position.Right, bottom: Position.Bottom, left: Position.Left }

function stepFrom(anchor: Anchor): Point {
  const unit = { top: [0, -1], right: [1, 0], bottom: [0, 1], left: [-1, 0] }[anchor.side]
  return { x: anchor.x + unit[0] * EXIT_OFFSET, y: anchor.y + unit[1] * EXIT_OFFSET }
}

function EdgeLabelEditor({ id, label }: { id: string; label: string }) {
  const updateEdges = useDiagramStudio((state) => state.updateEdges)
  const editEdge = useDiagramUi((state) => state.editEdge)
  const done = useRef(false)
  const finish = (text: string | null) => {
    if (done.current) return
    done.current = true
    if (text !== null && text !== label) updateEdges([id], { label: text })
    editEdge(null)
  }
  const onKeyDown = (event: KeyboardEvent<HTMLInputElement>) => {
    event.stopPropagation()
    if (event.key === 'Escape') finish(null)
    if (event.key === 'Enter') finish(event.currentTarget.value)
  }
  return (
    <input
      className="diagram-edge-label-input"
      defaultValue={label}
      autoFocus
      onFocus={(event) => event.currentTarget.select()}
      onBlur={(event) => finish(event.currentTarget.value)}
      onKeyDown={onKeyDown}
      aria-label="Connector label"
    />
  )
}

function EdgeLabel({ id, label, at, editing }: { id: string; label: string; at: Point; editing: boolean }) {
  const editEdge = useDiagramUi((state) => state.editEdge)
  if (!label && !editing) return null
  return (
    <div
      className="diagram-edge-label nodrag nopan"
      style={{ transform: `translate(-50%, -50%) translate(${at.x}px, ${at.y}px)` }}
      role="button"
      tabIndex={0}
      aria-label={editing ? undefined : `Connector label ${label}: press Enter to edit`}
      onDoubleClick={() => editEdge(id)}
      onKeyDown={(event) => { if (!editing && event.key === 'Enter') { event.stopPropagation(); editEdge(id) } }}
    >
      {editing ? <EdgeLabelEditor id={id} label={label} /> : label}
    </div>
  )
}

type End = 'source' | 'target'
interface DragPreview { end: End; point: Point; target?: string; handle?: string }

function EdgeControls({ id, ends, waypoints, center, setBends, setTip }: {
  id: string
  ends: [Point, Point]
  waypoints: Waypoint[]
  center: Point
  setBends: (points: Waypoint[] | null) => void
  setTip: (tip: DragPreview | null) => void
}) {
  const { screenToFlowPosition } = useReactFlow()
  const updateEdges = useDiagramStudio((state) => state.updateEdges)
  const route = [ends[0], ...waypoints, ends[1]]
  const scale = useViewportStore(state => Math.max(0.65, Math.min(3, 1 / state.transform[2])))
  const start = useConnectorDrag()
  const drag = (event: ReactPointerEvent, list: Waypoint[], index: number) => {
    const moved = (next: PointerEvent) => {
      const point = screenToFlowPosition({ x: next.clientX, y: next.clientY })
      return list.map((waypoint, at) => at === index ? { x: Math.round(point.x), y: Math.round(point.y) } : waypoint)
    }
    start(event, next => setBends(moved(next)), next => {
      setBends(null)
      if (next) updateEdges([id], { waypoints: moved(next) })
    })
  }
  const reconnect = (event: ReactPointerEvent, end: End) => {
    const canvas = event.currentTarget.closest('.react-flow')
    const hit = (next: PointerEvent): DragPreview => {
      const point = screenToFlowPosition({ x: next.clientX, y: next.clientY }, { snapToGrid: false })
      const under = document.elementsFromPoint(next.clientX, next.clientY)
        .find(el => canvas?.contains(el) && el.closest('.react-flow__node'))
      const target = under?.closest<HTMLElement>('.react-flow__node')?.dataset.id
      const { doc } = useDiagramStudio.getState()
      const edge = doc?.edges.find(item => item.id === id)
      const node = doc?.nodes.find(item => item.id === target)
      if (!node || node.data.locked || target === edge?.[end === 'source' ? 'target' : 'source']) return { end, point }
      const handle = under?.closest<HTMLElement>('.react-flow__handle')?.dataset.handleid
      return { end, point, target, handle }
    }
    start(event, next => setTip(hit(next)), next => {
      setTip(null)
      if (!next) return
      const { target, handle } = hit(next)
      const state = useDiagramStudio.getState()
      const edge = state.doc?.edges.find(item => item.id === id)
      if (!edge || !target || (target === edge[end] && handle === (edge[`${end}Handle`] ?? undefined))) return
      state.reconnect(edge, {
        source: edge.source, target: edge.target,
        sourceHandle: edge.sourceHandle ?? null, targetHandle: edge.targetHandle ?? null,
        [end]: target, [`${end}Handle`]: handle ?? null,
      })
    })
  }
  return (
    <EdgeLabelRenderer>
      {(['source', 'target'] as const).map((end, i) => (
        <div key={end} data-a11y-click-exempt className="diagram-tip nodrag nopan diagram-no-export"
          style={{ transform: `translate(-50%, -50%) translate(${ends[i].x}px, ${ends[i].y}px) scale(${scale})` }}
          title={`Drag to reconnect ${end} · Esc to cancel`}
          onPointerDown={event => reconnect(event, end)} />
      ))}
      {waypoints.map((point, index) => (
        <div
          key={`w${index}`}
          className="diagram-waypoint nodrag nopan diagram-no-export"
          // Direct manipulation by pointer only; the keyboard path is "Reset bends" in the inspector.
          data-a11y-click-exempt
          style={{ transform: `translate(-50%, -50%) translate(${point.x}px, ${point.y}px) scale(${scale})` }}
          onPointerDown={(event) => drag(event, waypoints, index)}
          onDoubleClick={() => updateEdges([id], { waypoints: waypoints.filter((_, at) => at !== index) })}
          title="Drag to bend · double-click to remove"
        />
      ))}
      {route.slice(1).map((point, index) => {
        const from = route[index]
        const middle = waypoints.length === 0 ? center : { x: (from.x + point.x) / 2, y: (from.y + point.y) / 2 }
        return (
          <div
            key={`a${index}`}
            className="diagram-waypoint-add nodrag nopan diagram-no-export"
            data-a11y-click-exempt
            style={{ transform: `translate(-50%, -50%) translate(${middle.x}px, ${middle.y}px) scale(${scale})` }}
            onPointerDown={(event) => {
              const list = [...waypoints.slice(0, index), { x: Math.round(middle.x), y: Math.round(middle.y) }, ...waypoints.slice(index)]
              drag(event, list, index)
            }}
            title="Drag to add a bend"
          >
            +
          </div>
        )
      })}
    </EdgeLabelRenderer>
  )
}

export const SmartEdge = memo(function SmartEdge(props: EdgeProps<DiagramEdge>) {
  const { id, source, target, selected } = props
  const [bends, setBends] = useState<Waypoint[] | null>(null)
  const [tip, setTip] = useState<DragPreview | null>(null)
  const data = { ...DEFAULT_EDGE_DATA, ...props.data }
  if (selected && bends) data.waypoints = bends
  const editing = useDiagramUi((state) => state.editingEdgeId === id)
  const [start, finish] = useAnchors(props)
  const sourceAnchor = selected && tip?.end === 'source' ? { ...start, ...tip.point } : start
  const targetAnchor = selected && tip?.end === 'target' ? { ...finish, ...tip.point } : finish
  const { x: sourceX, y: sourceY } = sourceAnchor
  const { x: targetX, y: targetY } = targetAnchor
  const autoRouted = data.routing === 'orthogonal' && data.waypoints.length === 0
  const box: Rect = {
    x: Math.min(sourceX, targetX) - OBSTACLE_REACH, y: Math.min(sourceY, targetY) - OBSTACLE_REACH,
    width: Math.abs(targetX - sourceX) + OBSTACLE_REACH * 2, height: Math.abs(targetY - sourceY) + OBSTACLE_REACH * 2,
  }
  // Include endpoint shapes too. The router scores the span between their exit points.
  const key = useNodesStore((state) => (autoRouted ? obstacleKey(state, box) : ''))
  const obstacles = useMemo(() => parseObstacles(key), [key])
  const points = edgePoints(data.routing, sourceAnchor, targetAnchor, data.waypoints, obstacles)
  const bezierAuto = data.routing === 'bezier' && data.waypoints.length === 0
  const [path, labelX, labelY] = bezierAuto
    ? getBezierPath({ sourceX, sourceY, targetX, targetY, sourcePosition: POSITION[sourceAnchor.side], targetPosition: POSITION[targetAnchor.side] })
    : [pathOf(data.routing, points), midpoint(points).x, midpoint(points).y]
  const color = selected ? (tip?.target ? 'var(--color-success)' : 'var(--diagram-select)') : data.color || 'var(--diagram-edge)'
  // A sequence message (between two lifeline rows, horizontal) reads with its text above the arrow.
  const isMessage = ROW_HANDLE.test(props.sourceHandleId ?? '') && ROW_HANDLE.test(props.targetHandleId ?? '') && source !== target
  const before = (end: 'start' | 'end') => {
    if (bezierAuto || points.length < 2) return stepFrom(end === 'end' ? targetAnchor : sourceAnchor)
    return end === 'end' ? points[points.length - 2] : points[1]
  }

  return (
    <>
      <BaseEdge
        id={id}
        path={path}
        interactionWidth={22}
        className={selected ? 'is-selected' : undefined}
        style={{ stroke: color, strokeWidth: data.thickness, strokeDasharray: data.dashed ? `${data.thickness * 4} ${data.thickness * 3}` : undefined }}
      />
      <Arrow tip={targetAnchor} from={before('end')} kind={data.arrowEnd} color={color} thickness={data.thickness} />
      <Arrow tip={sourceAnchor} from={before('start')} kind={data.arrowStart} color={color} thickness={data.thickness} />
      {data.flow && (
        <g className="diagram-flow" aria-hidden="true">
          {Array.from({ length: PULSES }, (_, index) => (
            <circle key={index} r={3.2} className="diagram-flow-pulse">
              {/* A negative start puts every pulse already on its way: none waits at the canvas origin. */}
              <animateMotion dur={`${PULSE_SECONDS}s`} begin={`-${(index * PULSE_SECONDS) / PULSES}s`} repeatCount="indefinite" path={path} />
            </circle>
          ))}
        </g>
      )}
      <EdgeLabelRenderer>
        <EdgeLabel id={id} label={data.label} at={{ x: labelX, y: labelY - (isMessage ? MESSAGE_LABEL_LIFT : 0) }} editing={editing} />
      </EdgeLabelRenderer>
      {selected && <EdgeControls id={id} ends={[sourceAnchor, targetAnchor]} center={{ x: labelX, y: labelY + (data.label && !isMessage ? 20 : 0) }}
        waypoints={props.data?.waypoints ?? []} setBends={setBends} setTip={setTip} />}
    </>
  )
})
