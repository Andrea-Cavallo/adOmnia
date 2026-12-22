import type { ElkNode, ElkExtendedEdge } from 'elkjs/lib/elk-api'
import { elk } from '@/lib/diagrams/layout'
import type { CamelFlowGraph, CamelFlowNode } from './camelFlowGraph'

export type CamelFlowDirection = 'RIGHT' | 'DOWN'
export interface Point { x: number; y: number }

export interface CamelFlowLayout {
  positions: Map<string, Point>
  /** Orthogonal route of each edge, from ELK: start, bends, end. */
  routes: Map<string, Point[]>
}

export const CAMEL_NODE_SIZE = { width: 232, height: 66 }
export const CAMEL_END_SIZE = { width: 44, height: 44 }

export function camelNodeSize(node: Pick<CamelFlowNode, 'kind'>): { width: number; height: number } {
  return node.kind === 'end' ? CAMEL_END_SIZE : CAMEL_NODE_SIZE
}

export interface LayoutBox { id: string; width: number; height: number }
export interface LayoutLink { id: string; source: string; target: string }

/** The ELK input: layered, orthogonal edges, steps kept in the order they are written. */
export function camelElkGraph(graph: CamelFlowGraph, direction: CamelFlowDirection): ElkNode {
  return elkLayered(graph.nodes.map((node) => ({ id: node.id, ...camelNodeSize(node) })), graph.edges, direction)
}

/** Any boxes-and-arrows graph laid out the way the route diagrams are (the topology map uses it too). */
/**
 * `keepOrder`: a route's steps stay in the order they are written. Off for the topology map, where the
 * declaration order means nothing and edges must flow producer → consumer.
 */
export function elkLayered(boxes: LayoutBox[], links: LayoutLink[], direction: CamelFlowDirection, keepOrder = true): ElkNode {
  const order: Record<string, string> = keepOrder
    ? { 'elk.layered.considerModelOrder.strategy': 'NODES_AND_EDGES', 'elk.layered.cycleBreaking.strategy': 'MODEL_ORDER' }
    : {}
  return {
    id: 'root',
    layoutOptions: {
      'elk.algorithm': 'layered',
      'elk.direction': direction,
      'elk.edgeRouting': 'ORTHOGONAL',
      'elk.spacing.nodeNode': '34',
      'elk.spacing.edgeNode': '22',
      'elk.spacing.edgeEdge': '14',
      'elk.layered.spacing.nodeNodeBetweenLayers': '62',
      'elk.layered.spacing.edgeNodeBetweenLayers': '24',
      'elk.layered.nodePlacement.strategy': 'BRANDES_KOEPF',
      ...order,
    },
    children: boxes,
    edges: links.map((edge) => ({ id: edge.id, sources: [edge.source], targets: [edge.target] })),
  }
}

export async function layoutBoxes(boxes: LayoutBox[], links: LayoutLink[], direction: CamelFlowDirection, keepOrder = true): Promise<CamelFlowLayout> {
  const engine = await elk()
  return camelLayoutFromElk(await engine.layout(elkLayered(boxes, links, direction, keepOrder)))
}

export function camelLayoutFromElk(result: ElkNode): CamelFlowLayout {
  const positions = new Map((result.children ?? []).map((child) => [child.id, { x: child.x ?? 0, y: child.y ?? 0 }]))
  const routes = new Map<string, Point[]>()
  for (const edge of (result.edges ?? []) as ElkExtendedEdge[]) {
    const section = edge.sections?.[0]
    if (section) routes.set(edge.id, [section.startPoint, ...(section.bendPoints ?? []), section.endPoint])
  }
  return { positions, routes }
}

export async function layoutCamelFlow(graph: CamelFlowGraph, direction: CamelFlowDirection): Promise<CamelFlowLayout> {
  const engine = await elk()
  return camelLayoutFromElk(await engine.layout(camelElkGraph(graph, direction)))
}

/** Polyline helpers for the edges: total length and the point at a given distance along it. */
export function polylineLength(points: Point[]): number {
  let total = 0
  for (let i = 1; i < points.length; i++) total += Math.hypot(points[i].x - points[i - 1].x, points[i].y - points[i - 1].y)
  return total
}

export function pointAlong(points: Point[], distance: number): Point {
  let left = distance
  for (let i = 1; i < points.length; i++) {
    const a = points[i - 1]
    const b = points[i]
    const segment = Math.hypot(b.x - a.x, b.y - a.y)
    if (left <= segment && segment > 0) return { x: a.x + ((b.x - a.x) * left) / segment, y: a.y + ((b.y - a.y) * left) / segment }
    left -= segment
  }
  return points[points.length - 1] ?? { x: 0, y: 0 }
}

/** SVG path through the points with softly rounded corners. */
export function roundedPath(points: Point[], radius = 10): string {
  if (points.length < 2) return ''
  let path = `M${points[0].x},${points[0].y}`
  for (let i = 1; i < points.length - 1; i++) {
    const prev = points[i - 1]
    const corner = points[i]
    const next = points[i + 1]
    const r = Math.min(radius, Math.hypot(corner.x - prev.x, corner.y - prev.y) / 2, Math.hypot(next.x - corner.x, next.y - corner.y) / 2)
    const inPoint = pointAlong([corner, prev], r)
    const outPoint = pointAlong([corner, next], r)
    path += ` L${inPoint.x},${inPoint.y} Q${corner.x},${corner.y} ${outPoint.x},${outPoint.y}`
  }
  const last = points[points.length - 1]
  return `${path} L${last.x},${last.y}`
}
