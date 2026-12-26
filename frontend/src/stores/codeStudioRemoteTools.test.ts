import { beforeEach, describe, expect, it, vi } from 'vitest'

const mocks = vi.hoisted(() => ({
  ServerTools: vi.fn(), SetServerTool: vi.fn(), confirm: vi.fn(), install: vi.fn(), releases: vi.fn(), begin: vi.fn(), end: vi.fn(), stop: vi.fn(),
  listener: { current: (_event: unknown) => {} },
}))
vi.mock('../../bindings/github.com/Andrea-Cavallo/adOmnia/remotessh', () => ({ ServerTools: mocks.ServerTools, SetServerTool: mocks.SetServerTool }))
vi.mock('@/lib/code-studio-api', () => ({
  installGoIDEToolchain: mocks.install, listGoIDEToolchainReleases: mocks.releases,
  subscribeGoIDEEvents: (listener: (event: unknown) => void) => { mocks.listener.current = listener; return mocks.stop },
}))
vi.mock('@/lib/confirmDialog', () => ({ confirm: mocks.confirm }))
vi.mock('./codeStudioToolInstall', () => ({ beginToolInstall: mocks.begin, endToolInstall: mocks.end }))
vi.mock('./codeStudioToast', () => ({ studioToast: vi.fn() }))

import { useRemoteToolsStore } from './codeStudioRemoteTools'

const session = 'ssh~c1~s1'
const progress = (status: string, sessionId = session) => mocks.listener.current({ type: 'toolchain.install.progress', sessionId, payload: { version: 'go1.27.5', status, goBinary: '/home/dev/go' } })

describe('remote tools', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    useRemoteToolsStore.setState({ tools: {}, errors: {}, busy: {} })
    mocks.releases.mockResolvedValue([{ version: 'go1.28rc1', stable: false }, { version: 'go1.27.5', stable: true, filename: 'go1.27.5.linux-amd64.tar.gz' }])
    mocks.SetServerTool.mockResolvedValue({ tools: [{ name: 'go', available: true }] })
  })

  it('keeps the known tools when a chosen path is refused', async () => {
    useRemoteToolsStore.setState({ tools: { [session]: [{ name: 'dlv' }] } } as never)
    mocks.SetServerTool.mockRejectedValueOnce(new Error('/nope/dlv does not exist on the server.'))
    expect(await useRemoteToolsStore.getState().choose(session, 'dlv', '/nope/dlv')).toBe(false)
    const state = useRemoteToolsStore.getState()
    expect(state.errors[session]).toContain('/nope/dlv')
    expect(state.tools[session]).toHaveLength(1)
    expect(state.busy[session]).toBe(false)
  })

  it('downloads nothing without consent', async () => {
    mocks.confirm.mockResolvedValueOnce(false)
    await useRemoteToolsStore.getState().installGo(session, 'dev@host')
    expect(mocks.install).not.toHaveBeenCalled()
  })

  it('installs the latest stable Go and saves it as the choice of the host', async () => {
    mocks.confirm.mockResolvedValueOnce(true)
    await useRemoteToolsStore.getState().installGo(session, 'dev@host')
    expect(mocks.install).toHaveBeenCalledWith(session, 'go1.27.5', false)
    progress('downloading')
    progress('installed', 'ssh~c2~s1')
    expect(mocks.end).not.toHaveBeenCalled()
    progress('installed')
    expect(mocks.end).toHaveBeenCalledWith(session, 'remote-go-install', true)
    expect(mocks.SetServerTool).toHaveBeenCalledWith(session, 'go', '/home/dev/go')
  })

  it('ends the task when the download fails', async () => {
    mocks.confirm.mockResolvedValueOnce(true)
    await useRemoteToolsStore.getState().installGo(session, 'dev@host')
    progress('failed')
    expect(mocks.end).toHaveBeenCalledWith(session, 'remote-go-install', false)
    expect(mocks.SetServerTool).not.toHaveBeenCalled()
  })
})
