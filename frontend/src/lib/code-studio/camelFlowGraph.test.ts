import { summarizeFlow } from './camelFlowSummary'
import { describe, expect, it } from 'vitest'
import { camelFlowGraph, camelFlowWalk, type CamelFlowGraph } from './camelFlowGraph'
import type { CamelRoute, CamelStep } from '../../../bindings/github.com/Andrea-Cavallo/adOmnia/internal/languages/java/models'

const step = (kind: string, depth: number, extra: Partial<CamelStep> = {}): CamelStep => ({ kind, depth, line: 1, column: 1, ...extra })
const route = (steps: CamelStep[], from = 'kafka:orders'): CamelRoute =>
  ({ key: 'r', id: 'orders', module: '.', dsl: 'java', from, steps, file: 'R.java', line: 1, column: 1 })

const edgesOf = (graph: CamelFlowGraph) => graph.edges.map((edge) => `${edge.source}>${edge.target}${edge.label ? `:${edge.label}` : ''}`)

describe('camelFlowGraph', () => {
  it('chains a linear route from the consumer to the end', () => {
    const graph = camelFlowGraph(route([step('log', 0), step('to', 0, { uri: 'sql:insert into t' })]))
    expect(graph.nodes.map((node) => node.kind)).toEqual(['start', 'step', 'send', 'end'])
    expect(edgesOf(graph)).toEqual(['start>s0', 's0>s1', 's1>end'])
    expect(graph.nodes[0].scheme).toBe('kafka')
    expect(graph.nodes[2].scheme).toBe('sql')
  })

  it('fans a choice out into its branches and joins them on the next step', () => {
    const graph = camelFlowGraph(route([
      step('choice', 0),
      step('when', 1, { label: '${header.vip}' }), step('to', 2, { uri: 'direct:vip' }),
      step('otherwise', 1), step('log', 2),
      step('to', 0, { uri: 'kafka:done' }),
    ]))
    expect(graph.nodes.find((node) => node.id === 's0')).toMatchObject({ kind: 'decision', detail: '2 branches' })
    expect(edgesOf(graph)).toEqual(['start>s0', 's0>s2:${header.vip}', 's0>s4:otherwise', 's2>s5', 's4>s5', 's5>end'])
  })

  it('adds the implicit pass-through when a choice has no otherwise', () => {
    const graph = camelFlowGraph(route([step('choice', 0), step('when', 1, { label: 'a' }), step('log', 2)]))
    const bypass = graph.edges.find((edge) => edge.role === 'bypass')
    expect(bypass).toMatchObject({ source: 's0', target: 'end', label: 'otherwise' })
  })

  it('draws split as a loop: body, back edge, then the exit', () => {
    const graph = camelFlowGraph(route([step('split', 0, { label: 'body()' }), step('to', 1, { uri: 'direct:item' }), step('log', 0)]))
    expect(graph.edges.map((edge) => edge.role)).toEqual(['next', 'body', 'back', 'exit', 'next'])
    expect(edgesOf(graph)).toContain('s1>s0')
    expect(edgesOf(graph)).toContain('s0>s2:after split')
  })

  it('routes doCatch as an error branch and doFinally after both paths', () => {
    const graph = camelFlowGraph(route([
      step('doTry', 0), step('to', 1, { uri: 'http:api' }),
      step('doCatch', 1, { label: 'IOException.class' }), step('log', 2),
      step('doFinally', 1), step('setHeader', 2),
    ]))
    expect(graph.edges.find((edge) => edge.role === 'error')).toMatchObject({ source: 's0', target: 's3' })
    expect(edgesOf(graph)).toEqual(expect.arrayContaining(['s1>s5', 's3>s5', 's5>end']))
  })

  it('lets a filter skip its body', () => {
    const graph = camelFlowGraph(route([step('filter', 0, { label: 'x' }), step('log', 1), step('to', 0, { uri: 'mock:out' })]))
    expect(edgesOf(graph)).toEqual(['start>s0', 's0>s1:match', 's1>s2', 's0>s2:no match', 's2>end'])
  })
})

describe('camelFlowWalk', () => {
  const choiceRoute = route([
    step('choice', 0),
    step('when', 1, { label: 'vip' }), step('to', 2, { uri: 'direct:vip' }),
    step('otherwise', 1), step('log', 2),
  ])

  it('follows the first branch unless told otherwise', () => {
    const graph = camelFlowGraph(choiceRoute)
    expect(camelFlowWalk(graph).map((edge) => edge.target)).toEqual(['s0', 's2', 'end'])
  })

  it('takes the branch the user picked', () => {
    const graph = camelFlowGraph(choiceRoute)
    const otherwise = graph.edges.find((edge) => edge.label === 'otherwise')!
    expect(camelFlowWalk(graph, { s0: otherwise.id }).map((edge) => edge.target)).toEqual(['s0', 's4', 'end'])
  })

  it('goes round a split once, then leaves it', () => {
    const graph = camelFlowGraph(route([step('split', 0), step('log', 1)]))
    expect(camelFlowWalk(graph).map((edge) => edge.role)).toEqual(['next', 'body', 'back', 'exit'])
  })

  it('stops on a cycle it cannot leave', () => {
    const graph: CamelFlowGraph = {
      nodes: [], edges: [
        { id: 'a', source: 'start', target: 'x', role: 'next' },
        { id: 'b', source: 'x', target: 'start', role: 'next' },
      ],
    }
    expect(camelFlowWalk(graph).length).toBeLessThan(50)
  })
})

it('summarises the CDC route without losing filters, logs, source indexes or the original graph', () => {
  const graph = camelFlowGraph(route([
    step('filter', 0), step('log', 1), step('unmarshal', 1), step('json', 1, { label: 'JsonLibrary.Jackson, Map.class' }),
    step('log', 1), step('bean', 1), step('filter', 1), step('setHeader', 2), step('log', 2), step('marshal', 2),
    step('json', 2, { label: 'JsonLibrary.Jackson' }), step('to', 2, { uri: 'direct:alerts' }),
  ]))
  const flow = summarizeFlow(graph)
  expect(flow.nodes.map(n => n.caption ?? n.title)).toEqual(['from','filter','Decode JSON','bean','filter','setHeader','Encode JSON','to','end'])
  expect(flow.nodes[2].detail).toBe('Map')
  expect(flow.nodes.flatMap(n => n.related ?? []).map(n => n.title)).toEqual(['log','json','log','log','json'])
  expect(edgesOf(flow)).toEqual(['start>s0','s0>s2:match','s2>s5','s5>s6','s6>s7:match','s7>s9','s9>s11','s11>end','s6>end:no match','s0>end:no match'])
  expect(graph.nodes).toHaveLength(14)
  expect(graph.edges[1].target).toBe('s1')
})
