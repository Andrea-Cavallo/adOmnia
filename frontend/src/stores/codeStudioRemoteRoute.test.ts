import { beforeEach, describe, expect, it, vi } from 'vitest'

const backend = vi.hoisted(() => ({ ListHosts: vi.fn(), ListRecents: vi.fn(), Statuses: vi.fn(), Connect: vi.fn(), Browse: vi.fn(), RouteRequests: vi.fn(), AcceptHostKey: vi.fn() }))
vi.mock('../../bindings/github.com/Andrea-Cavallo/adOmnia/remotessh', () => backend)

import { useRemoteSSHStore } from './codeStudioRemoteSSH'

const profile = { id: 'p', name: 'srv' } as never
const store = () => useRemoteSSHStore.getState()

describe('requests that start from an SSH server', () => {
  beforeEach(() => {
    vi.resetAllMocks()
    backend.ListHosts.mockResolvedValue({ aliases: [], profiles: [] })
    backend.Browse.mockResolvedValue({ path: '/', entries: [] })
    backend.Connect.mockResolvedValue({ status: { connectionId: 'c1', label: 'srv' } })
    useRemoteSSHStore.setState({ route: '', open: false, step: 'connect', prompt: null, error: null })
  })

  it('needs no folder: the sign-in sets the route and closes the dialog', async () => {
    await store().show('connect', null, true)
    await store().connect(profile)
    expect(backend.RouteRequests).toHaveBeenCalledWith('c1')
    expect(backend.Browse).not.toHaveBeenCalled()
    expect(store()).toMatchObject({ route: 'c1', open: false })
  })

  it('also after the host key was confirmed', async () => {
    backend.Connect.mockResolvedValue({ status: { connectionId: 'c1', label: 'srv' }, hostKeyPrompt: { fingerprint: 'x' }, promptToken: 't' })
    backend.AcceptHostKey.mockResolvedValue({ status: { connectionId: 'c1', label: 'srv' } })
    await store().show('connect', null, true)
    await store().connect(profile)
    await store().acceptHostKey()
    expect(store()).toMatchObject({ route: 'c1', open: false, prompt: null })
  })

  it('never changes the route when Code Studio connects', async () => {
    await store().show('connect', null, true)
    await store().show('connect') // reopened from Code Studio
    await store().connect(profile)
    expect(backend.RouteRequests).not.toHaveBeenCalled()
    expect(store()).toMatchObject({ route: '', open: true, step: 'browse' })
  })

  it('keeps the old route when the server refuses', async () => {
    backend.RouteRequests.mockRejectedValue(new Error('not active'))
    await store().routeRequests('c2')
    expect(store()).toMatchObject({ route: '', error: 'not active', open: true })
  })
})
