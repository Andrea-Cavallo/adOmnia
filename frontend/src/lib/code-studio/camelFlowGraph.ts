import type { CamelRoute, CamelStep } from '../../../bindings/github.com/Andrea-Cavallo/adOmnia/internal/languages/java/models'

/**
 * A Camel route as a flow diagram: the flat step list the parser gives (each step with its block depth)
 * becomes nodes and edges, with choice/filter/doTry drawn as real branches, split/loop as a loop with
 * a back edge, and multicast as a fan-out. Pure, so the diagram and the "Play" walk share it.
 */

export type CamelFlowNodeKind = 'start' | 'step' | 'send' | 'decision' | 'loop' | 'parallel' | 'end'
/** next: plain sequence · branch: a when/otherwise · error: doCatch/onFallback · bypass: the path that skips a block · body/back/exit: a loop. */
export type CamelFlowEdgeRole = 'next' | 'branch' | 'error' | 'bypass' | 'body' | 'back' | 'exit'

export interface CamelFlowNode {
  id: string
  kind: CamelFlowNodeKind
  /** The EIP (`to`, `choice`, `log`…) or `from`. */
  title: string
  caption?: string
  related?: CamelFlowNode[]
  /** The step's argument: endpoint URI, expression, bean reference. */
  detail: string
  /** Endpoint scheme (`kafka`, `sql`, `direct`…) when the step reads or writes an endpoint. */
  scheme?: string
  /** Index in `route.steps`, for links to the callee route. */
  stepIndex?: number
  dynamic?: boolean
  line: number
  column: number
}

export interface CamelFlowEdge {
  id: string
  source: string
  target: string
  role: CamelFlowEdgeRole
  label?: string
}

export interface CamelFlowGraph {
  nodes: CamelFlowNode[]
  edges: CamelFlowEdge[]
}

const BRANCH_MARKERS = new Set(['when', 'otherwise', 'doCatch', 'doFinally', 'onFallback'])
const DECISIONS = new Set(['choice', 'filter', 'doTry', 'circuitBreaker'])
const LOOPS = new Set(['split', 'loop', 'loopDoWhile'])
const PARALLEL = new Set(['multicast'])

interface TreeNode { step: CamelStep; index: number; children: TreeNode[] }
interface Tail { from: string; role: CamelFlowEdgeRole; label?: string }

/** Rebuilds the block structure: a step owns the following steps that are deeper than it. */
function toTree(steps: CamelStep[]): TreeNode[] {
  const roots: TreeNode[] = []
  const stack: TreeNode[] = []
  steps.forEach((step, index) => {
    while (stack.length && stack[stack.length - 1].step.depth >= step.depth) stack.pop()
    const node = { step, index, children: [] }
    ;(stack.length ? stack[stack.length - 1].children : roots).push(node)
    stack.push(node)
  })
  return roots
}

/** What an argument-less block step shows on its card: "3 branches", "1 catch + finally". */
function blockSummary(eip: string, children: TreeNode[]): string {
  const count = (kind: string) => children.filter((child) => child.step.kind === kind).length
  const plural = (n: number, word: string) => `${n} ${word}${n === 1 ? '' : word.endsWith('ch') ? 'es' : 's'}`
  if (eip === 'choice') return plural(count('when') + count('otherwise'), 'branch')
  if (eip === 'doTry') return `${plural(count('doCatch'), 'catch')}${count('doFinally') ? ' + finally' : ''}`
  if (eip === 'multicast') return plural(children.length, 'destination')
  return ''
}

export function camelScheme(uri: string | undefined): string | undefined {
  const match = /^([a-z][\w+.-]*):/i.exec(uri?.trim() ?? '')
  return match ? match[1].toLowerCase() : undefined
}

function nodeKind(step: CamelStep, hasBody: boolean): CamelFlowNodeKind {
  if (hasBody && DECISIONS.has(step.kind)) return 'decision'
  if (hasBody && LOOPS.has(step.kind)) return 'loop'
  if (hasBody && PARALLEL.has(step.kind)) return 'parallel'
  return step.uri || step.dynamic ? 'send' : 'step'
}

export function camelFlowGraph(route: CamelRoute): CamelFlowGraph {
  const nodes: CamelFlowNode[] = []
  const edges: CamelFlowEdge[] = []
  const connect = (tails: Tail[], target: string) => {
    for (const tail of tails) edges.push({ id: `e${edges.length}`, source: tail.from, target, role: tail.role, ...(tail.label ? { label: tail.label } : {}) })
  }

  const branchLabel = (marker: TreeNode) => (marker.step.kind === 'when' || marker.step.kind === 'doCatch') && marker.step.label ? marker.step.label : marker.step.kind
  const branchRole = (kind: string): CamelFlowEdgeRole => (kind === 'doCatch' || kind === 'onFallback' ? 'error' : 'branch')

  const build = (tree: TreeNode[], incoming: Tail[]): Tail[] => {
    let tails = incoming
    for (const item of tree) {
      const { step, index, children } = item
      const id = `s${index}`
      const kind = nodeKind(step, children.length > 0)
      nodes.push({ id, kind, title: step.kind, detail: step.uri ?? step.label ?? blockSummary(step.kind, children), scheme: camelScheme(step.uri), stepIndex: index, dynamic: step.dynamic, line: step.line, column: step.column })
      connect(tails, id)
      tails = children.length ? buildBlock(id, kind, step.kind, children) : [{ from: id, role: 'next' }]
    }
    return tails
  }

  const buildBlock = (id: string, kind: CamelFlowNodeKind, eip: string, children: TreeNode[]): Tail[] => {
    const markers = children.filter((child) => BRANCH_MARKERS.has(child.step.kind))
    const body = children.filter((child) => !BRANCH_MARKERS.has(child.step.kind))
    if (markers.length) {
      const finallyBlock = markers.find((marker) => marker.step.kind === 'doFinally')
      const out = body.length ? build(body, [{ from: id, role: 'next' }]) : []
      for (const marker of markers) {
        if (marker === finallyBlock) continue
        const start: Tail = { from: id, role: branchRole(marker.step.kind), label: branchLabel(marker) }
        out.push(...(marker.children.length ? build(marker.children, [start]) : [start]))
      }
      if (eip === 'choice' && !markers.some((marker) => marker.step.kind === 'otherwise')) out.push({ from: id, role: 'bypass', label: 'otherwise' })
      return finallyBlock?.children.length ? build(finallyBlock.children, out) : out
    }
    if (kind === 'loop') {
      for (const tail of build(body, [{ from: id, role: 'body', label: eip === 'split' ? 'each part' : 'each' }])) connect([{ ...tail, role: 'back', label: undefined }], id)
      return [{ from: id, role: 'exit', label: `after ${eip}` }]
    }
    if (kind === 'parallel') return body.flatMap((child) => build([child], [{ from: id, role: 'branch' }]))
    if (eip === 'filter') return [...build(body, [{ from: id, role: 'branch', label: 'match' }]), { from: id, role: 'bypass', label: 'no match' }]
    return build(body, [{ from: id, role: 'next' }])
  }

  nodes.push({ id: 'start', kind: 'start', title: 'from', detail: route.from, scheme: camelScheme(route.from), dynamic: route.fromDynamic, line: route.line, column: route.column })
  const tails = build(toTree(route.steps), [{ from: 'start', role: 'next' }])
  nodes.push({ id: 'end', kind: 'end', title: 'end', detail: '', line: route.line, column: route.column })
  connect(tails, 'end')
  return { nodes, edges }
}

/** Times the walk may pass the same node: enough to go round a loop once, never forever. */
const MAX_VISITS = 3
const MAX_EDGES = 400

/**
 * The path a message takes from `from` to the end: at a branch it follows the edge chosen for that node
 * (`choices[nodeId] = edgeId`) or else the first one; a loop is entered once and then left.
 */
export function camelFlowWalk(graph: CamelFlowGraph, choices: Readonly<Record<string, string>> = {}): CamelFlowEdge[] {
  const path: CamelFlowEdge[] = []
  const visits = new Map<string, number>()
  let node = 'start'
  while (path.length < MAX_EDGES) {
    const outgoing = graph.edges.filter((edge) => edge.source === node)
    const seen = visits.get(node) ?? 0
    if (!outgoing.length || seen >= MAX_VISITS) break
    visits.set(node, seen + 1)
    const body = outgoing.find((edge) => edge.role === 'body')
    const exit = outgoing.find((edge) => edge.role === 'exit')
    const edge = body && exit ? (seen === 0 ? body : exit) : outgoing.find((candidate) => candidate.id === choices[node]) ?? outgoing[0]
    path.push(edge)
    node = edge.target
  }
  return path
}
