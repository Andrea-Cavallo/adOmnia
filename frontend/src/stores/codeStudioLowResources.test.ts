import { beforeEach, describe, expect, it, vi } from 'vitest'

const mocks = vi.hoisted(() => {
  const assistant = () => {
    const state = { settings: { enabled: true }, error: null, ensure: vi.fn(), setEnabled: vi.fn() }
    state.setEnabled.mockImplementation(async (enabled: boolean) => { state.settings.enabled = enabled; return true })
    return { getState: () => state }
  }
  const agents = [assistant(), assistant(), assistant()]
  const lsp = {
    preferences: { resourceMode: 'normal' }, settings: { staticcheck: true, vulncheck: false },
    status: { s1: { state: 'ready' } }, activity: {}, userStopped: {},
    updatePreferences: vi.fn(), updateSettings: vi.fn(), cancelLint: vi.fn(), restart: vi.fn(), ensureStarted: vi.fn(),
  }
  return { agents, lsp, app: { sessions: [{ id: 's1', project: { name: 'demo' } }], executions: [{ id: 'running', status: 'running' }] }, setApp: vi.fn(), toast: vi.fn(), setRustLowResources: vi.fn(), servers: {} as Record<string, Record<string, { state: string; error?: string }>>, restartServer: vi.fn(), rustWanted: {} as Record<string, boolean>, rustLaunched: {} as Record<string, boolean>, beforeRustStart: null as null | ((sessionId: string) => Promise<void>) }
})
vi.mock('./copilot', () => ({ useCopilotStore: mocks.agents[0] }))
vi.mock('./milk', () => ({ useMilkStore: mocks.agents[1] }))
vi.mock('./claudeCode', () => ({ useClaudeCodeStore: mocks.agents[2] }))
vi.mock('./codeStudio', () => ({ useCodeStudioStore: { getState: () => mocks.app, setState: mocks.setApp } }))
vi.mock('./codeStudioLsp', () => ({ useCodeStudioLspStore: { getState: () => mocks.lsp, setState: vi.fn() } }))
vi.mock('./ideLanguageServers', () => ({
  prepareServerStart: (_language: string, prepare: (sessionId: string) => Promise<void>) => { mocks.beforeRustStart = prepare },
  serverEntry: (state: { servers: typeof mocks.servers }, sessionId: string, language: string) => state.servers[sessionId]?.[language] ?? { state: 'stopped' },
  useIdeLanguageServersStore: { getState: () => ({ servers: mocks.servers, restart: mocks.restartServer }) },
}))
vi.mock('./codeStudioToast', () => ({ studioToast: mocks.toast }))
vi.mock('@/lib/code-studio-api', () => ({ setRustLowResources: mocks.setRustLowResources }))
import { useCodeStudioLowResources } from './codeStudioLowResources'

beforeEach(() => {
  vi.clearAllMocks()
  mocks.servers = {}
  mocks.rustWanted = {}
  mocks.rustLaunched = {}
  // Like the backend: a session must restart while its own server runs with another value.
  mocks.setRustLowResources.mockImplementation(async (sessionId: string, enabled: boolean) => {
    mocks.rustWanted[sessionId] = enabled
    return (mocks.rustLaunched[sessionId] ?? enabled) !== enabled
  })
  mocks.restartServer.mockImplementation(async (sessionId: string) => { mocks.rustLaunched[sessionId] = mocks.rustWanted[sessionId] })
  const storage = new Map<string, string>()
  vi.stubGlobal('localStorage', { getItem: (key: string) => storage.get(key) ?? null, setItem: (key: string, value: string) => storage.set(key, value), removeItem: (key: string) => storage.delete(key) })
  mocks.lsp.preferences.resourceMode = 'normal'
  mocks.lsp.settings = { staticcheck: true, vulncheck: false }
  mocks.lsp.updatePreferences.mockImplementation(patch => Object.assign(mocks.lsp.preferences, patch))
  mocks.lsp.updateSettings.mockImplementation(async (_id, patch) => Object.assign(mocks.lsp.settings, patch))
  for (const agent of mocks.agents) {
    agent.getState().settings.enabled = true
    agent.getState().setEnabled.mockImplementation(async enabled => { agent.getState().settings.enabled = enabled; return true })
  }
  mocks.agents[2].getState().settings.enabled = false
  useCodeStudioLowResources.setState({ busy: false, restore: null, error: null, paused: ['ai', 'analyses'] })
})

describe('reversible low resources', () => {
  it('keeps the IDE usable and restores only the assistants that were enabled', async () => {
    await useCodeStudioLowResources.getState().toggle()
    expect(mocks.lsp.preferences.resourceMode).toBe('low')
    expect(mocks.lsp.settings.staticcheck).toBe(false)
    expect(mocks.lsp.restart).toHaveBeenCalledWith('s1', false)
    expect(mocks.app.executions[0].status).toBe('running')
    expect(mocks.agents[0].getState().settings.enabled).toBe(false)
    expect(mocks.agents[2].getState().setEnabled).not.toHaveBeenCalled()
    await useCodeStudioLowResources.getState().toggle()
    expect(mocks.lsp.preferences.resourceMode).toBe('normal')
    expect(mocks.lsp.settings.staticcheck).toBe(true)
    expect(mocks.agents[0].getState().settings.enabled).toBe(true)
    expect(mocks.agents[2].getState().settings.enabled).toBe(false)
    expect(useCodeStudioLowResources.getState().restore).toBeNull()
  })
  it('pauses only the chosen services and lifts the editor gates on restore', async () => {
    const { isServiceSuspended } = await import('@/lib/code-studio/pausedServices')
    useCodeStudioLowResources.setState({ paused: ['completion'] })
    await useCodeStudioLowResources.getState().activate()
    expect(isServiceSuspended('completion')).toBe(true)
    expect(isServiceSuspended('navigation')).toBe(false)
    expect(mocks.agents[0].getState().settings.enabled).toBe(true)
    expect(mocks.lsp.settings.staticcheck).toBe(true)
    await useCodeStudioLowResources.getState().deactivate()
    expect(isServiceSuspended('completion')).toBe(false)
  })
  it('retains the restore snapshot after a failure and retries even after returning to normal mode', async () => {
    await useCodeStudioLowResources.getState().activate()
    mocks.agents[1].getState().setEnabled.mockResolvedValueOnce(false)
    await useCodeStudioLowResources.getState().deactivate()
    expect(useCodeStudioLowResources.getState().error).toContain('milk')
    expect(useCodeStudioLowResources.getState().restore).not.toBeNull()
    expect(mocks.agents[0].getState().settings.enabled).toBe(true)
    await useCodeStudioLowResources.getState().toggle()
    expect(mocks.agents[1].getState().settings.enabled).toBe(true)
    expect(useCodeStudioLowResources.getState().restore).toBeNull()
  })
  it('does not suspend anything if recovery flags cannot be saved', async () => {
    vi.stubGlobal('localStorage', { setItem: () => { throw new Error('Storage full') } })
    await useCodeStudioLowResources.getState().activate()
    expect(useCodeStudioLowResources.getState().error).toContain('Storage full')
    expect(mocks.agents[0].getState().setEnabled).not.toHaveBeenCalled()
    expect(mocks.lsp.preferences.resourceMode).toBe('normal')
  })
  it('does not restart gopls when no optional analyses changed', async () => {
    mocks.lsp.settings.staticcheck = false
    await useCodeStudioLowResources.getState().activate()
    await useCodeStudioLowResources.getState().deactivate()
    expect(mocks.lsp.restart).not.toHaveBeenCalled()
    expect(mocks.lsp.ensureStarted).not.toHaveBeenCalled()
  })
  it('turns the rust-analyzer heavy analysis off and back on with Low resources (RS-9.5)', async () => {
    mocks.app.sessions = [{ id: 's1', project: { name: 'demo', units: [{ language: 'rust' }] } }] as never
    await useCodeStudioLowResources.getState().activate()
    expect(mocks.setRustLowResources).toHaveBeenCalledWith('s1', true)
    await useCodeStudioLowResources.getState().deactivate()
    expect(mocks.setRustLowResources).toHaveBeenCalledWith('s1', false)
  })
  it('restarts a running rust-analyzer, which loads procedural macros only while it starts', async () => {
    mocks.app.sessions = [{ id: 's1', project: { name: 'demo', units: [{ language: 'rust' }] } }, { id: 's2', project: { name: 'closed', units: [{ language: 'rust' }] } }] as never
    mocks.rustLaunched = { s1: false, s2: false }
    mocks.servers.s1 = { rust: { state: 'ready' } }
    mocks.servers.s2 = { rust: { state: 'stopped' } }
    await useCodeStudioLowResources.getState().activate()
    expect(mocks.restartServer.mock.calls).toEqual([['s1', 'rust']])
    expect(mocks.setRustLowResources.mock.invocationCallOrder[0]).toBeLessThan(mocks.restartServer.mock.invocationCallOrder[0])
    await useCodeStudioLowResources.getState().deactivate()
    expect(mocks.restartServer).toHaveBeenCalledTimes(2)
  })
  const openRust = (...ids: string[]) => {
    mocks.app.sessions = ids.map(id => ({ id, project: { name: id, units: [{ language: 'rust' }] } })) as never
    for (const id of ids) {
      mocks.servers[id] = { rust: { state: 'ready' } }
      mocks.rustLaunched[id] = false
    }
  }
  it('leaves rust-analyzer alone when another pause choice changes, and restarts it when its own does', async () => {
    openRust('s1')
    await useCodeStudioLowResources.getState().activate()
    expect(mocks.restartServer).toHaveBeenCalledTimes(1)
    await useCodeStudioLowResources.getState().setPaused(['ai', 'analyses', 'hover'])
    expect(mocks.restartServer).toHaveBeenCalledTimes(1)
    expect(mocks.rustWanted.s1).toBe(true)
    await useCodeStudioLowResources.getState().setPaused(['ai', 'hover'])
    expect(mocks.restartServer).toHaveBeenCalledTimes(2)
    expect(mocks.rustWanted.s1).toBe(false)
  })
  it('does not touch a running rust-analyzer when analyses are not paused', async () => {
    openRust('s1')
    useCodeStudioLowResources.setState({ paused: ['ai'] })
    await useCodeStudioLowResources.getState().activate()
    await useCodeStudioLowResources.getState().deactivate()
    expect(mocks.rustWanted.s1).toBe(false)
    expect(mocks.restartServer).not.toHaveBeenCalled()
  })
  it('restarts the server of every session, also when two have the same project', async () => {
    openRust('s1', 's2')
    await useCodeStudioLowResources.getState().activate()
    expect(mocks.restartServer.mock.calls).toEqual([['s1', 'rust'], ['s2', 'rust']])
    await useCodeStudioLowResources.getState().deactivate()
    expect(mocks.restartServer).toHaveBeenCalledTimes(4)
  })
  it('reports a rust-analyzer that cannot start, without staying on Retry restore', async () => {
    openRust('s1')
    await useCodeStudioLowResources.getState().activate()
    mocks.restartServer.mockImplementation(async () => { mocks.servers.s1 = { rust: { state: 'crashed', error: 'no cargo' } } })
    await useCodeStudioLowResources.getState().deactivate()
    expect(useCodeStudioLowResources.getState().error).toContain('s1: rust-analyzer: Error: no cargo')
    expect(useCodeStudioLowResources.getState().restore).toBeNull()
    expect(localStorage.getItem('adomnia.codeStudio.lowResources.restore.v1')).toBeNull()
    expect(mocks.agents[0].getState().settings.enabled).toBe(true)
    expect(mocks.toast.mock.lastCall?.[0]).not.toContain('Normal resources restored')
  })
  it('keeps Retry restore when a project could not be told that the mode ended', async () => {
    openRust('s1')
    await useCodeStudioLowResources.getState().activate()
    mocks.setRustLowResources.mockRejectedValueOnce(new Error('disconnected'))
    await useCodeStudioLowResources.getState().deactivate()
    expect(useCodeStudioLowResources.getState().restore).not.toBeNull()
    await useCodeStudioLowResources.getState().deactivate()
    expect(useCodeStudioLowResources.getState().restore).toBeNull()
  })
  it('gives the current option to projects opened after the change, before their server starts', async () => {
    await useCodeStudioLowResources.getState().activate()
    await mocks.beforeRustStart?.('opened-later')
    expect(mocks.rustWanted['opened-later']).toBe(true)
    // Closed while the mode was on, reopened after it went off.
    await useCodeStudioLowResources.getState().deactivate()
    await mocks.beforeRustStart?.('opened-later')
    expect(mocks.rustWanted['opened-later']).toBe(false)
  })
  it('says that Cargo diagnostics on save are paused only when a Rust project is open', async () => {
    mocks.app.sessions = [{ id: 's1', project: { name: 'demo' } }]
    await useCodeStudioLowResources.getState().activate()
    expect(mocks.toast.mock.lastCall?.[0]).not.toContain('Cargo')
    await useCodeStudioLowResources.getState().deactivate()
    openRust('s1')
    await useCodeStudioLowResources.getState().activate()
    expect(mocks.toast.mock.lastCall?.[0]).toContain('Cargo diagnostics on save are paused')
  })
  it('persists only recovery flags, so restoration survives a module reload', async () => {
    await useCodeStudioLowResources.getState().activate()
    vi.resetModules()
    const { useCodeStudioLowResources: reloaded } = await import('./codeStudioLowResources')
    expect(reloaded.getState().restore?.agents.Copilot).toBe(true)
    await reloaded.getState().toggle()
    expect(mocks.agents[0].getState().settings.enabled).toBe(true)
    expect(reloaded.getState().restore).toBeNull()
  })
})
