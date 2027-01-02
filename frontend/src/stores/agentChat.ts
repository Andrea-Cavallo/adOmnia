import { create, type StoreApi, type UseBoundStore } from 'zustand'
import { prepareStudioChat, type StudioChatContext } from '@/lib/code-studio/studioChatContext'
import { createAIRedactor } from '@/lib/aiRedaction'
import { studioToast } from './codeStudioToast'
import type {
  MilkChatEvent,
  MilkCommand,
  MilkCommandEvent,
  MilkElicitationEvent,
  MilkHistoryMessage,
  MilkNotificationToast,
  MilkPermissionEvent,
  MilkPromptRequest,
  MilkPromptResponse,
  MilkRouteInfo,
  MilkSessionSummary,
  MilkSettings,
  MilkStatus,
  MilkToolUpdate,
} from '@/lib/milk-api'

/**
 * Chat with an ACP agent hosted by the backend (milk, Claude Code). The Go side is one
 * client (internal/milk) for every agent, so the store is one factory too.
 */
export interface AgentChatApi {
  /** Only adapters restricted to a local inference endpoint may set this. */
  localProvider?: boolean
  status: () => Promise<MilkStatus>
  settings: () => Promise<MilkSettings>
  saveSettings: (settings: MilkSettings) => Promise<MilkSettings>
  restart: () => Promise<void>
  setWorkspace: (root: string) => Promise<void>
  prompt: (request: MilkPromptRequest) => Promise<MilkPromptResponse>
  cancelPrompt: (token: string) => Promise<void>
  resetSession: (root: string) => Promise<void>
  respondPermission: (requestId: string, allow: boolean) => Promise<void>
  /** Answers with the agent's exact option id (allow_always, reject_always…). */
  respondPermissionChoice: (requestId: string, optionId: string) => Promise<void>
  /** Answers a question of the agent: accept with the form values, or decline. */
  respondElicitation?: (requestId: string, action: string, content: Record<string, unknown>) => Promise<void>
  /** Adds a message to the running turn (only agents whose status announces steering). */
  steer?: (token: string, message: string) => Promise<void>
  /** Saved conversations of a project (only agents with session persistence). */
  listSessions?: (root: string) => Promise<MilkSessionSummary[]>
  /** Resumes a saved conversation and returns its replayed history. */
  resumeSession?: (root: string, sessionId: string) => Promise<MilkHistoryMessage[]>
  /** Deletes a saved conversation. */
  deleteSession?: (sessionId: string) => Promise<void>
  subscribe: (handlers: {
    status: (status: MilkStatus) => void
    chat: (event: MilkChatEvent) => void
    permission: (event: MilkPermissionEvent) => void
    permissionResolved: (requestId: string) => void
    commands?: (event: MilkCommandEvent) => void
    notification?: (event: MilkNotificationToast) => void
    elicitation?: (event: MilkElicitationEvent) => void
    elicitationResolved?: (requestId: string) => void
    /** The replayed history of a conversation the agent adopted on session/new. */
    history?: (event: { root: string; sessionId: string; messages: MilkHistoryMessage[] }) => void
  }) => () => void
  /** Only agents adOmnia can download itself (milk). */
  install?: () => Promise<MilkStatus>
}

export interface AgentToolActivity {
  toolCallId: string
  name: string
  status: string
  rawOutput?: string
}

export interface AgentChatMessage {
  plan?: MilkChatEvent['plan']
  context?: string[]
  id: string
  role: 'user' | 'assistant'
  content: string
  /** The model's reasoning (agent_thought_chunk), kept apart from the answer. */
  thought?: string
  tools?: AgentToolActivity[]
  route?: MilkRouteInfo
  stopped?: boolean
  /** A turn milk started itself (background agent follow-up), not a user prompt. */
  ambient?: boolean
}

export interface AgentChatThread {
  messages: AgentChatMessage[]
  busyToken: string | null
  error: string | null
}

export interface AgentChatState {
  status: MilkStatus | null
  settings: MilkSettings | null
  busy: boolean
  error: string | null
  dialogOpen: boolean
  chatThreads: Record<string, AgentChatThread>
  permissions: MilkPermissionEvent[]
  /** Forms the agent is waiting on. */
  questions: MilkElicitationEvent[]
  /** Slash commands advertised by the agent, per project root. */
  commandsByRoot: Record<string, MilkCommand[]>
  /** The agent keeps saved conversations resumable from the history picker. */
  historyEnabled: boolean
  ensure: () => Promise<void>
  saveSettings: (settings: MilkSettings) => Promise<boolean>
  setEnabled: (enabled: boolean) => Promise<boolean>
  restart: () => Promise<void>
  /** Downloads the agent (milk only), then enables and starts it. */
  install: () => Promise<void>
  setDialogOpen: (open: boolean) => void
  setWorkspace: (root: string) => Promise<void>
  sendChat: (root: string, message: string, context?: StudioChatContext) => Promise<boolean>
  /** Adds a message to the turn that is running; false when it could not join. */
  steerChat: (root: string, message: string) => Promise<boolean>
  stopChat: (root: string) => Promise<void>
  newChat: (root: string, resetSession?: boolean) => Promise<void>
  respondPermission: (requestId: string, allow: boolean) => Promise<void>
  /** Answers with the agent's exact option id (allow_always, reject_always…). */
  respondPermissionChoice: (requestId: string, optionId: string) => Promise<void>
  respondQuestion: (requestId: string, action: string, content?: Record<string, unknown>) => Promise<void>
  /** The saved conversations of a project, newest first. */
  listHistory: (root: string) => Promise<MilkSessionSummary[]>
  /** Replaces the thread with a saved conversation's history. */
  resumeHistory: (root: string, sessionId: string) => Promise<boolean>
  /** Deletes a saved conversation. */
  deleteHistory: (sessionId: string) => Promise<boolean>
}

export type AgentChatStore = UseBoundStore<StoreApi<AgentChatState>>

const messageOf = (error: unknown) => (error instanceof Error ? error.message : String(error))
const emptyThread = (): AgentChatThread => ({ messages: [], busyToken: null, error: null })
const uuid = () => typeof crypto !== 'undefined' && 'randomUUID' in crypto ? crypto.randomUUID() : `${Date.now()}-${Math.random().toString(16).slice(2)}` // NOSONAR -- degraded fallback for runtimes without the Web Crypto API: no secure RNG exists there and the id only labels local chat state

function upsertTool(tools: AgentToolActivity[] | undefined, update: MilkToolUpdate): AgentToolActivity[] {
  const list = tools ?? []
  if (!list.some((tool) => tool.toolCallId === update.toolCallId)) {
    return [...list, { toolCallId: update.toolCallId, name: update.name, status: update.status, rawOutput: update.rawOutput }]
  }
  // ACP v1 updates carry only what changed: an empty name or status keeps the previous one.
  return list.map((tool) => (tool.toolCallId === update.toolCallId
    ? { ...tool, name: update.name || tool.name, status: update.status || tool.status, rawOutput: update.rawOutput || tool.rawOutput }
    : tool))
}

export function applyAgentChatEvent(threads: Record<string, AgentChatThread>, event: MilkChatEvent): Record<string, AgentChatThread> {
  if (event.sessionKey) return threads
  const match = Object.entries(threads).find(([, thread]) => thread.busyToken === event.token)
  let root: string
  let thread: AgentChatThread
  if (match) {
    [root, thread] = match
  } else {
    // milk can open a turn by itself when a background agent finishes: the first
    // update is a `begin` with no user message in this thread. Show it as an
    // assistant-only turn instead of dropping the jobs' report.
    if (event.kind !== 'begin' || !event.root) return threads
    const current = threads[event.root] ?? emptyThread()
    if (current.busyToken) return threads
    root = event.root
    thread = {
      messages: [...current.messages, { id: `${event.token}-assistant`, role: 'assistant', content: '', ambient: true }],
      busyToken: event.token,
      error: null,
    }
  }
  const assistantId = `${event.token}-assistant`
  const patch = (transform: (message: AgentChatMessage) => AgentChatMessage): AgentChatMessage[] =>
    thread.messages.map((message) => (message.id === assistantId ? transform(message) : message))

  let messages = thread.messages
  switch (event.kind) {
    case 'plan':
      messages = patch(message => ({ ...message, plan: event.plan ?? [] }))
      break
    case 'text':
      messages = patch((message) => ({ ...message, content: message.content + (event.reply ?? '') }))
      break
    case 'thought':
      messages = patch((message) => ({ ...message, thought: (message.thought ?? '') + (event.reply ?? '') }))
      break
    case 'tool':
      if (event.tool) {
        const tool = event.tool
        // After a message joined the turn, a tool started before it still belongs to the earlier part.
        const earlier = thread.messages.find((message) => message.id.startsWith(`${event.token}-part-`) && message.tools?.some((entry) => entry.toolCallId === tool.toolCallId))
        messages = earlier
          ? thread.messages.map((message) => (message === earlier ? { ...message, tools: upsertTool(message.tools, tool) } : message))
          : patch((message) => ({ ...message, tools: upsertTool(message.tools, tool) }))
      }
      break
    case 'route':
      if (event.route) messages = patch((message) => ({ ...message, route: event.route! }))
      break
    case 'warning':
      messages = patch((message) => ({ ...message, content: message.content ? `${message.content}\n\n⚠ ${event.reply ?? ''}` : `⚠ ${event.reply ?? ''}` }))
      break
  }

  const ended = event.kind === 'end'
  const failed = event.kind === 'error'
  const next: AgentChatThread = {
    ...thread,
    messages: ended ? patch((message) => ({ ...message, stopped: event.stopReason === 'cancelled' })) : messages,
    busyToken: ended || failed ? null : thread.busyToken,
    error: failed ? event.error ?? null : thread.error,
  }
  return { ...threads, [root]: next }
}

/** The user's Stop is not a failure: the assistant message is marked stopped, with no error banner. */
function stoppedThread(thread: AgentChatThread, token: string): AgentChatThread {
  return { ...thread, busyToken: null, error: null, messages: thread.messages.map((entry) => (entry.id === `${token}-assistant` ? { ...entry, stopped: true } : entry)) }
}

/** Shows a message that joined the running turn: what the agent said so far stays above it, the rest goes below. */
export function withSteeredMessage(thread: AgentChatThread, token: string, content: string): AgentChatThread {
  const assistantId = `${token}-assistant`
  const part = uuid()
  return {
    ...thread,
    messages: thread.messages.flatMap((message): AgentChatMessage[] => {
      if (message.id !== assistantId) return [message]
      const started = message.content || message.thought || message.tools?.length || message.plan?.length
      return [
        ...(started ? [{ ...message, id: `${token}-part-${part}` }] : []),
        { id: `${token}-user-${part}`, role: 'user', content },
        { id: assistantId, role: 'assistant', content: '', ambient: message.ambient },
      ]
    }),
  }
}

/** A replayed history message becomes a plain thread message. */
function historyMessage(message: MilkHistoryMessage): AgentChatMessage {
  return { id: message.id, role: message.role === 'user' ? 'user' : 'assistant', content: message.content, thought: message.thought || undefined, tools: message.tools }
}

/**
 * Merges an adopted session's replayed history into the thread. The replay is
 * the conversation the agent just resumed: it replaces everything the thread
 * shows of it — but only then. Once the thread shows live conversation of its
 * own (any message outside the running turn), a later replay is ignored: the
 * display stays what the user saw, and the agent's memory needs no mirror.
 * Idempotent — a second replay of the same history changes nothing.
 */
export function applyAgentHistory(threads: Record<string, AgentChatThread>, event: { root: string; messages: MilkHistoryMessage[] }): Record<string, AgentChatThread> {
  const thread = threads[event.root] ?? emptyThread()
  const busy = thread.busyToken
  const inFlight = busy ? thread.messages.filter((message) => message.id.startsWith(`${busy}-`)) : []
  if (inFlight.length !== thread.messages.length) return threads
  const kept = new Set(inFlight.map((message) => message.id))
  const replay = event.messages.filter((message) => message.id && !kept.has(message.id)).map(historyMessage)
  if (!replay.length) return threads
  return { ...threads, [event.root]: { ...thread, messages: [...replay, ...inFlight] } }
}

export function createAgentChatStore(api: AgentChatApi): AgentChatStore {
  let subscribed = false
  // Turns the user stopped: the agent answers a cancel with an error ("Cancelled by user", a JSON-RPC
  // cancel code…) that must not reach the chat as a failure. Cleared when the turn's call returns.
  const stopped = new Set<string>()

  return create<AgentChatState>((set, get) => {
    const run = async (action: () => Promise<void>): Promise<boolean> => {
      set({ busy: true, error: null })
      try {
        await action()
        return true
      } catch (error) {
        set({ error: messageOf(error) })
        return false
      } finally {
        set({ busy: false })
      }
    }

    return {
      status: null,
      settings: null,
      busy: false,
      error: null,
      dialogOpen: false,
      chatThreads: {},
      permissions: [],
      questions: [],
      commandsByRoot: {},
      historyEnabled: !!api.listSessions,

      ensure: async () => {
        set({ error: null })
        if (!subscribed) {
          subscribed = true
          api.subscribe({
            status: (status) => set({ status }),
            chat: (event) => set((state) => ({
              chatThreads: applyAgentChatEvent(state.chatThreads, event.kind === 'error' && stopped.has(event.token) ? { ...event, kind: 'end', stopReason: 'cancelled', error: undefined } : event),
            })),
            permission: (event) => set((state) => ({ permissions: [...state.permissions, event] })),
            permissionResolved: (requestId) => set((state) => ({ permissions: state.permissions.filter((entry) => entry.requestId !== requestId) })),
            commands: (event) => set((state) => ({ commandsByRoot: { ...state.commandsByRoot, [event.root]: event.commands } })),
            notification: (event) => studioToast(event.commandHint ? `${event.body} (${event.commandHint})` : event.body, 'info'),
            elicitation: (event) => set((state) => ({ questions: [...state.questions, event] })),
            elicitationResolved: (requestId) => set((state) => ({ questions: state.questions.filter((entry) => entry.requestId !== requestId) })),
            history: (event) => set((state) => ({ chatThreads: applyAgentHistory(state.chatThreads, event) })),
          })
        }
        try {
          const [status, settings] = await Promise.all([api.status(), api.settings()])
          set({ status, settings, error: null })
        } catch (error) {
          set({ error: messageOf(error) })
        }
      },

      saveSettings: (settings) => run(async () => set({ settings: await api.saveSettings(settings) })),

      setEnabled: async (enabled) => {
        try {
          const settings = get().settings ?? await api.settings()
          return await get().saveSettings({ ...settings, enabled })
        } catch (error) { set({ error: messageOf(error) }); return false }
      },

      restart: async () => { await run(api.restart) },
      install: async () => {
        const install = api.install
        if (!install) return
        await run(async () => {
          const status = await install()
          set({ status, settings: await api.settings() })
        })
      },
      setDialogOpen: (dialogOpen) => set({ dialogOpen, error: null }),

      setWorkspace: async (root) => {
        if (!root) return
        await api.setWorkspace(root).catch(() => undefined)
      },

      sendChat: async (root, rawMessage, context) => {
        const chatContext = context ?? { includeDocument: true, includeWorkspace: true }
        const message = rawMessage.trim()
        if (!message) return false
        const thread = get().chatThreads[root] ?? emptyThread()
        if (thread.busyToken) return false
        const token = uuid()
        set((state) => ({
          chatThreads: {
            ...state.chatThreads,
            [root]: {
              ...thread,
              error: null,
              busyToken: token,
              messages: [
                ...thread.messages,
                { id: `${token}-user`, role: 'user', content: message },
                { id: `${token}-assistant`, role: 'assistant', content: '' },
              ],
            },
          },
        }))
        try {
          const prepared = await prepareStudioChat(root, message, chatContext, !api.localProvider, api.localProvider)
          set((state) => {
            const current = state.chatThreads[root]
            if (!current || current.busyToken !== token) return state
            return { chatThreads: { ...state.chatThreads, [root]: { ...current, messages: current.messages.map((entry) => entry.id === `${token}-user` ? { ...entry, context: prepared.labels } : entry) } } }
          })
          if (get().chatThreads[root]?.busyToken !== token) return false
          await api.prompt({ token, root, message: prepared.message, images: (chatContext.attachments ?? []).filter(item => item.kind === 'image').map(item => ({ name: item.name, mimeType: item.mimeType, data: item.data ?? '' })) })
          stopped.delete(token)
          // The turn is over even if the agent never sent its closing update.
          set((state) => {
            const current = state.chatThreads[root]
            if (!current || current.busyToken !== token) return state
            return { chatThreads: { ...state.chatThreads, [root]: { ...current, busyToken: null } } }
          })
          return true
        } catch (error) {
          const text = messageOf(error)
          const stoppedByUser = stopped.delete(token)
          set((state) => {
            const current = state.chatThreads[root]
            if (!current || current.busyToken !== token) return state
            return { chatThreads: { ...state.chatThreads, [root]: stoppedByUser ? stoppedThread(current, token) : { ...current, busyToken: null, error: text } } }
          })
          return false
        }
      },

      steerChat: async (root, rawMessage) => {
        const message = rawMessage.trim()
        const token = get().chatThreads[root]?.busyToken
        if (!message || !token || !api.steer) return false
        try {
          await api.steer(token, createAIRedactor().redact(message))
          set((state) => {
            const current = state.chatThreads[root]
            return current ? { chatThreads: { ...state.chatThreads, [root]: withSteeredMessage(current, token, message) } } : state
          })
          return true
        } catch (error) {
          studioToast(messageOf(error), 'error')
          return false
        }
      },

      stopChat: async (root) => {
        const token = get().chatThreads[root]?.busyToken
        if (!token) return
        stopped.add(token)
        await api.cancelPrompt(token).catch(() => undefined)
        set((state) => {
          const current = state.chatThreads[root]
          if (!current || current.busyToken !== token) return state
          return { chatThreads: { ...state.chatThreads, [root]: stoppedThread(current, token) } }
        })
      },

      newChat: async (root, resetSession = true) => {
        const current = get().chatThreads[root]
        if (current?.busyToken) await get().stopChat(root)
        // A new chat is a new agent session: the old one would still remember the conversation.
        if (resetSession) await api.resetSession(root).catch(() => undefined)
        set((state) => ({ chatThreads: { ...state.chatThreads, [root]: emptyThread() } }))
      },

      respondPermission: async (requestId, allow) => {
        set((state) => ({ permissions: state.permissions.filter((entry) => entry.requestId !== requestId) }))
        await api.respondPermission(requestId, allow).catch(() => undefined)
      },

      respondPermissionChoice: async (requestId, optionId) => {
        set((state) => ({ permissions: state.permissions.filter((entry) => entry.requestId !== requestId) }))
        await api.respondPermissionChoice(requestId, optionId).catch(() => undefined)
      },

      respondQuestion: async (requestId, action, content = {}) => {
        set((state) => ({ questions: state.questions.filter((entry) => entry.requestId !== requestId) }))
        await api.respondElicitation?.(requestId, action, content).catch(() => undefined)
      },

      listHistory: async (root) => {
        try {
          return await api.listSessions?.(root) ?? []
        } catch {
          return []
        }
      },

      resumeHistory: async (root, sessionId) => {
        const resume = api.resumeSession
        if (!resume || get().chatThreads[root]?.busyToken) return false
        try {
          const messages = await resume(root, sessionId)
          set((state) => ({
            chatThreads: { ...state.chatThreads, [root]: { ...emptyThread(), messages: messages.map(historyMessage) } },
          }))
          return true
        } catch (error) {
          set((state) => ({
            chatThreads: { ...state.chatThreads, [root]: { ...(state.chatThreads[root] ?? emptyThread()), error: messageOf(error) } },
          }))
          return false
        }
      },

      deleteHistory: async (sessionId) => {
        try {
          await api.deleteSession?.(sessionId)
          return true
        } catch {
          return false
        }
      },
    }
  })
}
