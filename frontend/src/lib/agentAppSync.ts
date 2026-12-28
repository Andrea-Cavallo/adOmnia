// What an external agent (adomnia mcp) changes in the running app: a Broker Studio connection it prepared
// or saved, a load test it started, which the Performance Lab follows live, and a workspace it imported.
import { Events } from '@wailsio/runtime'
import { saveLastBrokerConnection, upsertBrokerConnectionProfile } from '@/lib/brokerConnections'
import { blankRequest, type Collection, type Environment, type HttpMethod, type RequestItem, type TreeNode } from '@/lib/types'

/** DOM events: Broker Studio reloads its profiles, applies a draft, the Performance Lab follows a run. */
export const BROKER_PROFILES_CHANGED = 'adomnia:broker-profiles-changed'
export const BROKER_AGENT_DRAFT = 'adomnia:broker-agent-draft'
export const LOADTEST_AGENT_RUN = 'adomnia:loadtest-agent-run'

/** The message format of a topic, shown as a template in Produce. */
export interface KafkaTopicFormat {
  name: string
  key?: string
  headers?: Record<string, string>
  value?: string
  contentType?: string
}

interface BrokerAgentDraft {
  name: string
  protocol: string
  config: Record<string, unknown>
  topics?: KafkaTopicFormat[]
  save: boolean
}

/** A `.adomnia` workspace imported by `app_import_workspace` (environments already in the app format). */
interface AgentWorkspaceImport {
  collections?: Collection[]
  environments?: Environment[]
  activeEnvId?: string
  flows?: unknown[]
  replaceEnvironments?: boolean
}

interface DatabaseAgentDraft { name: string; driver: string; host?: string; port?: number; database?: string; user?: string }

interface CollectionsAgentUpsert { collection: string; request: Partial<RequestItem> & { name: string; method: HttpMethod; url: string } }

interface AgentRunStarted {
  runId: string
  scenario: { name?: string; request?: { method?: string; url?: string } }
}

let pendingRun: string | null = null

/** The agent run the Performance Lab should follow when it mounts, once. */
export function takeAgentLoadTestRun(): string | null {
  const runId = pendingRun
  pendingRun = null
  return runId
}

async function applyBrokerDraft(draft: BrokerAgentDraft): Promise<void> {
  const config = { ...draft.config, templates: draft.topics ?? [], agentDraft: draft.save ? undefined : draft.name }
  // Last used = the draft: an unmounted Broker Studio opens on it, a mounted one gets the event below.
  await saveLastBrokerConnection('kafka', config)
  if (draft.save) await upsertBrokerConnectionProfile('kafka', draft.name, config)
  document.dispatchEvent(new CustomEvent(BROKER_PROFILES_CHANGED))
  document.dispatchEvent(new CustomEvent(BROKER_AGENT_DRAFT, { detail: { name: draft.name, saved: draft.save, config } }))
  const { useAppStore } = await import('@/stores/app')
  useAppStore.getState().setActiveRail('broker')
}

/** Incoming items replace the existing ones with the same id or name; the others are kept in place. */
export function mergeByIdOrName<T extends { id: string; name: string }>(existing: T[], incoming: T[]): T[] {
  const used = new Set<T>()
  const merged = existing.map((item) => {
    const match = incoming.find((candidate) => !used.has(candidate) && (candidate.id === item.id || candidate.name === item.name))
    if (!match) return item
    used.add(match)
    return match
  })
  return [...merged, ...incoming.filter((item) => !used.has(item))]
}

/** Opens Database Studio on the connection: an existing one to the same server, or a new one without password. */
async function applyDatabaseDraft(draft: DatabaseAgentDraft): Promise<void> {
  const { handoffToPanel } = await import('@/lib/entities/dispatch')
  handoffToPanel('database', {
    kind: 'datasource', id: `agent:${draft.name}`, label: draft.name,
    attrs: { type: draft.driver, host: draft.host || '127.0.0.1', port: String(draft.port ?? ''), database: draft.database ?? '', user: draft.user ?? '' },
  }, 'connect')
}

/** The request an agent update replaces: same id, or same name and method. */
export function findRequest(nodes: TreeNode[], wanted: { id?: string; name: string; method: string }): RequestItem | null {
  const flat = (node: TreeNode): RequestItem[] => (node.type === 'folder' ? node.children.flatMap((child) => flat(child)) : [node])
  const requests = nodes.flatMap((node) => flat(node))
  return requests.find((item) => item.id === wanted.id)
    ?? requests.find((item) => item.name === wanted.name && item.method === wanted.method)
    ?? null
}

async function applyCollectionsUpsert({ collection: name, request }: CollectionsAgentUpsert): Promise<void> {
  const [{ useCollectionsStore }, { useAppStore }] = await Promise.all([import('@/stores/collections'), import('@/stores/app')])
  useCollectionsStore.getState().hydrateNow()
  const store = useCollectionsStore.getState()
  const target = store.collections.find((item) => item.name === name) ?? store.addCollection(name)
  const incoming = { ...request, method: request.method.toUpperCase() as HttpMethod }
  const existing = findRequest(target.children, incoming)
  if (existing) store.updateRequest(target.id, { ...existing, ...incoming, id: existing.id, type: 'request' })
  else {
    const blank = blankRequest(incoming.method, incoming.name)
    // A fresh id: the agent's one may already belong to a request of another collection.
    store.addRequest(target.id, null, { ...blank, ...incoming, id: blank.id, type: 'request' })
  }
  useAppStore.getState().setActiveRail('collections')
}

async function applyWorkspaceImport(payload: AgentWorkspaceImport): Promise<void> {
  if (payload.replaceEnvironments) {
    const { confirm } = await import('@/lib/confirmDialog')
    const accepted = await confirm({
      title: 'Replace all environments?',
      message: 'An agent wants to import a workspace and delete every environment of this app, replacing them with the ones of the file.',
      details: [{ label: 'New environments', value: (payload.environments ?? []).map((env) => env.name).join(', ') }],
      confirmLabel: 'Replace', variant: 'danger',
    })
    if (!accepted) return
  }
  const [{ useCollectionsStore }, { useEnvironmentsStore }, { useAppStore }] = await Promise.all([
    import('@/stores/collections'), import('@/stores/environments'), import('@/stores/app'),
  ])
  if (payload.collections?.length) {
    const collections = useCollectionsStore.getState()
    collections.hydrateNow()
    collections.replaceCollections(mergeByIdOrName(useCollectionsStore.getState().collections, payload.collections))
  }
  if (payload.environments?.length) {
    const environments = useEnvironmentsStore.getState()
    const next = payload.replaceEnvironments
      ? payload.environments
      : mergeByIdOrName(environments.environments, payload.environments)
    environments.setEnvironments(next)
    if (payload.activeEnvId && next.some((env) => env.id === payload.activeEnvId)) {
      useEnvironmentsStore.getState().setActiveEnv(payload.activeEnvId)
    }
  }
  if (payload.flows?.length) {
    const { loadFlowDefinitions, normalizeFlowDefinitions, saveFlowDefinitions } = await import('@/lib/flowStorage')
    const incoming = normalizeFlowDefinitions(payload.flows)
    await saveFlowDefinitions(mergeByIdOrName(await loadFlowDefinitions(), incoming))
  }
  useAppStore.getState().setActiveRail('collections')
}

async function followAgentRun(started: AgentRunStarted): Promise<void> {
  const method = (started.scenario.request?.method || 'GET').toUpperCase() as HttpMethod
  const request = blankRequest(method, `${started.scenario.name || 'Load test'} · agent`)
  request.url = started.scenario.request?.url ?? ''
  // One tab per agent run id: the lab of an earlier run keeps its result.
  request.id = `agent-run-${started.runId}`
  pendingRun = started.runId
  const [{ useAppStore }, { useTabsStore }] = await Promise.all([import('@/stores/app'), import('@/stores/tabs')])
  useAppStore.getState().setActiveRail('collections')
  useTabsStore.getState().openPerformanceTab(request)
  document.dispatchEvent(new CustomEvent(LOADTEST_AGENT_RUN, { detail: started.runId }))
}

/** Starts listening; returns the disposer. */
export function startAgentAppSync(): () => void {
  const offs = [
    Events.On('broker:agent-draft', (event) => { void applyBrokerDraft(event.data as BrokerAgentDraft) }),
    Events.On('loadtest:agent-started', (event) => { void followAgentRun(event.data as AgentRunStarted) }),
    Events.On('database:agent-draft', (event) => { void applyDatabaseDraft(event.data as DatabaseAgentDraft) }),
    Events.On('collections:agent-upsert', (event) => { void applyCollectionsUpsert(event.data as CollectionsAgentUpsert) }),
    Events.On('workspace:agent-import', (event) => { void applyWorkspaceImport(event.data as AgentWorkspaceImport) }),
  ]
  return () => offs.forEach((off) => off())
}
