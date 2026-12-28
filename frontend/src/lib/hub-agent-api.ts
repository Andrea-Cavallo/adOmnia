import { Agents, List, Open, Preview } from '../../bindings/github.com/Andrea-Cavallo/adOmnia/hubagent'
import type { Agent, Plan, Request as HubAgentRequest, Session as HubAgentSession } from '../../bindings/github.com/Andrea-Cavallo/adOmnia/internal/hubagent/models'

export type { HubAgentRequest, HubAgentSession }
export type HubAgentCli = Agent
export type HubAgentPlan = Plan

/** Agent CLIs adOmnia can start; `path` is empty when one is not installed. */
export const listHubAgents = async (): Promise<HubAgentCli[]> => (await Agents()) ?? []
/** The plan Open runs for the same request. */
export const previewHubAgent = (request: HubAgentRequest): Promise<HubAgentPlan> => Preview(request)
export const openHubAgent = (request: HubAgentRequest): Promise<HubAgentSession> => Open(request)
/** Agent terminals still open in the backend, oldest first. */
export const listHubAgentSessions = async (): Promise<HubAgentSession[]> => (await List()) ?? []
