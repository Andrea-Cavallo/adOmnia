import { Events } from '@wailsio/runtime'
import * as Space from '../../bindings/github.com/Andrea-Cavallo/adOmnia/agentspace'
import * as Models from '../../bindings/github.com/Andrea-Cavallo/adOmnia/airequests'
import type { Activity, Agent, Opened, Project, ProjectView, Refs, Running, Session } from '../../bindings/github.com/Andrea-Cavallo/adOmnia/internal/agentspace/models'
import { AgentView, type AgentWindow } from '../../bindings/github.com/Andrea-Cavallo/adOmnia/internal/panelwindow/models'
import type { Abilities, Profile } from '../../bindings/github.com/Andrea-Cavallo/adOmnia/internal/hubagent/models'

export type SpaceAgent = Agent
export type SpaceAbilities = Abilities
export type SpaceProfile = Profile
export type SpaceRefs = Refs
export { AgentView }
export type { Activity, AgentWindow, Opened, Project, ProjectView, Running, Session }

export const agentSpace = Space

export interface LocalModel { id: string; weakTools?: boolean }
export interface LocalServer { name: string; baseUrl: string; models: LocalModel[] }

/** Local model servers answering now, found by the same probe as AI Studio. */
export async function discoverLocalServers(): Promise<LocalServer[]> {
  const found = JSON.parse(await Models.DiscoverLocalModels()) as { servers?: LocalServer[] }
  return (found.servers ?? []).map((server) => ({ ...server, models: server.models ?? [] }))
}

export const agentWindowKey = (view: AgentView, agentId: string) => `agent-${view}-${agentId}`

/** The agents of a session changed, here, in another window or by themselves (end of full access). */
export const onAgentSpaceChanged = (callback: (sessionId: string) => void): (() => void) =>
  Events.On('agentspace:changed', (event) => callback(String(event.data)))

export const onAgentActivity = (callback: (activity: Activity) => void): (() => void) =>
  Events.On('agentspace:activity', (event) => callback(event.data as Activity))

/** Keys of every module, tool and agent window open now. */
export const onWindowsChanged = (callback: (keys: string[]) => void): (() => void) =>
  Events.On('panelwindow:changed', (event) => callback(Array.isArray(event.data) ? event.data.map(String) : []))
