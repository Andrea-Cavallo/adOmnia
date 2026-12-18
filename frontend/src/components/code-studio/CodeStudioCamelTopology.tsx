import './codeStudioNetwork.css'
import { useMemo } from 'react'
import { ArrowRight, Globe, Route, Radio } from 'lucide-react'
import { camelTopology } from '@/lib/code-studio/camelRoutes'
import type { CamelIndex, CamelRoute } from '../../../bindings/github.com/Andrea-Cavallo/adOmnia/internal/languages/java/models'

interface Props {
  overview?: CamelRoute[]
  index: CamelIndex
  route: CamelRoute
  onSelect: (key: string) => void
  onOpen: () => void
}

export function CodeStudioCamelTopology({ overview, index, route, onSelect, onOpen }: Props) {
  const { nodes, links } = useMemo(() => {
    const graph = camelTopology(index)
    return { nodes: new Map(graph.items.map(item => [item.id, item.data])), links: graph.links }
  }, [index])

  if (overview) {
    const incoming = new Map<string, string[]>()
    const outgoing = new Map<string, string[]>()
    for (const { from, to } of links) {
      const first = nodes.get(from)
      const last = nodes.get(to)
      if (!first || !last) continue
      incoming.set(to, [...incoming.get(to) ?? [], first.label])
      outgoing.set(from, [...outgoing.get(from) ?? [], last.label])
    }
    return (
      <div className="camel-map">
        <header className="camel-heading"><h3>Project overview</h3><span>{overview.length} routes · Select a row to trace connections</span></header>
        {overview.map(item => (
          <button type="button" className="camel-summary" key={item.key} onClick={() => onSelect(item.key)}>
            <code>{incoming.get(item.key)?.join(' · ') ?? item.from}</code>
            <ArrowRight size={16} />
            <strong>{item.id}<small>{item.module}</small></strong>
            <ArrowRight size={16} />
            <code>{outgoing.get(item.key)?.join(' · ') ?? 'No static destination'}</code>
          </button>
        ))}
      </div>
    )
  }

  function lane(incoming: boolean) {
    const source = incoming ? 'to' : 'from'
    const target = incoming ? 'from' : 'to'
    const edges = links.filter(edge => edge[source] === route.key)
    return (
      <div className="cs-lane">
        <h4>{incoming ? 'Inputs' : 'Outputs'}</h4>
        {edges.map(edge => {
          const id = edge[target]
          const node = nodes.get(id)
          if (!node) return null
          const Icon = node.route ? Route : node.kind === 'rest' ? Globe : Radio
          const peers = node.kind === 'endpoint'
            ? links.filter(link => link[source] === id && link[target] !== route.key)
              .map(link => nodes.get(link[target])?.route) : []
          return (
            <article key={id} data-kind={node.kind}>
              <span><Icon size={15} />{node.kind === 'endpoint' ? 'Endpoint' : node.detail}{edge.value > 1 && ` × ${edge.value}`}</span>
              {node.route
                ? <button type="button" onClick={() => onSelect(id)}>{node.label} <ArrowRight size={14} /></button>
                : <code>{node.label}</code>}
              {node.route && <small>{node.route.from}</small>}
              {peers.some(Boolean) && <small>Shared endpoint · verify environment</small>}
              {peers.map(peer => peer && <button type="button" key={peer.key} onClick={() => onSelect(peer.key)}>
                {peer.module} / {peer.id} <ArrowRight size={14} />
              </button>)}
            </article>
          )
        })}
        {!edges.length && <article><span>{incoming ? 'Consumer' : 'No static destination'}</span>
          {incoming && <code>{route.from}</code>}
        </article>}
      </div>
    )
  }

  return (
    <div className="camel-map">
      <header className="camel-heading"><h3>Route topology</h3><span>{route.module} · {route.dsl}</span></header>
      <div className="cs-network">
        {lane(true)}
        <div className="cs-lane">
          <h4>Selected route</h4>
          <article data-kind="focus">
            <span><Route size={16} />{route.steps.length} steps</span>
            <code>{route.id}</code>
            <small>{route.from}</small>
            <button type="button" onClick={onOpen}>Open flow <ArrowRight size={14} /></button>
          </article>
        </div>
        {lane(false)}
      </div>
    </div>
  )
}
