import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

const facade = vi.hoisted(() => ({
  listConnections: vi.fn(),
  getConnectionMetadata: vi.fn(),
  saveConnection: vi.fn(),
  deleteConnection: vi.fn(),
  setDefaultConnection: vi.fn(),
  getConnectionModels: vi.fn(),
  discoverLocalModels: vi.fn(),
  listRequests: vi.fn(),
  saveRequest: vi.fn(),
  deleteRequest: vi.fn(),
  executeRequest: vi.fn(),
  startStress: vi.fn(),
  getStress: vi.fn(),
  cancelStress: vi.fn(),
}))

vi.mock('@/lib/aiRequests-api', () => facade)

vi.mock('@/stores/collections', () => ({
  useCollectionsStore: { getState: () => ({ activeWorkspaceId: 'ws-1' }) },
}))

vi.mock('@/stores/environments', () => ({
  useEnvironmentsStore: { getState: () => ({ activeEnvId: 'env-1' }) },
}))

import { useAiStudioStore } from '@/stores/aiStudio'

afterEach(() => {
  // Stops the stress polling interval so it cannot leak into the next test.
  useAiStudioStore.getState().clearStress()
})

const connection = {
  id: 'conn-1', kind: 'openai', label: 'OpenAI', baseUrl: 'https://api.openai.com/v1',
  model: 'gpt-test', hasKey: true, default: true, provider: 'openai',
}

const savedRequest = {
  id: 'req-1', name: 'Greeting', connectionId: 'conn-1', model: 'gpt-test',
  messages: [{ role: 'user', blocks: [{ type: 'text', text: 'Say hi' }] }],
  settings: { stream: false },
}

beforeEach(() => {
  vi.clearAllMocks()
  useAiStudioStore.setState({
    section: 'requests',
    connections: [],
    connectionMetadata: null,
    connectionsLoaded: false,
    connectionsError: null,
    requests: [],
    requestsLoaded: false,
    requestsError: null,
    executing: false,
    completion: null,
    executeError: null,
    stressStatus: null,
    stressError: null,
    modelsByConnection: {},
    modelsError: null,
    discovery: null,
    discovering: false,
  })
})

describe('aiStudio store', () => {
  it('loads connections and metadata', async () => {
    facade.listConnections.mockResolvedValue([connection])
    facade.getConnectionMetadata.mockResolvedValue({ kinds: [{ kind: 'openai', label: 'OpenAI', provider: 'openai', needsKey: true }], limit: 20 })
    await useAiStudioStore.getState().loadConnections()
    const state = useAiStudioStore.getState()
    expect(state.connections).toHaveLength(1)
    expect(state.connections[0].id).toBe('conn-1')
    expect(state.connectionMetadata?.kinds[0].kind).toBe('openai')
    expect(state.connectionsLoaded).toBe(true)
    expect(state.connectionsError).toBeNull()
  })

  it('surfaces connection load errors', async () => {
    facade.listConnections.mockRejectedValue(new Error('storage locked'))
    facade.getConnectionMetadata.mockResolvedValue({ kinds: [], limit: 20 })
    await useAiStudioStore.getState().loadConnections()
    expect(useAiStudioStore.getState().connectionsError).toBe('storage locked')
  })

  it('saves a connection and reports failure', async () => {
    facade.saveConnection.mockResolvedValueOnce([connection])
    const ok = await useAiStudioStore.getState().saveConnectionInput({ kind: 'openai', label: 'OpenAI', baseUrl: 'https://api.openai.com/v1', model: 'gpt-test' })
    expect(ok).toBe(true)
    expect(useAiStudioStore.getState().connections).toHaveLength(1)

    facade.saveConnection.mockRejectedValueOnce(new Error('keyring unavailable'))
    const failed = await useAiStudioStore.getState().saveConnectionInput({ kind: 'openai', label: 'X', baseUrl: 'https://x', model: '' })
    expect(failed).toBe(false)
    expect(useAiStudioStore.getState().connectionsError).toBe('keyring unavailable')
  })

  it('runs a saved request with the workspace scope', async () => {
    facade.executeRequest.mockResolvedValue({
      blocks: [], text: 'Hello', stop: 'stop', usage: { input: 1, output: 2, cacheRead: 0, cacheWrite: 0, reasoning: 0 },
      hasUsage: true, connectionId: 'conn-1', durationMs: 42,
    })
    useAiStudioStore.setState({ requests: [savedRequest] })
    await useAiStudioStore.getState().runRequest('req-1')
    expect(facade.executeRequest).toHaveBeenCalledWith({ requestId: 'req-1', workspaceId: 'ws-1', environmentId: 'env-1' })
    const state = useAiStudioStore.getState()
    expect(state.completion?.text).toBe('Hello')
    expect(state.executing).toBe(false)
  })

  it('tracks a stress run through polling to completion', async () => {
    facade.startStress.mockResolvedValue('run-1')
    facade.getStress
      .mockResolvedValueOnce({ runId: 'run-1', state: 'running', completed: 2, total: 4, succeeded: 2, failed: 0 })
      .mockResolvedValueOnce({
        runId: 'run-1', state: 'done', completed: 4, total: 4, succeeded: 4, failed: 0,
        result: {
          state: 'done', runs: 4, succeeded: 4, failed: 0, durationMs: 100,
          latencyMs: { min: 10, max: 40, mean: 20, p50: 20, p90: 35, p95: 38, p99: 40 },
          tokens: { input: 40, output: 20, cacheRead: 0, reasoning: 0, hasCost: false },
          errors: [],
        },
      })
    await useAiStudioStore.getState().startStressRun('req-1', 4, 2)
    expect(facade.startStress).toHaveBeenCalledWith({ requestId: 'req-1', runs: 4, concurrency: 2, workspaceId: 'ws-1', environmentId: 'env-1' })
    expect(useAiStudioStore.getState().stressStatus?.state).toBe('running')

    await useAiStudioStore.getState().pollStressRun('run-1')
    expect(useAiStudioStore.getState().stressStatus?.completed).toBe(2)

    await useAiStudioStore.getState().pollStressRun('run-1')
    const status = useAiStudioStore.getState().stressStatus
    expect(status?.state).toBe('done')
    expect(status?.result?.latencyMs.p95).toBe(38)
    expect(status?.result?.tokens.input).toBe(40)
  })

  it('saves a request and returns the saved id, never a name match', async () => {
    // Create: the service returns the whole list with one fresh id.
    useAiStudioStore.setState({ requests: [savedRequest] })
    facade.saveRequest.mockResolvedValueOnce([...useAiStudioStore.getState().requests, { ...savedRequest, id: 'req-2', name: 'Greeting' }])
    const created = await useAiStudioStore.getState().saveRequestInput({ ...savedRequest, id: '', name: 'Greeting' })
    expect(created).toBe('req-2')

    // Update: the id comes from the input, even with a duplicate name around.
    facade.saveRequest.mockResolvedValueOnce(useAiStudioStore.getState().requests)
    const updated = await useAiStudioStore.getState().saveRequestInput({ ...savedRequest, id: 'req-1', name: 'Greeting' })
    expect(updated).toBe('req-1')

    // Failure: null, and the error surfaces.
    facade.saveRequest.mockRejectedValueOnce(new Error('storage locked'))
    const failed = await useAiStudioStore.getState().saveRequestInput({ ...savedRequest, id: '' })
    expect(failed).toBeNull()
    expect(useAiStudioStore.getState().requestsError).toBe('storage locked')
  })

  it('stops and resumes the stress polling interval with the panel lifecycle', async () => {
    vi.useFakeTimers()
    try {
      useAiStudioStore.setState({ stressStatus: { runId: 'run-7', state: 'running', completed: 1, total: 4, succeeded: 1, failed: 0 } })
      facade.getStress.mockResolvedValue({ runId: 'run-7', state: 'running', completed: 2, total: 4, succeeded: 2, failed: 0 })

      // No interval while the panel is unmounted: time passes, nothing is polled.
      await vi.advanceTimersByTimeAsync(2000)
      expect(facade.getStress).not.toHaveBeenCalled()

      // Mounting the panel resumes polling for the still-running run.
      useAiStudioStore.getState().resumeStressPolling()
      await vi.advanceTimersByTimeAsync(500)
      expect(facade.getStress).toHaveBeenCalledWith('run-7')

      // Unmounting stops it again.
      useAiStudioStore.getState().stopStressPolling()
      facade.getStress.mockClear()
      await vi.advanceTimersByTimeAsync(2000)
      expect(facade.getStress).not.toHaveBeenCalled()
    } finally {
      useAiStudioStore.getState().clearStress()
      vi.useRealTimers()
    }
  })

  it('stops a running stress run', async () => {
    useAiStudioStore.setState({ stressStatus: { runId: 'run-9', state: 'running', completed: 1, total: 10, succeeded: 1, failed: 0 } })
    facade.cancelStress.mockResolvedValue(true)
    await useAiStudioStore.getState().stopStressRun()
    expect(facade.cancelStress).toHaveBeenCalledWith('run-9')
  })
})
