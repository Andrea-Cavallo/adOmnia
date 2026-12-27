import { beforeEach, describe, expect, it, vi } from 'vitest'

const api = vi.hoisted(() => ({
  createThread: vi.fn(),
  startTurn: vi.fn(),
  cancelTurn: vi.fn(),
  resolveApproval: vi.fn(),
  pendingApprovals: vi.fn(),
  listThreads: vi.fn(),
  getThread: vi.fn(),
  getTurns: vi.fn(),
  renameThread: vi.fn(),
  removeThread: vi.fn(),
  subscribeAgentModeEvents: vi.fn(),
  ApprovalDecision: { ApprovalAllow: 'allow', ApprovalDeny: 'reject' },
}))

vi.mock('@/lib/agentMode-api', () => api)

import { useAgentModeStore } from '@/stores/agentMode'

const scope = { workspace: 'api', workspaceId: 'ws-1' }
const ref = { chatId: 'thread-1', workspace: 'api', workspaceId: 'ws-1' }

const thread = {
  id: 'thread-1', workspaceId: 'ws-1', workspace: 'api', title: 'First',
  createdAt: 1, updatedAt: 2, collection: 'coll-1', environment: 'env-1',
  connectionId: 'conn-1', model: 'gpt-test', usage: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0, reasoning: 0 },
  allowedTools: [], requestsSent: 0,
}

let handlers: {
  delta: (d: unknown) => void
  turnFinished: (t: unknown) => void
  approvalPending: (a: unknown) => void
  approvalResolved: (a: unknown) => void
} | null = null

beforeEach(() => {
  vi.clearAllMocks()
  handlers = null
  api.subscribeAgentModeEvents.mockImplementation((h: typeof handlers) => {
    handlers = h
    return () => {}
  })
  api.listThreads.mockResolvedValue([{ id: 'thread-1', workspaceId: 'ws-1', title: 'First', createdAt: 1, updatedAt: 2 }])
  api.pendingApprovals.mockResolvedValue([])
  api.getThread.mockResolvedValue(thread)
  api.getTurns.mockResolvedValue([])
  useAgentModeStore.setState({
    scope: null, threads: [], activeRef: null, activeThread: null, turns: [],
    streamingText: '', streamingTools: [], busy: false, error: null, approvals: [], loaded: false,
  })
})

describe('agentMode store', () => {
  it('initializes the scope and loads threads', async () => {
    await useAgentModeStore.getState().init(scope)
    expect(api.subscribeAgentModeEvents).toHaveBeenCalledTimes(1)
    expect(useAgentModeStore.getState().threads).toHaveLength(1)
    expect(useAgentModeStore.getState().loaded).toBe(true)
    // Re-initializing re-subscribes so handlers never go stale.
    await useAgentModeStore.getState().init(scope)
    expect(api.subscribeAgentModeEvents).toHaveBeenCalledTimes(2)
  })

  it('creates a thread with the scope and selects it', async () => {
    await useAgentModeStore.getState().init(scope)
    api.createThread.mockResolvedValue(thread)
    const ok = await useAgentModeStore.getState().newThread({
      title: 'First', collectionId: 'coll-1', environmentId: 'env-1', connectionId: 'conn-1',
      model: 'gpt-test', mode: 'ask', allowedTools: [], allowedHosts: ['api.example.com'],
    })
    expect(ok).toBe(true)
    expect(api.createThread).toHaveBeenCalledWith(expect.objectContaining({
      workspace: 'api', workspaceId: 'ws-1', collection: 'coll-1', mode: 'ask',
      allowedHosts: ['api.example.com'],
    }))
    expect(useAgentModeStore.getState().activeRef?.chatId).toBe('thread-1')
  })

  it('sends a prompt and accumulates streamed deltas', async () => {
    await useAgentModeStore.getState().init(scope)
    useAgentModeStore.setState({ activeRef: ref, activeThread: thread })
    api.startTurn.mockResolvedValue({ chatId: 'thread-1', turnId: 'turn-1', workspace: 'api', workspaceId: 'ws-1', status: 'running' })

    const sent = await useAgentModeStore.getState().sendPrompt('Hello agent', 8)
    expect(sent).toBe(true)
    expect(api.startTurn).toHaveBeenCalledWith(expect.objectContaining({ ref, prompt: 'Hello agent', maxSteps: 8 }))
    expect(useAgentModeStore.getState().busy).toBe(true)

    handlers?.delta({ chatId: 'thread-1', turnId: 'turn-1', step: 0, type: 'text', text: 'Hi ' })
    handlers?.delta({ chatId: 'thread-1', turnId: 'turn-1', step: 0, type: 'text', text: 'there' })
    handlers?.delta({ chatId: 'thread-1', turnId: 'turn-1', step: 1, type: 'tool_use', id: 'tool-1', name: 'run_request', input: '{}' })
    expect(useAgentModeStore.getState().streamingText).toBe('Hi there')
    expect(useAgentModeStore.getState().streamingTools).toHaveLength(1)
    expect(useAgentModeStore.getState().streamingTools[0].status).toBe('running')

    // A delta of the same step keeps the tool running; a later step settles it.
    handlers?.delta({ chatId: 'thread-1', turnId: 'turn-1', step: 1, type: 'tool_use', id: 'tool-1', name: 'run_request', input: '{"a":1}' })
    expect(useAgentModeStore.getState().streamingTools[0].status).toBe('running')
    handlers?.delta({ chatId: 'thread-1', turnId: 'turn-1', step: 2, type: 'tool_use', id: 'tool-2', name: 'send_request', input: '{}' })
    let tools = useAgentModeStore.getState().streamingTools
    expect(tools.find((tool) => tool.id === 'tool-1')?.status).toBe('done')
    expect(tools.find((tool) => tool.id === 'tool-2')?.status).toBe('running')
    // A later text delta settles the tools of the earlier steps too.
    handlers?.delta({ chatId: 'thread-1', turnId: 'turn-1', step: 3, type: 'text', text: '!' })
    tools = useAgentModeStore.getState().streamingTools
    expect(tools.find((tool) => tool.id === 'tool-2')?.status).toBe('done')

    // Deltas of another thread are ignored.
    handlers?.delta({ chatId: 'other', turnId: 'turn-9', step: 0, type: 'text', text: 'nope' })
    expect(useAgentModeStore.getState().streamingText).toBe('Hi there!')

    // The finished turn reloads the thread and clears the streaming state.
    handlers?.turnFinished({ id: 'turn-1', chatId: 'thread-1', messages: [], text: 'Hi there' })
    await Promise.resolve()
    expect(useAgentModeStore.getState().busy).toBe(false)
    expect(useAgentModeStore.getState().streamingText).toBe('')
  })

  it('tracks approvals and resolves them', async () => {
    await useAgentModeStore.getState().init(scope)
    const approval = {
      ref, chatId: 'thread-1', turnId: 'turn-1', toolUseId: 'tool-1',
      tool: 'run_request', arguments: '{"id":"req-1"}', reason: 'Approve this read-only tool call before it runs.',
    }
    handlers?.approvalPending(approval)
    expect(useAgentModeStore.getState().approvals).toHaveLength(1)

    api.resolveApproval.mockResolvedValue(undefined)
    await useAgentModeStore.getState().respondApproval(approval as never, true)
    expect(api.resolveApproval).toHaveBeenCalledWith(ref, 'turn-1', 'tool-1', 'allow')
    expect(useAgentModeStore.getState().approvals).toHaveLength(0)

    handlers?.approvalPending(approval)
    handlers?.approvalResolved(approval)
    expect(useAgentModeStore.getState().approvals).toHaveLength(0)
  })

  it('cancels the active turn', async () => {
    await useAgentModeStore.getState().init(scope)
    useAgentModeStore.setState({ activeRef: ref, busy: true })
    api.cancelTurn.mockResolvedValue(true)
    await useAgentModeStore.getState().cancel()
    expect(api.cancelTurn).toHaveBeenCalledWith(ref)
  })
})
