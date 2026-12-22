import type { CamelFlowGraph, CamelFlowNode } from './camelFlowGraph'

const formats = new Set(['json', 'xml', 'jacksonXml', 'jaxb', 'csv', 'yaml', 'protobuf', 'avro', 'bindy', 'base64', 'zipFile', 'gzipDeflater'])

/** Collapse only one-in/one-out steps. Never redirect a branch, join, or loop through a different path. */
export function summarizeFlow(graph: CamelFlowGraph): CamelFlowGraph {
  const edges = graph.edges.map(e => ({ ...e }))
  const nodes: CamelFlowNode[] = []
  const byId = new Map<string, CamelFlowNode>()
  const removed = new Set<string>()
  const incoming = new Map<string, typeof edges>()
  const outgoing = new Map<string, typeof edges>()
  for (const edge of edges) {
    if (!incoming.has(edge.target)) incoming.set(edge.target, [])
    if (!outgoing.has(edge.source)) outgoing.set(edge.source, [])
    incoming.get(edge.target)!.push(edge)
    outgoing.get(edge.source)!.push(edge)
  }
  for (const original of graph.nodes) {
    const node = { ...original }
    const before = incoming.get(node.id) ?? []
    const after = outgoing.get(node.id) ?? []
    const prev = before.length === 1 ? byId.get(before[0].source) : undefined
    if (prev && node.kind === 'step' && after.length === 1 && after[0].role === 'next') {
      const format = formats.has(node.title) && ['unmarshal','marshal'].includes(prev.title) &&
        !prev.detail && prev.stepIndex !== undefined && node.stepIndex === prev.stepIndex + 1
      if (format || node.title === 'log') {
        prev.related = [...(prev.related ?? []), original]
        if (format) {
          const type = node.detail.match(/([\w.$]+)\.class\b/)?.[1]
          const codec = node.title === 'json' ? 'JSON' : node.title
          prev.caption = prev.title === 'unmarshal' ? 'Decode ' + codec : 'Encode ' + codec
          prev.detail = type || node.detail.replace(/^JsonLibrary\./, '') || codec
        }
        before[0].target = after[0].target
        const next = incoming.get(after[0].target)!
        next[next.indexOf(after[0])] = before[0]
        removed.add(after[0].id)
        continue
      }
    }
    nodes.push(node)
    byId.set(node.id, node)
  }
  return { nodes, edges: edges.filter(e => !removed.has(e.id)) }
}

export function stepCaption(node: CamelFlowNode) {
  if (node.caption) return node.caption
  const names: Record<string,string> = {
    from: 'Receive', to: 'Send', toD: 'Send dynamically', filter: 'Continue if',
    bean: 'Call bean', process: 'Run processor', setHeader: 'Set header', setBody: 'Set body',
    choice: 'Choose path', split: 'Split message', marshal: 'Encode', unmarshal: 'Decode',
  }
  return Object.prototype.hasOwnProperty.call(names, node.title) ? names[node.title] : node.title
}
