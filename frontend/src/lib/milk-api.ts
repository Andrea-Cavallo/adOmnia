import * as MilkBindings from '../../bindings/github.com/Andrea-Cavallo/adOmnia/milk'
import { Events } from '@wailsio/runtime'
import type {
  AgentsInfo,
  PromptRequest,
  PromptResponse,
  MCPServer,
  Settings,
  Status,
  SessionControls,
} from '../../bindings/github.com/Andrea-Cavallo/adOmnia/internal/milk/models'

export type MilkStatus = Status
export type AgentSessionControls = SessionControls
export const getMilkSessionControls = (root: string): Promise<AgentSessionControls> => MilkBindings.SessionControls(root)
export const setMilkSessionControl = (root: string, id: string, value: unknown): Promise<AgentSessionControls> => MilkBindings.SetSessionControl(root, id, value)
export type MilkSettings = Settings
export type MilkAgentsInfo = AgentsInfo
export type MilkAgentRole = 'primary' | 'escalation'
export type MilkPromptRequest = PromptRequest
export type MilkPromptResponse = PromptResponse

export interface MilkToolUpdate {
  toolCallId: string
  name: string
  status: string
  rawOutput?: string
}

export interface MilkRouteInfo {
  agent: string
  target: string
  reason: string
}

/** A slash command the agent advertises (ACP available_commands_update). */
export interface MilkCommand {
  name: string
  description: string
  hint?: string
}

export interface MilkCommandEvent {
  root: string
  sessionId: string
  commands: MilkCommand[]
}

export interface MilkChatEvent {
  token: string
  root: string
  sessionId?: string
  sessionKey?: string
  kind: 'begin' | 'text' | 'thought' | 'tool' | 'end' | 'route' | 'warning' | 'error' | 'plan'
  plan?: { content: string; status: string; priority?: string }[]
  reply?: string
  tool?: MilkToolUpdate
  route?: MilkRouteInfo
  error?: string
  stopReason?: string
}

export interface MilkPermissionOption {
  optionId: string
  name?: string
  kind?: string
}

export interface MilkPermissionEvent {
  requestId: string
  sessionId: string
  sessionKey?: string
  toolCallId: string
  title: string
  description: string
  options: MilkPermissionOption[]
  /** read, write, shell, network or other: what the agent asks to do. */
  category?: string
}

/** A question of the agent (ACP elicitation/create), answered with a form in the chat. */
export interface MilkElicitationEvent {
  requestId: string
  sessionId: string
  root: string
  message: string
  /** The agent's JSON Schema, unchecked: read it with agentFormFields. */
  schema: unknown
}

/** A turn-unrelated toast the agent sends over _milk/notification (ADR-0048). */
export interface MilkNotificationToast {
  severity?: string
  commandHint?: string
  body: string
}

export const getMilkStatus = (): Promise<MilkStatus> => MilkBindings.Status()
export const getMilkSettings = (): Promise<MilkSettings> => MilkBindings.Settings()
export const saveMilkSettings = (settings: MilkSettings): Promise<MilkSettings> => MilkBindings.SaveSettings(settings)
export type MilkMCPServer = MCPServer
export const getMcpServers = (): Promise<MilkMCPServer[]> => MilkBindings.MCPServers()
export const saveMcpServers = (servers: MilkMCPServer[]): Promise<MilkMCPServer[]> => MilkBindings.SaveMCPServers(servers)
export const getMilkAgents = (): Promise<MilkAgentsInfo> => MilkBindings.Agents()
export const assignMilkProvider = (id: string, role: MilkAgentRole): Promise<MilkAgentsInfo> => MilkBindings.UseProvider(id, role)
export const installMilk = (): Promise<MilkStatus> => MilkBindings.Install()
export const restartMilk = (): Promise<void> => MilkBindings.Restart()
export const getMilkLog = (): Promise<string[]> => MilkBindings.Log()
export const setMilkWorkspace = (root: string): Promise<void> => MilkBindings.SetActiveWorkspace(root)
export const sendMilkPrompt = (request: MilkPromptRequest): Promise<MilkPromptResponse> => MilkBindings.Prompt(request)
export const cancelMilkPrompt = (token: string): Promise<void> => MilkBindings.CancelPrompt(token)
export const resetMilkSession = (root: string): Promise<void> => MilkBindings.ResetSession(root)
export const cancelMilkSession = (sessionId: string): Promise<void> => MilkBindings.CancelSession(sessionId)
/** Permission rules of a project, applied to every agent (milk, Claude Code, Pi) on top of its own. */
export const getProjectPermissionRules = async (root: string): Promise<Record<string, string>> => clean(await MilkBindings.ProjectPermissionRules(root))
export const saveProjectPermissionRules = async (root: string, rules: Record<string, string>): Promise<Record<string, string>> => clean(await MilkBindings.SaveProjectPermissionRules(root, rules))
const clean = (rules: Record<string, string | undefined> | null | undefined): Record<string, string> =>
  Object.fromEntries(Object.entries(rules ?? {}).filter((entry): entry is [string, string] => typeof entry[1] === 'string'))
export const respondMilkElicitation = (requestId: string, action: string, content: Record<string, unknown>): Promise<void> => MilkBindings.RespondElicitation(requestId, action, content)
export const respondMilkPermission = (requestId: string, allow: boolean): Promise<void> => MilkBindings.RespondPermission(requestId, allow)
/** Answers a permission request with the agent's exact option (also allow_always/reject_always). */
export const respondMilkPermissionChoice = (requestId: string, optionId: string): Promise<void> => MilkBindings.RespondPermissionChoice(requestId, optionId)

/** One saved conversation of a project, as session/list returns it. */
export interface MilkSessionSummary {
  sessionId: string
  title?: string
  /** RFC 3339 timestamp of the last turn. */
  updatedAt?: string
}

/** One message of the history replayed on session/resume: mirrors the thread's chat messages. */
export interface MilkHistoryMessage {
  id: string
  /** user | assistant (the wire type is a bare string). */
  role: string
  content: string
  thought?: string
  tools?: MilkToolUpdate[]
}

/** The replayed history of an adopted session (session/new without fresh). */
export interface MilkHistoryEvent {
  root: string
  sessionId: string
  messages: MilkHistoryMessage[]
}

/** The saved conversations of a project (session/list). */
export const listMilkSessions = (root: string): Promise<MilkSessionSummary[]> => MilkBindings.ListSessions(root)
/** Resumes a saved conversation (session/resume) and returns its replayed history. */
export const resumeMilkSession = (root: string, sessionId: string): Promise<MilkHistoryMessage[]> => MilkBindings.ResumeSession(root, sessionId)
/** Deletes a saved conversation (session/delete). */
export const deleteMilkSession = (sessionId: string): Promise<void> => MilkBindings.DeleteSession(sessionId)

export interface AgentEventHandlers {
  status: (status: MilkStatus) => void
  chat: (event: MilkChatEvent) => void
  permission: (event: MilkPermissionEvent) => void
  /** The backend answered, timed out or dropped the request. */
  permissionResolved: (requestId: string) => void
  /** The agent advertised its slash commands for a project. */
  commands?: (event: MilkCommandEvent) => void
  /** A turn-unrelated toast from the agent (_milk/notification). */
  notification?: (event: MilkNotificationToast) => void
  /** The agent asks something with a form. */
  elicitation?: (event: MilkElicitationEvent) => void
  /** The question was answered, timed out or its turn was stopped. */
  elicitationResolved?: (requestId: string) => void
  /** The replayed history of a conversation the agent adopted on session/new. */
  history?: (event: MilkHistoryEvent) => void
}

/** Events of an ACP agent hosted by internal/milk: `<prefix>.status`, `<prefix>.chat`, … */
export function subscribeAgentEvents(prefix: string, handlers: AgentEventHandlers): () => void {
  const offs = [
    Events.On(`${prefix}.status`, (event) => handlers.status(event.data as MilkStatus)),
    Events.On(`${prefix}.chat`, (event) => handlers.chat(event.data as MilkChatEvent)),
    Events.On(`${prefix}.permission`, (event) => handlers.permission(event.data as MilkPermissionEvent)),
    Events.On(`${prefix}.permissionResolved`, (event) => handlers.permissionResolved((event.data as { requestId: string }).requestId)),
  ]
  if (handlers.commands) offs.push(Events.On(`${prefix}.commands`, (event) => handlers.commands!(event.data as MilkCommandEvent)))
  if (handlers.notification) offs.push(Events.On(`${prefix}.notification`, (event) => handlers.notification!(event.data as MilkNotificationToast)))
  if (handlers.elicitation) offs.push(Events.On(`${prefix}.elicitation`, (event) => handlers.elicitation!(event.data as MilkElicitationEvent)))
  if (handlers.elicitationResolved) offs.push(Events.On(`${prefix}.elicitationResolved`, (event) => handlers.elicitationResolved!((event.data as { requestId: string }).requestId)))
  if (handlers.history) offs.push(Events.On(`${prefix}.history`, (event) => handlers.history!(event.data as MilkHistoryEvent)))
  return () => offs.forEach((off) => off())
}

export const subscribeMilkEvents = (handlers: AgentEventHandlers): (() => void) => subscribeAgentEvents('milk', handlers)
