import type { Activity } from '@/lib/agent-space-api'
import { DATABASE_ACTIVITY_INTENT, handoffToPanel } from '@/lib/entities/dispatch'
import { routeToModule } from '@/lib/moduleRouting'
import { blankRequest, type HttpMethod, type RequestItem } from '@/lib/types'

export type ActivityModule = 'code' | 'api' | 'broker' | 'database' | 'other'

export interface ActivityFact { label: [string, string]; value: string }
export interface ActivityTable { columns: string[]; rows: string[][]; total: number }
export interface ActivityDetail {
  module: ActivityModule
  title: string
  facts: ActivityFact[]
  table?: ActivityTable
  text: string
  /** Shows the resource in its module. It never runs, sends or publishes anything. */
  open?: () => void
}

type Json = Record<string, unknown>
const MAX_ROWS = 50
const MAX_COLUMNS = 10
const MAX_TEXT = 8000
const MODULES: [RegExp, ActivityModule][] = [
  [/^(workspace_|project_|osgi_|ide_(open|review|test|debug|logs))/, 'code'],
  [/^(collection_|app_upsert_request|mock_|stress_)/, 'api'],
  [/^(kafka_|broker_)/, 'broker'],
  [/^(ide_database_|database_)/, 'database'],
]

export const moduleOf = (tool: string): ActivityModule => MODULES.find(([pattern]) => pattern.test(tool))?.[1] ?? 'other'

const isJson = (value: unknown): value is Json => typeof value === 'object' && value !== null && !Array.isArray(value)
const show = (value: unknown): string => (value === undefined || value === null ? '' : typeof value === 'object' ? JSON.stringify(value) : String(value))

function parse(text: string): Json {
  try { const value: unknown = JSON.parse(text); return isJson(value) ? value : {} } catch { return {} }
}

/** The first list of objects of a result, as a table with a row limit. */
function tableOf(result: Json, names: string[]): ActivityTable | undefined {
  for (const name of names) {
    const list = result[name]
    if (!Array.isArray(list) || list.length === 0 || !list.every(isJson)) continue
    const known = Array.isArray(result.columns) ? result.columns.map((item) => (isJson(item) ? show(item.name) : show(item))) : Object.keys(list[0])
    const columns = known.slice(0, MAX_COLUMNS)
    return { columns, rows: list.slice(0, MAX_ROWS).map((row) => columns.map((column) => show(row[column]).slice(0, 300))), total: list.length }
  }
  return undefined
}

function codeDetail(activity: Activity, args: Json, result: Json): Pick<ActivityDetail, 'title' | 'facts' | 'text' | 'open'> {
  const path = show(args.path || args.file || result.path)
  const changes = show(result.changes)
  const line = Number(args.line) || Number(/@@ line (\d+) @@/.exec(changes)?.[1]) || 1
  const root = show(args.workspace || args.project) || activity.workspace
  const absolute = /^([a-z]:[\\/]|\/)/i.test(path) ? path : `${root.replace(/[\\/]+$/, '')}/${path}`
  return {
    title: path || activity.tool,
    facts: [
      ...(path ? [{ label: ['File', 'File'] as [string, string], value: path }, { label: ['Riga', 'Line'] as [string, string], value: String(line) }] : []),
      ...(result.created === true ? [{ label: ['Esito', 'Result'] as [string, string], value: 'new file' }] : []),
    ],
    text: changes || show(result.content),
    open: path ? () => routeToModule('codestudio', { kind: 'open-location', file: absolute, line }) : undefined,
  }
}

function apiDetail(activity: Activity, args: Json, result: Json): Pick<ActivityDetail, 'title' | 'facts' | 'text' | 'open'> {
  const results = Array.isArray(result.results) ? result.results.filter(isJson) : []
  const request = [args.request, result.request, results[results.length - 1], result, args].find((item): item is Json => isJson(item) && typeof item.url === 'string')
  const method = show(request?.method).toUpperCase() || 'GET'
  const url = show(request?.url)
  const status = show(request?.status ?? result.status)
  const duration = show(request?.durationMs ?? result.durationMs)
  return {
    title: url ? `${method} ${url}` : activity.tool,
    facts: [
      ...(url ? [{ label: ['Metodo', 'Method'] as [string, string], value: method }, { label: ['Endpoint', 'Endpoint'] as [string, string], value: url }] : []),
      ...(status ? [{ label: ['Stato HTTP', 'HTTP status'] as [string, string], value: status }] : []),
      ...(duration ? [{ label: ['Durata', 'Duration'] as [string, string], value: `${duration} ms` }] : []),
    ],
    text: '',
    open: url ? () => {
      const blank = blankRequest(method as HttpMethod, show(request?.name) || url)
      const known = request && Array.isArray(request.headers) && Array.isArray(request.bodies) ? request as Partial<RequestItem> : {}
      // The same id on every open: the tab already showing this request is updated, not doubled.
      const id = typeof request?.id === 'string' && request.id ? request.id : `agent-${method}-${url}`
      routeToModule('collections', { kind: 'open-request', request: { ...blank, ...known, url, method: method as HttpMethod, id, type: 'request' } })
    } : undefined,
  }
}

function brokerDetail(activity: Activity, args: Json, result: Json): Pick<ActivityDetail, 'title' | 'facts' | 'text' | 'open'> {
  const topic = show(args.topic)
  const messages = Array.isArray(result.messages) ? result.messages.filter(isJson) : []
  const event = messages[messages.length - 1] ?? result
  const partition = show(event.partition ?? args.partition)
  const offset = show(event.offset)
  const facts: [[string, string], string][] = [
    [['Cluster', 'Cluster'], Array.isArray(args.brokers) ? args.brokers.join(', ') : ''], [['Topic', 'Topic'], topic],
    [['Partizione', 'Partition'], partition], [['Offset', 'Offset'], offset], [['Chiave', 'Key'], show(event.key ?? args.key)],
  ]
  return {
    title: topic || activity.tool,
    facts: facts.filter(([, value]) => value).map(([label, value]) => ({ label, value })),
    text: show(event.value ?? args.value),
    open: topic ? () => handoffToPanel('broker', { kind: 'topic', id: `agent:${topic}`, label: topic, attrs: { broker: 'kafka', partition, offset } }, 'open') : undefined,
  }
}

function databaseDetail(activity: Activity, args: Json, result: Json): Pick<ActivityDetail, 'title' | 'facts' | 'text' | 'open'> {
  const query = show(args.query)
  const connectionId = show(args.connectionId)
  const facts: [[string, string], string][] = [
    [['Connessione', 'Connection'], show(result.connection) || connectionId], [['Database', 'Database'], show(result.database || args.schema)],
    [['Limite righe', 'Row limit'], show(args.limit) || (query ? '200' : '')],
  ]
  return {
    title: query.replace(/\s+/g, ' ').slice(0, 120) || activity.tool,
    facts: facts.filter(([, value]) => value).map(([label, value]) => ({ label, value })),
    text: query,
    open: query ? () => handoffToPanel('database', { kind: 'table', id: `agent:${activity.id}`, label: activity.agentName, attrs: {} }, DATABASE_ACTIVITY_INTENT, { sql: query, connectionId }) : undefined,
  }
}

const DETAILS = { code: codeDetail, api: apiDetail, broker: brokerDetail, database: databaseDetail }

/** What an operation of an agent looks like in its module. */
export function describeActivity(activity: Activity): ActivityDetail {
  const module = moduleOf(activity.tool)
  const args = isJson(activity.arguments) ? activity.arguments : {}
  const result = parse(activity.result)
  const detail = module === 'other' ? { title: activity.tool, facts: [], text: '' } : DETAILS[module](activity, args, result)
  const table = tableOf(result, ['rows', 'messages', 'results', 'topics', 'connections', 'tables', 'entries'])
  return { module, ...detail, text: (activity.phase === 'failed' ? activity.result : detail.text || (table ? '' : activity.result)).slice(0, MAX_TEXT), table }
}

/** Newest last; the connection events of the MCP server are not operations. */
export const operationsOf = (activities: Activity[]): Activity[] => activities.filter((item) => item.tool)

export function mergeActivity(list: Activity[], activity: Activity): Activity[] {
  const known = list.find((item) => item.id === activity.id)
  // Events may arrive out of order: a late start does not reopen an operation that ended.
  if (known && activity.phase === 'started') return list
  return known ? list.map((item) => (item.id === activity.id ? activity : item)) : [...list, activity].slice(-200)
}

export const isDisconnected = (activities: Activity[]): boolean => {
  const last = activities.findLast((item) => item.phase === 'connected' || item.phase === 'disconnected')
  return last?.phase === 'disconnected'
}
