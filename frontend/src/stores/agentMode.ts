import { create } from 'zustand'
import {
  ApprovalDecision,
  cancelTurn,
  createThread,
  getThread,
  getTurns,
  listThreads,
  pendingApprovals,
  removeThread,
  resolveApproval,
  startTurn,
  subscribeAgentModeEvents,
  type AgentStreamDelta,
  type PendingApproval,
  type Thread,
  type ThreadRef,
  type ThreadScope,
  type ThreadSummary,
  type Turn,
} from '@/lib/agentMode-api'

/** Tool names the agent runtime exposes (internal/agentmode/tools.go). */
export const AGENT_TOOLS = [
  'collection_list_requests',
  'collection_get_request',
  'collection_list_environments',
  'run_request',
  'send_request',
] as const

export interface AgentThreadConfig {
  title: string
  collectionId: string
  environmentId: string
  connectionId: string
  model: string
  /** 'ask' approves every tool call; 'auto' bypasses approval for AllowedTools. */
  mode: 'ask' | 'auto'
  allowedTools: string[]
  allowedHosts: string[]
}

interface AgentToolActivity {
  id: string
  name: string
  input?: string
  status: 'running' | 'done'
  /** Step that produced the call: a delta of a later step settles it. */
  step: number
}

interface AgentModeState {
  scope: ThreadScope | null
  threads: ThreadSummary[]
  activeRef: ThreadRef | null
  activeThread: Thread | null
  turns: Turn[]
  /** Text and tool activity streamed by the running turn. */
  streamingText: string
  streamingTools: AgentToolActivity[]
  busy: boolean
  error: string | null
  approvals: PendingApproval[]
  loaded: boolean

  init: (scope: ThreadScope) => Promise<void>
  newThread: (config: AgentThreadConfig) => Promise<boolean>
  selectThread: (ref: ThreadRef) => Promise<void>
  sendPrompt: (prompt: string, maxSteps: number) => Promise<boolean>
  cancel: () => Promise<void>
  respondApproval: (approval: PendingApproval, allow: boolean) => Promise<void>
  deleteActiveThread: () => Promise<boolean>
}

const messageOf = (error: unknown) => (error instanceof Error ? error.message : String(error))

const uuid = () =>
  typeof crypto !== 'undefined' && 'randomUUID' in crypto
    ? crypto.randomUUID()
    : `t-${Date.now()}-${Math.random().toString(16).slice(2)}`

let unsubscribeEvents: (() => void) | null = null

function ensureSubscribed() {
  // Re-subscribing on every init keeps the handlers bound to the current store
  // state and survives a renderer reload; the previous subscription is dropped.
  unsubscribeEvents?.()
  unsubscribeEvents = subscribeAgentModeEvents({
    delta: (delta: AgentStreamDelta) => {
      const state = useAgentModeStore.getState()
      if (!state.activeRef || delta.chatId !== state.activeRef.chatId) return
      // Deltas arrive in step order: a delta from a later step means every tool
      // call of the earlier steps has finished, so settle those entries instead
      // of leaving them marked running until the whole turn ends.
      const settle = (tools: AgentToolActivity[]) =>
        tools.map((tool) => (tool.step < delta.step ? { ...tool, status: 'done' as const } : tool))
      if (delta.type === 'text' && delta.text) {
        useAgentModeStore.setState({
          streamingText: state.streamingText + delta.text,
          streamingTools: settle(state.streamingTools),
        })
        return
      }
      if (delta.id || delta.name) {
        const id = delta.id ?? delta.name ?? 'tool'
        const tools = settle(state.streamingTools)
        const existing = tools.findIndex((tool) => tool.id === id)
        const activity: AgentToolActivity = {
          id,
          name: delta.name ?? 'tool',
          input: delta.input,
          status: 'running',
          step: delta.step,
        }
        if (existing >= 0) tools[existing] = { ...tools[existing], ...activity }
        else tools.push(activity)
        useAgentModeStore.setState({ streamingTools: tools })
      }
    },
    turnFinished: (turn: Turn) => {
      const state = useAgentModeStore.getState()
      if (!state.activeRef || turn.chatId !== state.activeRef.chatId) return
      useAgentModeStore.setState({ busy: false, streamingText: '', streamingTools: [] })
      void state.selectThread(state.activeRef)
    },
    approvalPending: (approval) => {
      const state = useAgentModeStore.getState()
      if (state.approvals.some((a) => a.toolUseId === approval.toolUseId && a.turnId === approval.turnId)) return
      useAgentModeStore.setState({ approvals: [...state.approvals, approval] })
    },
    approvalResolved: (approval) => {
      useAgentModeStore.setState((state) => ({
        approvals: state.approvals.filter((a) => !(a.toolUseId === approval.toolUseId && a.turnId === approval.turnId)),
      }))
    },
  })
}

export const useAgentModeStore = create<AgentModeState>((set, get) => ({
  scope: null,
  threads: [],
  activeRef: null,
  activeThread: null,
  turns: [],
  streamingText: '',
  streamingTools: [],
  busy: false,
  error: null,
  approvals: [],
  loaded: false,

  init: async (scope) => {
    ensureSubscribed()
    set({ scope, error: null })
    try {
      const [threads, approvals] = await Promise.all([listThreads(scope), pendingApprovals(scope)])
      set({ threads, approvals, loaded: true })
    } catch (error) {
      set({ error: messageOf(error), loaded: true })
    }
  },

  newThread: async (config) => {
    const scope = get().scope
    if (!scope) return false
    const thread: Partial<Thread> = {
      id: uuid(),
      workspace: scope.workspace,
      workspaceId: scope.workspaceId,
      title: config.title,
      collection: config.collectionId,
      environment: config.environmentId,
      connectionId: config.connectionId,
      model: config.model,
      mode: config.mode,
      allowedTools: config.allowedTools,
      allowedHosts: config.allowedHosts,
    }
    try {
      const created = await createThread(thread)
      const ref: ThreadRef = { chatId: created.id, workspace: created.workspace, workspaceId: created.workspaceId }
      set({ activeRef: ref, activeThread: created, turns: [], streamingText: '', streamingTools: [], error: null })
      const threads = await listThreads(scope)
      set({ threads })
      return true
    } catch (error) {
      set({ error: messageOf(error) })
      return false
    }
  },

  selectThread: async (ref) => {
    set({ activeRef: ref, busy: false, streamingText: '', streamingTools: [], error: null })
    try {
      const [thread, turns] = await Promise.all([getThread(ref), getTurns(ref)])
      set({ activeThread: thread, turns })
    } catch (error) {
      set({ error: messageOf(error) })
    }
  },

  sendPrompt: async (prompt, maxSteps) => {
    const ref = get().activeRef
    if (!ref || get().busy) return false
    set({ busy: true, error: null, streamingText: '', streamingTools: [] })
    try {
      await startTurn({ ref, prompt, maxSteps })
      return true
    } catch (error) {
      set({ busy: false, error: messageOf(error) })
      return false
    }
  },

  cancel: async () => {
    const ref = get().activeRef
    if (!ref) return
    try {
      await cancelTurn(ref)
    } catch (error) {
      set({ error: messageOf(error) })
    }
  },

  respondApproval: async (approval, allow) => {
    try {
      await resolveApproval(approval.ref, approval.turnId, approval.toolUseId ?? '', allow ? ApprovalDecision.ApprovalAllow : ApprovalDecision.ApprovalDeny)
      set((state) => ({
        approvals: state.approvals.filter((a) => !(a.toolUseId === approval.toolUseId && a.turnId === approval.turnId)),
      }))
    } catch (error) {
      set({ error: messageOf(error) })
    }
  },

  deleteActiveThread: async () => {
    const ref = get().activeRef
    const scope = get().scope
    if (!ref || !scope) return false
    try {
      await removeThread(ref)
      const threads = await listThreads(scope)
      set({ threads, activeRef: null, activeThread: null, turns: [], approvals: [] })
      return true
    } catch (error) {
      set({ error: messageOf(error) })
      return false
    }
  },
}))
