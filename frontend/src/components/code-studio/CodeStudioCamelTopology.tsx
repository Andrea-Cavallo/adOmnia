import '@xyflow/react/dist/base.css'
import './camelFlowDiagram.css'
import { createElement, memo, useEffect, useMemo, useState } from 'react'
import { Background, BackgroundVariant, Controls, Handle, MiniMap, Position, ReactFlow, ReactFlowProvider, useReactFlow, type EdgeTypes, type Node, type NodeProps, type NodeTypes } from '@xyflow/react'
import { ArrowDown, ArrowRight, Globe, Loader2, Route as RouteIcon, Users } from 'lucide-react'
import { camelTopology, camelTopologyFocus, type CamelTopologyNode } from '@/lib/code-studio/camelRoutes'
import { layoutBoxes, type CamelFlowDirection, type CamelFlowLayout } from '@/lib/code-studio/camelFlowLayout'
import { camelScheme } from '@/lib/code-studio/camelFlowGraph'
import { camelTone } from '@/lib/code-studio/camelFlowStyle'
import type { CamelIndex, CamelRoute } from '../../../bindings/github.com/Andrea-Cavallo/adOmnia/internal/languages/java/models'
import { camelToneIcon, CamelFlowEdgeView, CamelFlowMarkers, type CamelRFEdge } from './CamelFlowParts'

interface Props {
  /** Set on the Overview tab: the whole project, nothing focused. */
  overview?: CamelRoute[]
  index: CamelIndex
  route: CamelRoute
  onSelect: (key: string) => void
  onOpen: () => void
}

type Focus = 'selected' | 'near' | 'far'

interface TopologyNodeData extends Record<string, unknown> {
  item: CamelTopologyNode
  id: string
  /** Endpoint used by more than one route: the link between them is likely, not certain. */
  shared: boolean
  focus?: Focus
  onSelect: (key: string) => void
  onOpen: () => void
}
type TopologyRFNode = Node<TopologyNodeData, 'topology'>

const ROUTE_SIZE = { width: 244, height: 70 }
const PILL_SIZE = { width: 214, height: 46 }
const DIRECTION_KEY = 'adomnia.codestudio.camelTopologyDirection'
const nodeTypes: NodeTypes = { topology: memo(TopologyNodeView) }
const edgeTypes: EdgeTypes = { camel: CamelFlowEdgeView }

/**
 * The project's Camel routes as one map: routes linked through direct/seda, and the external endpoints
 * (Kafka, HTTP, JMS, SQL…) they produce to or consume from. Selecting a route flies to it and lights its
 * neighbourhood; the rest fades. Read from the sources, no running app needed.
 */
export function CodeStudioCamelTopology(props: Props) {
  return (
    <ReactFlowProvider>
      <TopologyCanvas {...props} />
    </ReactFlowProvider>
  )
}

function TopologyCanvas({ overview, index, route, onSelect, onOpen }: Props) {
  const topology = useMemo(() => camelTopology(index), [index])
  const [direction, setDirection] = useState<CamelFlowDirection>(() => (localStorage.getItem(DIRECTION_KEY) === 'DOWN' ? 'DOWN' : 'RIGHT'))
  const [layout, setLayout] = useState<{ for: unknown; value: CamelFlowLayout } | null>(null)
  const [error, setError] = useState('')
  const layoutFor = useMemo(() => ({ topology, direction }), [topology, direction])
  const focusKey = overview ? null : route.key
  const focus = useMemo(() => (focusKey ? camelTopologyFocus(topology, focusKey) : null), [topology, focusKey])

  useEffect(() => {
    let cancelled = false
    const boxes = topology.items.map((item) => ({ id: item.id, ...(item.data.kind === 'route' ? ROUTE_SIZE : PILL_SIZE) }))
    const links = topology.links.map((link, i) => ({ id: `t${i}`, source: link.from, target: link.to }))
    layoutBoxes(boxes, links, direction, false).then(
      (value) => { if (!cancelled) setLayout({ for: layoutFor, value }) },
      (reason: unknown) => { if (!cancelled) setError(reason instanceof Error ? reason.message : String(reason)) },
    )
    return () => { cancelled = true }
  }, [topology, direction, layoutFor])

  const ready = layout?.for === layoutFor ? layout.value : null
  const { nodes, edges } = useMemo(() => {
    if (!ready) return { nodes: [] as TopologyRFNode[], edges: [] as CamelRFEdge[] }
    const degree = new Map<string, number>()
    for (const { from, to } of topology.links) {
      degree.set(from, (degree.get(from) ?? 0) + 1)
      degree.set(to, (degree.get(to) ?? 0) + 1)
    }
    const focusOf = (id: string): Focus | undefined => (!focus ? undefined : id === focusKey ? 'selected' : focus.has(id) ? 'near' : 'far')
    return {
      nodes: topology.items.map((item): TopologyRFNode => ({
        id: item.id,
        type: 'topology',
        position: ready.positions.get(item.id) ?? { x: 0, y: 0 },
        data: { item: item.data, id: item.id, shared: item.data.kind === 'endpoint' && (degree.get(item.id) ?? 0) > 1, focus: focusOf(item.id), onSelect, onOpen },
      })),
      edges: topology.links.map((link, i): CamelRFEdge => ({
        id: `t${i}`,
        source: link.from,
        target: link.to,
        type: 'camel',
        data: {
          points: ready.routes.get(`t${i}`) ?? [],
          role: 'next',
          label: link.value > 1 ? `×${link.value}` : undefined,
          choosable: false,
          highlighted: !!focus && focus.has(link.from) && focus.has(link.to),
          dimmed: !!focus && !(focus.has(link.from) && focus.has(link.to)),
        },
      })),
    }
  }, [ready, topology, focus, focusKey, onSelect, onOpen])

  const changeDirection = (next: CamelFlowDirection) => {
    localStorage.setItem(DIRECTION_KEY, next)
    setDirection(next)
  }
  const routeCount = topology.items.filter((item) => item.data.kind === 'route').length
  const endpointCount = topology.items.length - routeCount

  return (
    <div className="camel-map camel-topology">
      <header className="camel-heading">
        <h3>{overview ? 'Project overview' : 'Route topology'}</h3>
        <span>{routeCount} routes · {endpointCount} endpoints{overview ? ' · click a route to focus it' : ` · ${route.id} and what it talks to`}</span>
      </header>
      <div className="camel-diagram">
        <CamelFlowMarkers />
        <div className="camel-diagram-toolbar" role="toolbar" aria-label="Topology">
          <span className="camel-topo-legend">
            {(['http', 'messaging', 'data', 'file', 'internal'] as const).map((tone) => (
              <span key={tone} data-tone={tone}>{createElement(camelToneIcon(tone), { size: 11, 'aria-hidden': true })}{tone}</span>
            ))}
          </span>
          {!overview && <button type="button" onClick={onOpen} className="camel-tool camel-tool-primary ml-2">Open {route.id} flow<ArrowRight size={13} /></button>}
          <span className="camel-tool-group ml-auto" role="radiogroup" aria-label="Direction">
            <button type="button" role="radio" aria-checked={direction === 'RIGHT'} onClick={() => changeDirection('RIGHT')} className="camel-tool" title="Left to right"><ArrowRight size={13} /></button>
            <button type="button" role="radio" aria-checked={direction === 'DOWN'} onClick={() => changeDirection('DOWN')} className="camel-tool" title="Top to bottom"><ArrowDown size={13} /></button>
          </span>
        </div>
        {error && <p className="camel-diagram-status text-danger">Layout failed: {error}</p>}
        {!ready && !error && <p className="camel-diagram-status"><Loader2 size={14} className="animate-spin" />Laying out {topology.items.length} nodes…</p>}
        {ready && (
          <ReactFlow<TopologyRFNode, CamelRFEdge> nodes={nodes} edges={edges} nodeTypes={nodeTypes} edgeTypes={edgeTypes}
            nodesDraggable={false} nodesConnectable={false} elementsSelectable={false} edgesFocusable={false}
            fitView fitViewOptions={{ padding: 0.12, maxZoom: 1 }} minZoom={0.1} maxZoom={2}
            proOptions={{ hideAttribution: true }} panOnScroll zoomOnDoubleClick={false}>
            <FlyToFocus focus={focus} layoutFor={layoutFor} />
            <Background variant={BackgroundVariant.Dots} gap={20} size={1} className="camel-diagram-bg" />
            <Controls showInteractive={false} className="camel-diagram-controls" />
            {topology.items.length > 12 && <MiniMap pannable zoomable className="camel-diagram-minimap" nodeBorderRadius={8} />}
          </ReactFlow>
        )}
      </div>
    </div>
  )
}

/** Moves the camera to the selected route's neighbourhood, or to the whole map on the Overview tab. */
function FlyToFocus({ focus, layoutFor }: { focus: Set<string> | null; layoutFor: unknown }) {
  const { fitView } = useReactFlow()
  useEffect(() => {
    const frame = requestAnimationFrame(() => {
      void fitView(focus
        ? { nodes: [...focus].map((id) => ({ id })), padding: 0.25, maxZoom: 1.05, duration: 420 }
        : { padding: 0.12, maxZoom: 1, duration: 300 })
    })
    return () => cancelAnimationFrame(frame)
  }, [focus, layoutFor, fitView])
  return null
}

const HIDDEN_HANDLE = { opacity: 0, pointerEvents: 'none' } as const

function TopologyNodeView({ data }: NodeProps<TopologyRFNode>) {
  const { item, id, shared, focus, onSelect, onOpen } = data
  const handles = (
    <>
      <Handle type="target" position={Position.Left} isConnectable={false} style={HIDDEN_HANDLE} />
      <Handle type="source" position={Position.Right} isConnectable={false} style={HIDDEN_HANDLE} />
    </>
  )
  if (item.kind === 'route' && item.route) {
    const routeKey = item.route.key
    return (
      <div className="camel-node camel-topo-route" data-tone="http" data-focus={focus}>
        {handles}
        <button type="button" className="camel-node-body nodrag" onClick={() => (focus === 'selected' ? onOpen() : onSelect(routeKey))}
          title={focus === 'selected' ? `Open the ${item.label} flow` : `Focus ${item.label}`}>
          <span className="camel-node-icon"><RouteIcon size={17} aria-hidden="true" /></span>
          <span className="camel-node-text">
            <span className="camel-node-kicker">route · {item.route.steps.length} {item.route.steps.length === 1 ? 'step' : 'steps'}</span>
            <code className="camel-node-detail">{item.label}</code>
            <span className="camel-topo-sub">{item.detail}</span>
          </span>
        </button>
      </div>
    )
  }
  const scheme = item.kind === 'rest' ? 'rest' : camelScheme(item.label)
  const tone = camelTone({ kind: 'send', scheme })
  const Icon = item.kind === 'rest' ? Globe : camelToneIcon(tone)
  const name = item.kind === 'rest' ? item.label : item.label.slice((scheme?.length ?? -1) + 1).replace(/^\/\//, '') || item.label
  return (
    <div className="camel-topo-pill" data-tone={tone} data-focus={focus} title={`${item.label}${shared ? '\nShared by several routes: check they run against the same broker/environment' : ''}`} data-id={id}>
      {handles}
      <span className="camel-topo-pill-icon">{createElement(Icon, { size: 14, 'aria-hidden': true })}</span>
      <span className="camel-node-text">
        <span className="camel-node-kicker">{item.kind === 'rest' ? 'rest dsl' : scheme}</span>
        <code className="camel-node-detail">{name}</code>
      </span>
      {shared && <span className="camel-topo-shared" aria-label="Shared endpoint"><Users size={11} /></span>}
    </div>
  )
}
