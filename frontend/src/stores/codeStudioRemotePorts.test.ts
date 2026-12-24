import { beforeEach, describe, expect, it, vi } from 'vitest'

const mocks = vi.hoisted(() => ({ OpenTunnel: vi.fn(), CloseTunnel: vi.fn(), Tunnels: vi.fn(), confirm: vi.fn() }))
vi.mock('../../bindings/github.com/Andrea-Cavallo/adOmnia/remotessh', () => ({ OpenTunnel: mocks.OpenTunnel, CloseTunnel: mocks.CloseTunnel, Tunnels: mocks.Tunnels }))
vi.mock('@/lib/confirmDialog', () => ({ confirm: mocks.confirm }))

import { useRemotePortsStore } from './codeStudioRemotePorts'

const session = 'ssh~c1~s1'
const tunnel = (remotePort: number, localPort = remotePort, sessionId = session) => ({ sessionId, remotePort, localPort })

describe('remote ports', () => {
  beforeEach(() => {
    vi.resetAllMocks()
    useRemotePortsStore.setState({ tunnels: {}, errors: {}, busy: {} })
  })

  it('leaves the URLs of local projects alone', async () => {
    expect(await useRemotePortsStore.getState().reachableURL('local', 'http://localhost:3000/a')).toBe('http://localhost:3000/a')
    expect(mocks.confirm).not.toHaveBeenCalled()
  })

  it('opens no tunnel for a logged URL without consent', async () => {
    mocks.confirm.mockResolvedValueOnce(false)
    expect(await useRemotePortsStore.getState().reachableURL(session, 'http://localhost:3000/a')).toBeNull()
    expect(mocks.OpenTunnel).not.toHaveBeenCalled()
  })

  it('keeps the path and query of a logged URL on the local port', async () => {
    mocks.confirm.mockResolvedValueOnce(true)
    mocks.OpenTunnel.mockResolvedValueOnce({ tunnel: tunnel(3000, 3001) })
    expect(await useRemotePortsStore.getState().reachableURL(session, 'http://localhost:3000/a?b=1#c')).toBe('http://127.0.0.1:3001/a?b=1#c')
    expect(mocks.OpenTunnel).toHaveBeenCalledExactlyOnceWith(session, 3000, 0)
  })

  it('reuses an open tunnel without asking, but not the one of another folder', async () => {
    useRemotePortsStore.setState({ tunnels: { c1: [tunnel(80, 8080)] } } as never)
    expect(await useRemotePortsStore.getState().reachableURL(session, 'http://localhost/')).toBe('http://127.0.0.1:8080/')
    mocks.confirm.mockResolvedValueOnce(false)
    expect(await useRemotePortsStore.getState().reachableURL('ssh~c1~s2', 'http://localhost/')).toBeNull()
  })

  it('proposes the free port when the wanted one is taken, and uses it only if accepted', async () => {
    mocks.OpenTunnel.mockResolvedValue({ suggestedPort: 50123 })
    mocks.confirm.mockResolvedValueOnce(false)
    expect(await useRemotePortsStore.getState().open(session, 3000)).toBeNull()
    expect(mocks.OpenTunnel).toHaveBeenCalledTimes(1)

    mocks.OpenTunnel.mockResolvedValueOnce({ suggestedPort: 50123 }).mockResolvedValueOnce({ tunnel: tunnel(3000, 50123) })
    mocks.confirm.mockResolvedValueOnce(true)
    expect(await useRemotePortsStore.getState().open(session, 3000)).toMatchObject({ localPort: 50123 })
    expect(mocks.OpenTunnel).toHaveBeenLastCalledWith(session, 3000, 50123)
  })

  it('shows why a tunnel was not opened', async () => {
    mocks.OpenTunnel.mockRejectedValueOnce(new Error('not active'))
    expect(await useRemotePortsStore.getState().open(session, 3000)).toBeNull()
    expect(useRemotePortsStore.getState().errors[session]).toBe('not active')
    expect(useRemotePortsStore.getState().busy[session]).toBe(false)
  })
})
