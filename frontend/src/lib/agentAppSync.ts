// What an external agent (adomnia mcp) changes in the running app: a Broker Studio connection it prepared
// or saved, and a load test it started, which the Performance Lab follows live.
import { Events } from '@wailsio/runtime'
import { saveLastBrokerConnection, upsertBrokerConnectionProfile } from '@/lib/brokerConnections'
import { blankRequest, type HttpMethod } from '@/lib/types'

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
  ]
  return () => offs.forEach((off) => off())
}
