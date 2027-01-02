import { describe, expect, it, vi } from 'vitest'
vi.mock('@/lib/code-studio/studioChatContext', () => ({ prepareStudioChat: async (_root: string, message: string) => ({ message: `prepared ${message}`, labels: ['project', 'current.py (unsaved)'] }) }))
import { applyAgentChatEvent, applyAgentHistory, createAgentChatStore, type AgentChatApi } from './agentChat'
import { useStudioToastStore } from './codeStudioToast'

describe('shared agent prompt transport', () => {
  it('sends images separately from project text and never stores image bytes in the transcript', async () => {
    const prompt = vi.fn<AgentChatApi['prompt']>(async () => ({ token: 'ok', messageId: 'm' }))
    const store = createAgentChatStore({ prompt } as unknown as AgentChatApi)
    const result = await store.getState().sendChat('/project', 'Explain', { includeDocument: true, includeWorkspace: true, attachments: [{ name: 'shot.png', mimeType: 'image/png', kind: 'image', data: 'PRIVATE_IMAGE_BYTES' }] })
    expect(result).toBe(true)
    expect(prompt.mock.calls[0][0]).toMatchObject({ root: '/project', message: 'prepared Explain', images: [{ name: 'shot.png', mimeType: 'image/png', data: 'PRIVATE_IMAGE_BYTES' }] })
    const transcript = store.getState().chatThreads['/project']
    expect(transcript.messages[0].context).toContain('current.py (unsaved)')
    expect(JSON.stringify(transcript)).not.toContain('PRIVATE_IMAGE_BYTES')
  })
  it('returns failure so the composer can retain its draft and attachments', async () => {
    const store = createAgentChatStore({ prompt: async () => { throw new Error('agent offline') } } as unknown as AgentChatApi)
    expect(await store.getState().sendChat('/project', 'Explain')).toBe(false)
    expect(store.getState().chatThreads['/project'].error).toBe('agent offline')
    expect(store.getState().chatThreads['/project'].busyToken).toBeNull()
  })
  it('treats the error that follows a Stop as the stop itself, not as a failure banner', async () => {
    let reject: (reason: Error) => void = () => undefined
    const prompt = vi.fn<AgentChatApi['prompt']>(() => new Promise((_resolve, fail) => { reject = fail }))
    // The agent answers the cancel by failing the pending prompt before cancelPrompt returns.
    const cancelPrompt = vi.fn<AgentChatApi['cancelPrompt']>(async () => { reject(new Error('Cancelled by user')); await Promise.resolve() })
    const store = createAgentChatStore({ prompt, cancelPrompt } as unknown as AgentChatApi)
    const sent = store.getState().sendChat('/project', 'Explain')
    await vi.waitFor(() => expect(prompt).toHaveBeenCalled())
    await store.getState().stopChat('/project')
    expect(await sent).toBe(false)
    const thread = store.getState().chatThreads['/project']
    expect(thread.error).toBeNull()
    expect(thread.busyToken).toBeNull()
    expect(thread.messages[thread.messages.length - 1]).toMatchObject({ role: 'assistant', stopped: true })
  })
  it('keeps scoped task events out of provider chats', () => {
    const threads = {}
    expect(applyAgentChatEvent(threads, { token: 'attempt-one', root: '/project', sessionKey: 'attempt-one', kind: 'begin' })).toBe(threads)
  })
})

it('turns _milk/notification toasts into studio toasts without a turn', async () => {
  useStudioToastStore.setState({ toasts: [] })
  let handlers: Parameters<AgentChatApi['subscribe']>[0] | null = null
  const api = {
    status: async () => ({ state: 'ready' }),
    settings: async () => ({}),
    subscribe: (next: Parameters<AgentChatApi['subscribe']>[0]) => { handlers = next; return () => undefined },
  } as unknown as AgentChatApi
  const store = createAgentChatStore(api)
  await store.getState().ensure()
  handlers!.notification!({ severity: 'warning', commandHint: '/notifications', body: 'quota low' })
  const toasts = useStudioToastStore.getState().toasts
  expect(toasts).toHaveLength(1)
  expect(toasts[0]).toMatchObject({ kind: 'info', message: 'quota low (/notifications)' })
  handlers!.notification!({ body: 'saved' })
  expect(useStudioToastStore.getState().toasts[1]).toMatchObject({ kind: 'info', message: 'saved' })
})

it('fills the thread with the adopted history, keeping the running turn in front of nothing', async () => {
  let handlers: Parameters<AgentChatApi['subscribe']>[0] | null = null
  const api = {
    status: async () => ({ state: 'ready' }),
    settings: async () => ({}),
    subscribe: (next: Parameters<AgentChatApi['subscribe']>[0]) => { handlers = next; return () => undefined },
  } as unknown as AgentChatApi
  const store = createAgentChatStore(api)
  await store.getState().ensure()
  handlers!.history!({ root: '/project', sessionId: 's1', messages: [{ id: 'hist-u0', role: 'user', content: 'where we left off' }] })
  expect(store.getState().chatThreads['/project'].messages.map((message) => message.id)).toEqual(['hist-u0'])
})

it('prepends the replay before the running turn and ignores a second replay of live conversation', () => {
  const running = {
    '/project': {
      busyToken: 't1',
      error: null,
      messages: [
        { id: 't1-user', role: 'user' as const, content: 'new question' },
        { id: 't1-assistant', role: 'assistant' as const, content: '' },
      ],
    },
  }
  const event = {
    root: '/project',
    messages: [
      { id: 'hist-u0', role: 'user' as const, content: 'old question' },
      { id: 'hist-a0', role: 'assistant' as const, content: 'old answer' },
    ],
  }
  const filled = applyAgentHistory(running, event)
  expect(filled['/project'].messages.map((message) => message.id)).toEqual(['hist-u0', 'hist-a0', 't1-user', 't1-assistant'])

  // The thread already shows live conversation of its own: a later replay is
  // not the display's business, and must not duplicate it.
  const live = { '/project': { busyToken: null, error: null, messages: [{ id: 't1-user', role: 'user' as const, content: 'new question' }] } }
  expect(applyAgentHistory(live, event)).toBe(live)
})

it('lists, resumes and deletes the saved conversations', async () => {
  const listSessions = vi.fn(async () => [{ sessionId: 's1', title: 'yesterday', updatedAt: '2026-01-01T10:00:00Z' }])
  const resumeSession = vi.fn(async () => [{ id: 'hist-u0', role: 'user', content: 'where we left off' }])
  const deleteSession = vi.fn(async () => undefined)
  const api = {
    status: async () => ({ state: 'ready' }),
    settings: async () => ({}),
    subscribe: () => () => undefined,
    listSessions,
    resumeSession,
    deleteSession,
  } as unknown as AgentChatApi
  const store = createAgentChatStore(api)
  expect(store.getState().historyEnabled).toBe(true)

  expect(await store.getState().listHistory('/project')).toEqual([{ sessionId: 's1', title: 'yesterday', updatedAt: '2026-01-01T10:00:00Z' }])
  expect(listSessions).toHaveBeenCalledWith('/project')

  expect(await store.getState().resumeHistory('/project', 's1')).toBe(true)
  expect(resumeSession).toHaveBeenCalledWith('/project', 's1')
  expect(store.getState().chatThreads['/project'].messages.map((message) => message.id)).toEqual(['hist-u0'])

  // A failed resume keeps the thread and says why.
  resumeSession.mockRejectedValueOnce(new Error('session gone'))
  expect(await store.getState().resumeHistory('/project', 's1')).toBe(false)
  expect(store.getState().chatThreads['/project']).toMatchObject({ error: 'session gone', messages: [{ id: 'hist-u0' }] })

  expect(await store.getState().deleteHistory('s1')).toBe(true)
  expect(deleteSession).toHaveBeenCalledWith('s1')
})

it('has no history for agents without saved sessions', async () => {
  const store = createAgentChatStore({
    status: async () => ({ state: 'ready' }),
    settings: async () => ({}),
    subscribe: () => () => undefined,
  } as unknown as AgentChatApi)
  expect(store.getState().historyEnabled).toBe(false)
  expect(await store.getState().listHistory('/project')).toEqual([])
  expect(await store.getState().resumeHistory('/project', 's1')).toBe(false)
  expect(store.getState().chatThreads['/project']).toBeUndefined()
})
