import { Agents } from '../../bindings/github.com/Andrea-Cavallo/adOmnia/hubagent'
import type { Agent } from '../../bindings/github.com/Andrea-Cavallo/adOmnia/internal/hubagent/models'

export type HubAgentCli = Agent

/** Agent CLIs adOmnia can start; `path` is empty when one is not installed. */
export const listHubAgents = async (): Promise<HubAgentCli[]> => (await Agents()) ?? []
