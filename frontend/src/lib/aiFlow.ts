import { ensureAIConfigured } from '@/lib/aiEngine'
import { createAIRedactor, redactUrlForAI } from '@/lib/aiRedaction'
import { flattenApiCatalog } from '@/lib/apiCatalog'
import { layoutFlow } from '@/lib/flowLayout'
import {
  DEFAULT_FLOW_SETTINGS,
  type ConditionOperator,
  type FlowCondition,
  type FlowEdgeBranch,
  type FlowGraphDefinition,
  type FlowNodeDefinition,
  type SavedFlowDefinition,
} from '@/lib/flowStorage'
import { blankKVRow, blankRequest, type Collection, type Environment, type HttpMethod, type RequestAssertion, type RequestBody, uid } from '@/lib/types'
import * as AIEngine from '@/wailsjs/go/main/AIEngine'

export interface AiFlowContext {
  collections: Collection[]
  environments: Environment[]
}

export interface AiFlowGenerateOptions {
  instructions: string
  context: AiFlowContext
}

export interface AiFlowPreview {
  definition: SavedFlowDefinition
  summary: {
    name: string
    description: string
    stepCount: number
    apiCalls: string[]
    variables: string[]
    dataHandoffs: string[]
    recoveryPaths: string[]
    conditions: string[]
    assertions: string[]
    missing: string[]
    warnings: string[]
    dependencies: string[]
    destructiveOperations: string[]
    sanitizedContext: string[]
  }
}

export interface AiFlowModel {
  name: string
  description?: string
  nodes: AiFlowNode[]
  edges: AiEdge[]
  missing?: string[]
  warnings?: string[]
}

export type AiFlowNode =
  | AiHttpNode
  | AiConditionNode
  | AiEndNode

export interface AiHttpNode {
  id: string
  type: 'http-request'
  label?: string
  method: HttpMethod
  url: string
  headers?: Record<string, string>
  query?: Record<string, string>
  body?: unknown
  bodyRaw?: string
  extract?: Record<string, string>
  expectedStatus?: string
  assertions?: AiAssertion[]
  retry?: number
  timeoutMs?: number
}

export interface AiConditionNode {
  id: string
  type: 'condition'
  label?: string
  expression: string
}

export interface AiEndNode {
  id: string
  type: 'end'
  label?: string
  state?: 'success' | 'failed'
}

export interface AiEdge {
  from: string
  to: string
  condition?: 'true' | 'false' | 'success' | 'error' | 'next' | string
}

export interface AiAssertion {
  target: RequestAssertion['target']
  operator: RequestAssertion['operator']
  path?: string
  headerName?: string
  expected?: string
}

const SECRET_NAME = /(token|secret|password|passwd|pwd|api[-_ ]?key|apikey|authorization|cookie|client[-_ ]?secret|refresh)/i
const SECRET_VALUE = /(bearer\s+[a-z0-9._~+/=-]{12,}|[a-z0-9_]{20,})/gi
const HTTP_METHODS: HttpMethod[] = ['GET', 'QUERY', 'POST', 'PUT', 'PATCH', 'DELETE', 'HEAD', 'OPTIONS']
const TEMPLATE_REFERENCE = /\{\{\s*([\w.-]+)\s*\}\}/g
function stripFence(value: string) {
  const trimmed = value.trim()
  // The captured body is trimmed below, so the whitespace around it does not need its own quantifier.
  const fenced = trimmed.match(/^```(?:[ \t]*json)?([\s\S]*?)```$/i)
  return (fenced?.[1] ?? trimmed).trim()
}

/** Leading and trailing underscores, for the placeholder names built from arbitrary keys. */
function trimUnderscores(value: string): string {
  let start = 0
  let end = value.length
  while (start < end && value[start] === '_') start += 1
  while (end > start && value[end - 1] === '_') end -= 1
  return value.slice(start, end)
}

/**
 * `key: value` / `key = value` on one line when the key names a secret. Scanned in one pass instead of
 * matching the same characters twice around the keyword, which is quadratic on long unbroken keys.
 */
function secretAssignment(line: string): { prefix: string; value: string } | null {
  let at = 0
  while (at < line.length && /\s/.test(line[at])) at += 1
  if (line[at] === '"' || line[at] === "'") at += 1
  const keyStart = at
  while (at < line.length && /[\w .-]/.test(line[at])) at += 1
  if (!SECRET_NAME.test(line.slice(keyStart, at))) return null
  if (line[at] === '"' || line[at] === "'") at += 1
  while (at < line.length && /\s/.test(line[at])) at += 1
  if (line[at] !== ':' && line[at] !== '=') return null
  at += 1
  while (at < line.length && /\s/.test(line[at])) at += 1
  if (at >= line.length) return null
  return { prefix: line.slice(0, at), value: line.slice(at) }
}

export function sanitizeAiFlowText(value: string): { text: string; replacements: string[] } {
  const replacements = new Set<string>()
  const text = value
    .split(/\r?\n/)
    .map((line) => {
      const assignment = secretAssignment(line)
      if (assignment) {
        const keyName = trimUnderscores(assignment.prefix.replace(/[^\w]/g, '_').replace(/_+/g, '_')).toUpperCase()
        const token = keyName === 'AUTHORIZATION' ? '{{ACCESS_TOKEN}}' : `{{${keyName || 'SECRET'}}}`
        replacements.add(token)
        return `${assignment.prefix}${token}`
      }
      return line.replace(SECRET_VALUE, (match) => {
        const token = match.toLowerCase().startsWith('bearer') ? '{{ACCESS_TOKEN}}' : '{{SECRET_VALUE}}'
        replacements.add(token)
        return token
      })
    })
    .join('\n')
  return { text, replacements: [...replacements] }
}

export function buildAiFlowPrompt(options: AiFlowGenerateOptions): { system: string; user: string; sanitizedContext: string[] } {
  const redactor = createAIRedactor()
  const catalog = flattenApiCatalog(options.context.collections).slice(0, 80).map((item) => ({
    label: item.label,
    source: item.source,
    method: item.request.method,
    url: redactUrlForAI(item.request.url),
    headers: item.request.headers.filter((header) => header.enabled && header.key && !SECRET_NAME.test(header.key)).map((header) => header.key),
  }))
  const env = options.context.environments.map((environment) => ({
    name: environment.name,
    variables: environment.variables
      .filter((variable) => variable.enabled)
      .map((variable) => {
        if (SECRET_NAME.test(variable.key) || variable.type === 'secret') return `${variable.key}={{SECRET}}`
        return `${variable.key}=${redactor.redact(redactUrlForAI(variable.value))}`
      }),
  }))
  const sanitized = sanitizeAiFlowText(options.instructions)
  return {
    system: [
      'You are the adOmnia Flow architect. Translate natural-language API orchestration into executable adOmnia API Flow JSON.',
      'Return only valid JSON. Never wrap in Markdown.',
      'Use only supported node types: http-request, condition, end.',
      'Preserve exact user-provided URLs, methods, headers, static values, assertion names, variable names, and JSON bodies.',
      'If required information is missing, put it in missing[] and use obvious placeholders such as {{baseUrl}}.',
      'Prefer catalog endpoints over invented endpoints when labels or paths match.',
      'Data handoff contract: when a later call needs a value from an earlier response, add extract: {variableName: "$.json.path"} to the producer and use {{variableName}} in the consumer URL, query, headers or body.',
      'Failure contract: an edge with condition "error" is taken for transport errors, timeouts, HTTP 4xx/5xx, unexpected status and failed assertions. Use it for fallback/recovery calls; do not invent a condition node for a generic request failure.',
      'Happy-path contract: use condition "success" from a request. A request that has a recovery edge should normally also have an explicit success edge.',
      'Use condition nodes only for decisions based on a successful response, an extracted variable or a previous node expression such as b.status == 202.',
      'Never duplicate a call just to represent success and failure. Keep one request node and branch from it.',
      'Make every node reachable from one entry node, use unique stable ids, avoid cycles, and terminate meaningful branches with end nodes.',
    ].join('\n'),
    user: JSON.stringify({
      instructions: sanitized.text,
      behaviorExample: {
        request: 'Call A, take customer.id from A output and put it in B body. If B does not respond or returns 500, call D; otherwise finish successfully.',
        nodes: [
          { id: 'a', type: 'http-request', method: 'GET', url: '{{baseUrl}}/a', extract: { customerId: '$.customer.id' }, expectedStatus: '2xx' },
          { id: 'b', type: 'http-request', method: 'POST', url: '{{baseUrl}}/b', body: { customerId: '{{customerId}}' }, expectedStatus: '2xx' },
          { id: 'd', type: 'http-request', method: 'POST', url: '{{baseUrl}}/d', body: { customerId: '{{customerId}}' }, expectedStatus: '2xx' },
          { id: 'ok', type: 'end', state: 'success' },
          { id: 'recovered', type: 'end', state: 'success' },
        ],
        edges: [
          { from: 'a', to: 'b', condition: 'success' },
          { from: 'b', to: 'ok', condition: 'success' },
          { from: 'b', to: 'd', condition: 'error' },
          { from: 'd', to: 'recovered', condition: 'success' },
        ],
      },
      outputSchema: {
        name: 'string',
        description: 'string',
        nodes: [
          { id: 'login', type: 'http-request', method: 'POST', url: '{{baseUrl}}/auth/login', headers: {}, body: {}, extract: { token: '$.access_token' }, expectedStatus: '2xx', retry: 0, timeoutMs: 30000 },
          { id: 'check', type: 'condition', expression: 'login.status == 200' },
          { id: 'done', type: 'end', state: 'success' },
        ],
        edges: [{ from: 'login', to: 'check', condition: 'success' }],
        missing: ['string'],
        warnings: ['string'],
      },
      catalog,
      environments: env,
    }, null, 2),
    sanitizedContext: sanitized.replacements,
  }
}

export function parseAiFlowResponse(raw: string): AiFlowModel {
  const parsed = JSON.parse(stripFence(raw)) as AiFlowModel
  return parsed
}

function jsonBody(body: unknown, bodyRaw?: string): RequestBody {
  if (typeof bodyRaw === 'string') return { id: uid(), name: 'Body 1', type: 'raw', raw: bodyRaw, lang: 'json', form: [] }
  if (body === undefined || body === null) return { id: uid(), name: 'Body 1', type: 'none', raw: '', lang: 'json', form: [] }
  return { id: uid(), name: 'Body 1', type: 'raw', raw: typeof body === 'string' ? body : JSON.stringify(body, null, 2), lang: 'json', form: [] }
}

function pathFromJsonPath(path: string) {
  return path.replace(/^\$\./, '').replace(/^\$/, '')
}

function conditionFromExpression(expression: string): FlowCondition {
  // Same leftmost operator as the old alternation; slicing avoids scanning the same characters twice.
  const operatorToken = /(==|!=|>=|<=|>|<)/.exec(expression)
  if (!operatorToken || operatorToken.index === 0 || operatorToken.index + operatorToken[0].length >= expression.length) {
    return { source: 'expression', path: expression, operator: 'exists', value: '' }
  }
  const operator: ConditionOperator = operatorToken[0] === '==' ? 'eq' : operatorToken[0] === '!=' ? 'neq' : operatorToken[0] === '>' ? 'gt' : operatorToken[0] === '<' ? 'lt' : operatorToken[0] === '>=' ? 'gte' : 'lte'
  const left = expression.slice(0, operatorToken.index)
  const rightRaw = expression.slice(operatorToken.index + operatorToken[0].length)
  return { source: 'expression', path: left.trim(), operator, value: rightRaw.trim().replace(/^["']|["']$/g, '') }
}

function branchFromCondition(condition: string | undefined, sourceType: AiFlowNode['type']): FlowEdgeBranch {
  const normalized = (condition ?? '').toLowerCase()
  if (sourceType === 'condition') return normalized === 'false' || normalized === 'else' ? 'false' : 'true'
  if (/(?:^|[-_\s])(error|fail(?:ed|ure)?|timeout|no response|network|http [45]xx|[45]xx|500)(?:$|[-_\s])/.test(` ${normalized} `)) return 'error'
  if (normalized === 'success' || normalized === 'ok') return 'success'
  return 'next'
}

export function validateAiFlowModel(model: AiFlowModel): string[] {
  const errors: string[] = []
  if (!model.name?.trim()) errors.push('Flow name is required.')
  if (!Array.isArray(model.nodes) || model.nodes.length === 0) errors.push('At least one node is required.')
  if (!Array.isArray(model.edges)) errors.push('Edges must be an array.')
  const ids = new Set<string>()
  for (const node of model.nodes ?? []) {
    if (!node.id?.trim()) errors.push('Every node needs an id.')
    if (ids.has(node.id)) errors.push(`Duplicate node id: ${node.id}.`)
    ids.add(node.id)
    if (node.type === 'http-request') {
      if (!HTTP_METHODS.includes(node.method)) errors.push(`${node.id} has unsupported HTTP method ${node.method}.`)
      if (!node.url?.trim()) errors.push(`${node.id} is missing a URL.`)
      if (node.bodyRaw) {
        try { JSON.parse(node.bodyRaw) } catch { errors.push(`${node.id} has invalid JSON bodyRaw.`) }
      } else if (typeof node.body === 'string' && node.body.trim().startsWith('{')) {
        try { JSON.parse(node.body) } catch { errors.push(`${node.id} has invalid JSON body.`) }
      }
      for (const name of Object.keys(node.extract ?? {})) if (!/^[A-Za-z_][\w.-]*$/.test(name)) errors.push(`${node.id} has invalid extraction variable ${name}.`)
    } else if (node.type === 'condition') {
      if (!node.expression?.trim()) errors.push(`${node.id} condition expression is missing.`)
    } else if (node.type !== 'end') {
      errors.push(`${(node as { id?: string }).id ?? 'node'} uses an unsupported node type.`)
    }
  }
  for (const edge of model.edges ?? []) {
    if (!ids.has(edge.from)) errors.push(`Edge source does not exist: ${edge.from}.`)
    if (!ids.has(edge.to)) errors.push(`Edge target does not exist: ${edge.to}.`)
  }
  const incoming = new Set((model.edges ?? []).map((edge) => edge.to))
  const entries = (model.nodes ?? []).filter((node) => !incoming.has(node.id))
  if ((model.nodes?.length ?? 0) > 0 && entries.length !== 1) errors.push(`Flow needs exactly one entry node; found ${entries.length}.`)
  for (const node of model.nodes ?? []) {
    const outgoing = (model.edges ?? []).filter((edge) => edge.from === node.id)
    const branches = outgoing.map((edge) => branchFromCondition(edge.condition, node.type))
    if (new Set(branches).size !== branches.length) errors.push(`${node.id} has duplicate outgoing branches.`)
    if (node.type === 'http-request' && branches.includes('error') && !branches.some((branch) => branch === 'success' || branch === 'next')) errors.push(`${node.id} has an error recovery branch but no success branch.`)
  }
  errors.push(...detectCycles(model))
  return [...new Set(errors)]
}

function detectCycles(model: AiFlowModel): string[] {
  const outgoing = new Map<string, string[]>()
  model.edges?.forEach((edge) => outgoing.set(edge.from, [...(outgoing.get(edge.from) ?? []), edge.to]))
  const visiting = new Set<string>()
  const visited = new Set<string>()
  const errors: string[] = []
  const visit = (id: string) => {
    if (visiting.has(id)) {
      errors.push(`Circular dependency detected at ${id}.`)
      return
    }
    if (visited.has(id)) return
    visiting.add(id)
    for (const next of outgoing.get(id) ?? []) visit(next)
    visiting.delete(id)
    visited.add(id)
  }
  model.nodes?.forEach((node) => visit(node.id))
  return errors
}

export function convertAiFlowToSavedDefinition(model: AiFlowModel): SavedFlowDefinition {
  const nodesById = new Map(model.nodes.map((node) => [node.id, node]))
  const startId = uid()
  const flowNodes: FlowNodeDefinition[] = [{
    id: startId,
    mermaidKey: 'start',
    type: 'start',
    label: 'Start',
    x: 72,
    y: 210,
    width: 136,
    height: 66,
    config: {},
  }]

  model.nodes.forEach((node, index) => {
    const x = 320 + index * 280
    if (node.type === 'http-request') {
      const headers = Object.entries(node.headers ?? {}).map(([key, value]) => ({ id: uid(), key, value, enabled: true }))
      const query = Object.entries(node.query ?? {}).map(([key, value]) => ({ id: uid(), key, value, enabled: true }))
      const request = {
        ...blankRequest(node.method, node.label || node.id),
        id: uid(),
        name: node.label || node.id,
        method: node.method,
        url: node.url,
        params: query.length ? query : [blankKVRow()],
        headers: headers.length ? headers : [blankKVRow()],
        bodies: [jsonBody(node.body, node.bodyRaw)],
        activeBodyIdx: 0,
        assertions: (node.assertions ?? []).map((assertion): RequestAssertion => ({
          id: uid(),
          enabled: true,
          target: assertion.target,
          operator: assertion.operator,
          path: assertion.path,
          headerName: assertion.headerName,
          expected: assertion.expected,
        })),
      }
      flowNodes.push({
        id: node.id,
        mermaidKey: node.id,
        type: 'request',
        label: node.label || node.id,
        x,
        y: 170,
        width: 244,
        height: 126,
        config: {
          request,
          expectedStatus: node.expectedStatus || '2xx',
          stopOnFailure: true,
          retryCount: Math.max(0, Math.min(9, node.retry ?? 0)),
          timeoutMs: Math.max(0, node.timeoutMs ?? 0),
          extractions: Object.entries(node.extract ?? {}).map(([name, path]) => ({ id: uid(), name, source: 'body', path: pathFromJsonPath(path) })),
        },
      })
    } else if (node.type === 'condition') {
      flowNodes.push({
        id: node.id,
        mermaidKey: node.id,
        type: 'condition',
        label: node.label || node.id,
        x,
        y: 150,
        width: 170,
        height: 170,
        config: { condition: conditionFromExpression(node.expression) },
      })
    } else {
      flowNodes.push({
        id: node.id,
        mermaidKey: node.id,
        type: 'end',
        label: node.label || (node.state === 'failed' ? 'End failed' : 'End success'),
        x,
        y: node.state === 'failed' ? 265 : 145,
        width: 188,
        height: 74,
        config: { endState: node.state === 'failed' ? 'failed' : 'success' },
      })
    }
  })

  const incoming = new Set(model.edges.map((edge) => edge.to))
  const first = model.nodes.find((node) => !incoming.has(node.id)) ?? model.nodes[0]
  const flowEdges = first ? [{ id: uid(), source: startId, target: first.id, branch: 'next' as FlowEdgeBranch, label: '' }] : []
  flowEdges.push(...model.edges.map((edge) => ({
    id: uid(),
    source: edge.from,
    target: edge.to,
    branch: branchFromCondition(edge.condition, nodesById.get(edge.from)?.type ?? 'http-request'),
    label: edge.condition ?? '',
  })))

  const graph: FlowGraphDefinition = layoutFlow({
    nodes: flowNodes,
    edges: flowEdges,
    viewport: { x: 0, y: 0, zoom: 1 },
    settings: DEFAULT_FLOW_SETTINGS,
  })

  return {
    id: uid(),
    name: model.name,
    mermaidSource: '',
    updatedAt: new Date().toISOString(),
    version: 4,
    schemaVersion: 4,
    graph,
  }
}

export function summarizeAiFlow(definition: SavedFlowDefinition, model: AiFlowModel, sanitizedContext: string[]): AiFlowPreview['summary'] {
  const requests = definition.graph.nodes.filter((node) => node.type === 'request')
  const producerByVariable = new Map<string, { node: string; path: string }>()
  for (const node of model.nodes) if (node.type === 'http-request') {
    for (const [name, path] of Object.entries(node.extract ?? {})) producerByVariable.set(name, { node: node.label || node.id, path })
  }
  const dataHandoffs: string[] = []
  for (const node of model.nodes) if (node.type === 'http-request') {
    const serialized = JSON.stringify({ url: node.url, headers: node.headers, query: node.query, body: node.body, bodyRaw: node.bodyRaw })
    for (const match of serialized.matchAll(TEMPLATE_REFERENCE)) {
      const producer = producerByVariable.get(match[1])
      if (producer) dataHandoffs.push(`${producer.node}.${producer.path} → {{${match[1]}}} → ${node.label || node.id}`)
    }
  }
  return {
    name: definition.name,
    description: model.description ?? '',
    stepCount: definition.graph.nodes.length,
    apiCalls: requests.map((node) => `${node.config.request?.method} ${node.config.request?.url}`),
    variables: requests.flatMap((node) => node.config.extractions?.map((item) => `${item.name} = response.${item.source}.${item.path}`) ?? []),
    dataHandoffs: [...new Set(dataHandoffs)],
    recoveryPaths: model.edges.filter((edge) => branchFromCondition(edge.condition, model.nodes.find((node) => node.id === edge.from)?.type ?? 'http-request') === 'error').map((edge) => `${edge.from} failure → ${edge.to}`),
    conditions: definition.graph.nodes.filter((node) => node.type === 'condition').map((node) => `${node.config.condition?.path} ${node.config.condition?.operator} ${node.config.condition?.value}`),
    assertions: requests.flatMap((node) => node.config.request?.assertions?.map((assertion) => `${assertion.target} ${assertion.operator} ${assertion.expected ?? ''}`) ?? []),
    missing: model.missing ?? [],
    warnings: [...(model.warnings ?? []), ...unsupportedWarnings(model)],
    dependencies: definition.graph.edges.map((edge) => `${edge.source} -> ${edge.target}${edge.label ? ` (${edge.label})` : ''}`),
    destructiveOperations: requests
      .filter((node) => ['POST', 'PUT', 'PATCH', 'DELETE'].includes(node.config.request?.method ?? ''))
      .map((node) => `${node.config.request?.method} ${node.config.request?.url}`),
    sanitizedContext,
  }
}

function unsupportedWarnings(model: AiFlowModel): string[] {
  const warnings: string[] = []
  const fanOut = new Map<string, number>()
  model.edges.forEach((edge) => fanOut.set(edge.from, (fanOut.get(edge.from) ?? 0) + 1))
  fanOut.forEach((count, id) => {
    const node = model.nodes.find((item) => item.id === id)
    if (count > 1 && node?.type !== 'condition') warnings.push(`Parallel fan-out from ${id} is represented as branches; current runner executes one path at a time.`)
  })
  return warnings
}

export async function generateAiFlowPreview(options: AiFlowGenerateOptions): Promise<AiFlowPreview> {
  const prompt = buildAiFlowPrompt(options)
  await ensureAIConfigured()
  const raw = await AIEngine.Complete(prompt.system, prompt.user, 4096)
  if (!raw.trim()) throw new Error('AI returned an empty response.')
  const model = parseAiFlowResponse(raw)
  const errors = validateAiFlowModel(model)
  if (errors.length > 0) throw new Error(`AI Flow schema is invalid: ${errors.join(' ')}`)
  const definition = convertAiFlowToSavedDefinition(model)
  return { definition, summary: summarizeAiFlow(definition, model, prompt.sanitizedContext) }
}
