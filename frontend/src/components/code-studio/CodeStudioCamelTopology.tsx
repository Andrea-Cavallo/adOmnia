import { useMemo } from 'react'
import { layoutLayered, type LayeredBox } from '@/lib/layeredGraph'
import { camelTopology, type CamelTopologyNode } from '@/lib/code-studio/camelRoutes'
import type { CamelIndex } from '../../../bindings/github.com/Andrea-Cavallo/adOmnia/internal/languages/java/models'

const BOX: LayeredBox = { width: 176, height: 38, gapX: 18, gapY: 46, padding: 14 }

function nodeTone(node: CamelTopologyNode): string {
  if (node.kind === 'route') return 'border-border-2 bg-surface-2 hover:border-accent'
  if (node.kind === 'rest') return 'border-success/50 bg-success/10'
  return 'border-dashed border-accent/50 bg-accent/5'
}

/**
 * Topologia del progetto: ingressi (REST DSL, endpoint esterni) sopra, route al centro, uscite sotto. Le frecce tra route
 * sono link certi (direct, seda); un endpoint esterno condiviso (stesso topic) è solo un indizio, e resta un nodo a sé.
 */
export function CodeStudioCamelTopology({ index, onSelect }: { index: CamelIndex; onSelect: (routeKey: string) => void }) {
  const layout = useMemo(() => {
    const { items, links } = camelTopology(index)
    return layoutLayered(items, links, BOX)
  }, [index])
  if (!layout.nodes.length) return <p className="px-4 py-3 text-[11px] text-text-3">No route to draw.</p>
  return (
    <div className="min-h-0 flex-1 overflow-auto">
      <svg width={layout.width} height={layout.height} className="block" role="img" aria-label="Camel route topology">
        <defs>
          <marker id="camel-arrow" viewBox="0 0 8 8" refX="7" refY="4" markerWidth="7" markerHeight="7" markerUnits="userSpaceOnUse" orient="auto"><path d="M0,0 L8,4 L0,8 z" fill="var(--color-text-4)" /></marker>
        </defs>
        {layout.edges.map((edge) => {
          const x1 = edge.from.x + BOX.width / 2
          const y1 = edge.back ? edge.from.y : edge.from.y + BOX.height
          const x2 = edge.to.x + BOX.width / 2
          const y2 = edge.back ? edge.to.y + BOX.height : edge.to.y
          const certain = edge.from.data.kind === 'route' && edge.to.data.kind === 'route'
          return <path key={`${edge.from.id}>${edge.to.id}`} d={`M${x1},${y1} C${x1},${(y1 + y2) / 2} ${x2},${(y1 + y2) / 2} ${x2},${y2}`} fill="none" stroke="var(--color-text-4)" strokeWidth={1.2} strokeDasharray={certain ? undefined : '4 3'} opacity={0.75} markerEnd="url(#camel-arrow)" />
        })}
        {layout.nodes.map((placed) => {
          const node = placed.data
          const route = node.route
          return (
            <foreignObject key={placed.id} x={placed.x} y={placed.y} width={BOX.width} height={BOX.height}>
              <button
                type="button"
                disabled={!route}
                title={route ? `${route.from}\n${route.file}:${route.line}\nClick: open the route flow` : node.label}
                onClick={() => route && onSelect(route.key)}
                className={`flex h-full w-full flex-col justify-center rounded-md border px-2 text-left disabled:cursor-default ${nodeTone(node)}`}
              >
                <span className="truncate font-mono text-[11px] text-text-1">{node.label}</span>
                <span className="truncate text-[9.5px] uppercase tracking-wide text-text-4">{node.detail}</span>
              </button>
            </foreignObject>
          )
        })}
      </svg>
    </div>
  )
}
