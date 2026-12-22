import '@xyflow/react/dist/base.css'
import './camelFlowDiagram.css'
import { useEffect, useMemo, useState } from 'react'
import { Background, BackgroundVariant, Controls, MiniMap, ReactFlow, ReactFlowProvider, useReactFlow, type EdgeTypes, type NodeTypes } from '@xyflow/react'
import { ArrowDown, ArrowRight, Loader2, Pause, Play, RotateCcw, StepForward } from 'lucide-react'
import { summarizeFlow, stepCaption } from '@/lib/code-studio/camelFlowSummary'
import { camelFlowGraph, type CamelFlowGraph } from '@/lib/code-studio/camelFlowGraph'
import { layoutCamelFlow, type CamelFlowDirection, type CamelFlowLayout } from '@/lib/code-studio/camelFlowLayout'
import { camelTone } from '@/lib/code-studio/camelFlowStyle'
import type { CamelRoute } from '../../../bindings/github.com/Andrea-Cavallo/adOmnia/internal/languages/java/models'
import { CamelFlowEdgeView, CamelFlowMarkers, CamelFlowNodeView, type CamelRFEdge, type CamelRFNode } from './CamelFlowParts'
import { CAMEL_FLOW_SPEEDS, CamelFlowPlayContext, useCamelFlowPlayer, type CamelFlowPlayer } from './camelFlowPlayer'

const nodeTypes: NodeTypes = { camel: CamelFlowNodeView }
const edgeTypes: EdgeTypes = { camel: CamelFlowEdgeView }
const DIRECTION_KEY = 'adomnia.codestudio.camelFlowDirection'
/** Past this many steps the minimap earns its place. */
const MINIMAP_FROM = 14

interface Props {
  route: CamelRoute
  calleesByStep: ReadonlyMap<number, CamelRoute>
  onSelect: (routeKey: string) => void
  onReveal: (file: string, line: number, column: number) => void
}

/** Top to bottom by default: it reads like the source and suits the wide modal better than a long strip. */
function storedDirection(): CamelFlowDirection {
  return localStorage.getItem(DIRECTION_KEY) === 'RIGHT' ? 'RIGHT' : 'DOWN'
}

/** Below this zoom the card text is unreadable: show the start of the route instead of all of it. */
const READABLE_ZOOM = 0.9
const FIT = { padding: 0.14, maxZoom: 1.1, duration: 240 }

/**
 * A Camel route as an animated diagram, read from the source: branches, loops and the endpoints each step
 * talks to, laid out by ELK. "Play" sends a simulated message along the route; a branch label picks the
 * path it takes. Clicking a step opens its details, the chip under a `to` opens the route it calls.
 */
export function CamelFlowDiagram(props: Props) {
  return (
    <ReactFlowProvider>
      <CamelFlowCanvas key={props.route.key} {...props} />
    </ReactFlowProvider>
  )
}

function CamelFlowCanvas({ route, calleesByStep, onSelect, onReveal }: Props) {
  const [full, setFull] = useState(false)
  const [inspected, inspect] = useState('')
  const raw = useMemo(() => camelFlowGraph(route), [route])
  const graph = useMemo(() => full ? raw : summarizeFlow(raw), [raw, full])
  const selected = graph.nodes.find(n => n.id === inspected)
  const source = raw.nodes.find(n => n.id === inspected)
  const logs = raw.nodes.filter(n => n.title === 'log').length
  const [direction, setDirection] = useState(storedDirection)
  const [layout, setLayout] = useState<{ for: string; value: CamelFlowLayout } | null>(null)
  const [error, setError] = useState('')
  const layoutKey = `${route.key}:${direction}:${graph.nodes.length}:${graph.edges.length}`
  const player = useCamelFlowPlayer(graph)

  useEffect(() => {
    let cancelled = false
    layoutCamelFlow(graph, direction).then(
      (value) => { if (!cancelled) setLayout({ for: layoutKey, value }) },
      (reason: unknown) => { if (!cancelled) setError(reason instanceof Error ? reason.message : String(reason)) },
    )
    return () => { cancelled = true }
  }, [graph, direction, layoutKey])

  const ready = layout?.for === layoutKey ? layout.value : null
  const { nodes, edges } = useMemo(
    () => (ready ? toReactFlow(graph, ready, calleesByStep, onSelect, inspected, inspect) : { nodes: [], edges: [] }),
    [ready, graph, calleesByStep, onSelect, inspected],
  )

  const changeDirection = (next: CamelFlowDirection) => {
    localStorage.setItem(DIRECTION_KEY, next)
    setDirection(next)
  }

  return (
    <CamelFlowPlayContext.Provider value={player}>
      <div className="camel-diagram" data-playing={player.playing || undefined}>
        <CamelFlowMarkers />
        <CamelFlowToolbar player={player} direction={direction} onDirection={changeDirection} />
        <div className="camel-reading">
          <button type="button" className="camel-tool" aria-pressed={!full} onClick={() => { player.reset(); inspect(''); setFull(false) }}>Flow</button>
          <button type="button" className="camel-tool" aria-pressed={full} onClick={() => { player.reset(); inspect(''); setFull(true) }}>All steps · {logs} logs</button>
          <span>{graph.nodes.length - 2} steps · Select a step to inspect it</span>
        </div>
        {error && <p className="camel-diagram-status text-danger">Layout failed: {error}</p>}
        {!ready && !error && <p className="camel-diagram-status"><Loader2 size={14} className="animate-spin" />Laying out {graph.nodes.length} nodes…</p>}
        {ready && (
          <ReactFlow<CamelRFNode, CamelRFEdge> nodes={nodes} edges={edges} nodeTypes={nodeTypes} edgeTypes={edgeTypes}
            onPaneClick={() => inspect('')} nodesDraggable={false} nodesConnectable={false} elementsSelectable={false} edgesFocusable={false}
            fitView fitViewOptions={{ padding: 0.16, maxZoom: 1.1 }} minZoom={0.2} maxZoom={2}
            proOptions={{ hideAttribution: true }} panOnScroll zoomOnDoubleClick={false}>
            <FitOnLayout layoutKey={layoutKey} firstNodes={graph.nodes.slice(0, 3).map((node) => node.id)} />
            <FollowMessage nodeId={player.playing ? player.activeNode : null} />
            <Background variant={BackgroundVariant.Dots} gap={20} size={1} className="camel-diagram-bg" />
            <Controls showInteractive={false} className="camel-diagram-controls" />
            {graph.nodes.length > MINIMAP_FROM && <MiniMap pannable zoomable className="camel-diagram-minimap" nodeBorderRadius={8} />}
          </ReactFlow>
        )}
        {selected && source && <aside className="camel-inspector" aria-label="Step details">
          <header><strong>{stepCaption(selected)}</strong>
            <span>{route.file.split(/[\\/]/).pop()} · L{source.line}</span>
            <button type="button" className="camel-tool ml-auto" onClick={() => inspect('')}>Close</button>
          </header>
          {[source, ...(selected.related ?? [])].map(part => <div key={part.id}>
            <code>{part.title}({part.detail})</code>
            <button type="button" className="camel-tool" onClick={() => onReveal(route.file, part.line, part.column)}>Open L{part.line}</button>
          </div>)}
          {graph.edges.filter(e => e.source === inspected && e.label).map(edge => {
            const next = graph.nodes.find(n => n.id === edge.target)
            return next && <div key={edge.id}><span>{edge.label} → {stepCaption(next)} {next.detail}</span></div>
          })}
        </aside>}
      </div>
    </CamelFlowPlayContext.Provider>
  )
}

/**
 * Fits the route when it is laid out (and when the direction changes). A route too long to read whole
 * opens on its first steps instead; the minimap and "fit view" still show all of it.
 */
function FitOnLayout({ layoutKey, firstNodes }: { layoutKey: string; firstNodes: string[] }) {
  const { fitView, getViewport } = useReactFlow()
  const first = firstNodes.join(',')
  useEffect(() => {
    const frame = requestAnimationFrame(() => {
      void fitView({ ...FIT, duration: 0 }).then(() => {
        if (getViewport().zoom < READABLE_ZOOM) void fitView({ ...FIT, nodes: first.split(',').map((id) => ({ id })), minZoom: 0.9, maxZoom: 1 })
      })
    })
    return () => cancelAnimationFrame(frame)
  }, [layoutKey, first, fitView, getViewport])
  return null
}

/** During "Play", keeps the step the message reached on screen: pans only when it would leave the view. */
function FollowMessage({ nodeId }: { nodeId: string | null }) {
  const { getInternalNode, getViewport, setCenter } = useReactFlow()
  useEffect(() => {
    if (!nodeId) return
    const node = getInternalNode(nodeId)
    const pane = document.querySelector('.camel-diagram .react-flow')?.getBoundingClientRect()
    if (!node || !pane) return
    const { x, y, zoom } = getViewport()
    const width = node.measured.width ?? 0
    const height = node.measured.height ?? 0
    const left = node.internals.positionAbsolute.x * zoom + x
    const top = node.internals.positionAbsolute.y * zoom + y
    const margin = 60
    if (left > margin && top > margin && left + width * zoom < pane.width - margin && top + height * zoom < pane.height - margin) return
    void setCenter(node.internals.positionAbsolute.x + width / 2, node.internals.positionAbsolute.y + height / 2, { zoom, duration: 380 })
  }, [nodeId, getInternalNode, getViewport, setCenter])
  return null
}

function toReactFlow(
  graph: CamelFlowGraph, layout: CamelFlowLayout, calleesByStep: ReadonlyMap<number, CamelRoute>,
  onSelect: (key: string) => void, inspected: string, inspect: (id: string) => void,
): { nodes: CamelRFNode[]; edges: CamelRFEdge[] } {
  const branching = new Set(graph.nodes.filter((node) => node.kind === 'decision').map((node) => node.id))
  const nodes: CamelRFNode[] = graph.nodes.map((node) => {
    const callee = node.stepIndex === undefined ? undefined : calleesByStep.get(node.stepIndex)
    return {
      id: node.id,
      type: 'camel',
      position: layout.positions.get(node.id) ?? { x: 0, y: 0 },
      data: { node, tone: camelTone(node), callee: callee && { key: callee.key, id: callee.id }, inspect, inspected: inspected === node.id, onFollow: onSelect },
    }
  })
  const edges: CamelRFEdge[] = graph.edges.map((edge) => ({
    id: edge.id,
    source: edge.source,
    target: edge.target,
    type: 'camel',
    data: { points: layout.routes.get(edge.id) ?? [], role: edge.role, label: edge.label, choosable: branching.has(edge.source) && edge.role !== 'next' },
  }))
  return { nodes, edges }
}

interface ToolbarProps {
  player: CamelFlowPlayer
  direction: CamelFlowDirection
  onDirection: (direction: CamelFlowDirection) => void
}

function CamelFlowToolbar({ player, direction, onDirection }: ToolbarProps) {
  const done = player.position >= player.path.length && player.path.length > 0
  const branching = player.path.some((edge) => edge.label && edge.role !== 'exit' && edge.role !== 'body')
  return (
    <div className="camel-diagram-toolbar" role="toolbar" aria-label="Route simulation">
      {player.playing
        ? <button type="button" onClick={player.pause} className="camel-tool camel-tool-primary"><Pause size={13} />Pause</button>
        : <button type="button" onClick={player.play} className="camel-tool camel-tool-primary"><Play size={13} />{done ? 'Replay' : player.position > 0 ? 'Resume' : 'Play'}</button>}
      <button type="button" onClick={player.step} className="camel-tool" title="One step"><StepForward size={13} /></button>
      <button type="button" onClick={player.reset} className="camel-tool" title="Reset" disabled={player.position === 0 && !player.playing}><RotateCcw size={13} /></button>
      <span className="camel-tool-group" role="radiogroup" aria-label="Speed">
        {CAMEL_FLOW_SPEEDS.map((speed) => (
          <button key={speed} type="button" role="radio" aria-checked={player.speed === speed} onClick={() => player.setSpeed(speed)} className="camel-tool">{speed}×</button>
        ))}
      </span>
      <span className="camel-tool-progress" aria-live="polite">
        {player.position}/{player.path.length} hops{branching && ' · click a branch label to send the message there'}
      </span>
      <span className="camel-tool-group ml-auto" role="radiogroup" aria-label="Direction">
        <button type="button" role="radio" aria-checked={direction === 'RIGHT'} onClick={() => onDirection('RIGHT')} className="camel-tool" title="Left to right"><ArrowRight size={13} /></button>
        <button type="button" role="radio" aria-checked={direction === 'DOWN'} onClick={() => onDirection('DOWN')} className="camel-tool" title="Top to bottom"><ArrowDown size={13} /></button>
      </span>
    </div>
  )
}
