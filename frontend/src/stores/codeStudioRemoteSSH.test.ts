import { beforeEach, describe, expect, it, vi } from 'vitest'

const { AcceptHostKey, Browse, Connect, DeleteProfile, Disconnect, OpenFolder, Reconnect, SaveProfile } = vi.hoisted(() => ({ OpenFolder: vi.fn(), Connect: vi.fn(async () => ({ status: { connectionId: 'c1' } })), DeleteProfile: vi.fn(async () => undefined), SaveProfile: vi.fn(), AcceptHostKey: vi.fn(), Browse: vi.fn(async () => ({ path: '/home/dev', entries: [] })), Disconnect: vi.fn(async () => undefined), Reconnect: vi.fn(async () => ({ status: { label: 'dev@host' } })) }))
const { listGoIDERuns, hasActiveGoIDERuns, stopGoIDERun } = vi.hoisted(() => ({ listGoIDERuns: vi.fn(async () => [] as unknown[]), hasActiveGoIDERuns: vi.fn(async () => false), stopGoIDERun: vi.fn(async (_id: string) => undefined as void) }))
vi.mock('@/lib/code-studio-api', async (original) => ({ ...await original<object>(), listGoIDERuns, hasActiveGoIDERuns, stopGoIDERun }))
vi.mock('../../bindings/github.com/Andrea-Cavallo/adOmnia/remotessh', () => ({ AcceptHostKey, Browse, Connect, DeleteProfile, Disconnect, OpenFolder, Reconnect, SaveProfile }))

const resync = vi.hoisted(() => vi.fn(async (_id: string) => undefined))
vi.mock('@/components/code-studio/codeStudioLspSync', () => ({ resyncCodeStudioSession: resync }))

import { useCodeStudioStore } from './codeStudio'
import { useIdeLanguageServersStore } from './ideLanguageServers'
import { useCodeStudioLspStore } from './codeStudioLsp'
import { useRemoteSSHStore } from './codeStudioRemoteSSH'

const closeActiveSession = vi.fn(async () => true)
const saveDocument = vi.fn(async () => true)
const doc = { dirty: true, document: { id: 'd1', sessionId: 'ssh~c1~s1' } }

describe('Remote SSH disconnect with unsaved files', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    useCodeStudioStore.setState({ sessions: [{ id: 'ssh~c1~s1' }], documents: [doc], selectSession: vi.fn(async () => undefined), closeActiveSession, saveDocument } as never)
    useRemoteSSHStore.setState({ open: true, unsaved: null })
  })

  it('asks first and stays connected until answered', async () => {
    await useRemoteSSHStore.getState().disconnect('c1')
    expect(useRemoteSSHStore.getState().unsaved?.documents).toHaveLength(1)
    expect(Disconnect).not.toHaveBeenCalled()
  })

  it('discard closes the session and disconnects', async () => {
    await useRemoteSSHStore.getState().disconnect('c1')
    await useRemoteSSHStore.getState().settleUnsaved(false)
    expect(saveDocument).not.toHaveBeenCalled()
    expect(closeActiveSession).toHaveBeenCalledWith(true)
    expect(Disconnect).toHaveBeenCalledWith('c1')
  })

  it('stops what still runs before it closes the folders: a folder with a running process does not close', async () => {
    const calls: string[] = []
    listGoIDERuns.mockResolvedValueOnce([{ id: 'r1', status: 'running' }, { id: 'r0', status: 'exited' }])
    hasActiveGoIDERuns.mockResolvedValueOnce(true).mockResolvedValueOnce(false)
    stopGoIDERun.mockImplementationOnce(async (id: string) => { calls.push(`stop ${id}`) })
    useCodeStudioStore.setState({ documents: [], closeActiveSession: async () => { calls.push('close'); return true } } as never)
    await useRemoteSSHStore.getState().disconnect('c1')
    expect(calls).toEqual(['stop r1', 'close'])
    expect(Disconnect).toHaveBeenCalledWith('c1')
  })

  it('a slow folder listing does not replace a newer one: Open this folder opens what is shown', async () => {
    let answerHome = (_listing: unknown) => {}
    Browse.mockImplementationOnce(() => new Promise((resolve) => { answerHome = resolve }) as never).mockResolvedValueOnce({ path: '/srv/app', entries: [] } as never)
    useRemoteSSHStore.setState({ connectionId: 'c1', listing: null })
    const home = useRemoteSSHStore.getState().browse('')
    await useRemoteSSHStore.getState().browse('/srv/app')
    answerHome({ path: '/home/dev', entries: [] })
    await home
    expect(useRemoteSSHStore.getState().listing?.path).toBe('/srv/app')
  })

  it('reconnect clears the stale error and re-checks only the sessions of that connection', async () => {
    const handleFilesChanged = vi.fn(async () => undefined)
    useCodeStudioStore.setState({ error: 'not active', handleFilesChanged, sessions: [{ id: 'ssh~c1~s1' }, { id: 'ssh~c2~s1' }, { id: 'local' }] } as never)
    await useRemoteSSHStore.getState().reconnect('c1')
    expect(useCodeStudioStore.getState().error).toBeNull()
    expect(handleFilesChanged).toHaveBeenCalledExactlyOnceWith('ssh~c1~s1', { changes: [], overflow: true, limited: false })
  })

  it('reconnect sends the buffers to the new helper before it starts gopls', async () => {
    const calls: string[] = []
    resync.mockImplementation(async (id: string) => { calls.push(`buffers ${id}`) })
    useCodeStudioLspStore.setState({ ensureStarted: async (id: string) => { calls.push(`gopls ${id}`) } })
    useCodeStudioStore.setState({ handleFilesChanged: vi.fn(async () => undefined), sessions: [{ id: 'ssh~c1~s1' }, { id: 'local' }] } as never)
    await useRemoteSSHStore.getState().reconnect('c1')
    expect(calls).toEqual(['buffers ssh~c1~s1', 'gopls ssh~c1~s1'])
  })

  it('sends the buffers again when a folder still open here is reopened, and not for a new one', async () => {
    useCodeStudioLspStore.setState({ ensureStarted: vi.fn(async () => undefined) })
    useCodeStudioStore.setState({ handleFilesChanged: vi.fn(async () => undefined) } as never)
    useRemoteSSHStore.setState({ connectionId: 'c1' })
    resync.mockReset()
    OpenFolder.mockResolvedValueOnce({ id: 'ssh~c1~s2' }).mockResolvedValueOnce({ id: 'ssh~c1~s1' })
    await useRemoteSSHStore.getState().openFolder('/new')
    expect(resync).not.toHaveBeenCalled()
    await useRemoteSSHStore.getState().openFolder('/open')
    expect(resync).toHaveBeenCalledExactlyOnceWith('ssh~c1~s1')
  })

  it('reconnect restarts the language servers the lost helper was running, not the ones the user stopped', async () => {
    Reconnect.mockResolvedValue({ status: { label: 'dev@host' } })
    const restart = vi.fn(async () => undefined)
    useCodeStudioLspStore.setState({ ensureStarted: vi.fn(async () => undefined) })
    useIdeLanguageServersStore.setState({ restart, servers: { 'ssh~c1~s1': { python: { state: 'ready' }, rust: { state: 'stopped', userStopped: true }, java: { state: 'missing' }, typescript: { state: 'stopped' } } } })
    useCodeStudioStore.setState({ sessions: [{ id: 'ssh~c1~s1' }] as never, handleFilesChanged: vi.fn(async () => undefined) })
    await useRemoteSSHStore.getState().reconnect('c1')
    expect(restart.mock.calls).toEqual([['ssh~c1~s1', 'python'], ['ssh~c1~s1', 'typescript']])
  })

  it('a host key asked during Reconnect reopens the folders once accepted', async () => {
    useCodeStudioStore.setState({ handleFilesChanged: vi.fn(async () => undefined) } as never)
    useRemoteSSHStore.setState({ prompt: { key: { fingerprint: 'a' }, token: 't', label: 'dev@host' } } as never)
    AcceptHostKey.mockResolvedValueOnce({ status: { connectionId: 'c1' } })
    await useRemoteSSHStore.getState().acceptHostKey()
    expect(Reconnect).toHaveBeenCalledExactlyOnceWith('c1')
    expect(useRemoteSSHStore.getState()).toMatchObject({ open: false, prompt: null, busy: false })
  })

  it('a refused save keeps the connection and the buffer', async () => {
    saveDocument.mockResolvedValueOnce(false)
    await useRemoteSSHStore.getState().disconnect('c1')
    await useRemoteSSHStore.getState().settleUnsaved(true)
    expect(closeActiveSession).not.toHaveBeenCalled()
    expect(Disconnect).not.toHaveBeenCalled()
  })
})

describe('Remote SSH saved hosts', () => {
  const saved = { id: 'p1', name: 'dev@h', host: 'h', user: 'dev' }
  beforeEach(() => {
    vi.clearAllMocks()
    useRemoteSSHStore.setState({ error: null, profiles: [saved] } as never)
  })

  it('typing a saved host again keeps one entry', async () => {
    SaveProfile.mockResolvedValueOnce({ ...saved, identityFile: '/new' })
    await useRemoteSSHStore.getState().connect({ id: '', name: '', host: 'h', user: 'dev' })
    expect(useRemoteSSHStore.getState().profiles).toEqual([{ ...saved, identityFile: '/new' }])
  })

  it('removes the entry only when the backend did', async () => {
    DeleteProfile.mockRejectedValueOnce(new Error('disk full'))
    await useRemoteSSHStore.getState().deleteProfile('p1')
    expect(useRemoteSSHStore.getState()).toMatchObject({ error: 'disk full', profiles: [saved] })
    await useRemoteSSHStore.getState().deleteProfile('p1')
    expect(useRemoteSSHStore.getState()).toMatchObject({ error: null, profiles: [] })
  })
})

describe('Remote SSH host key confirmation', () => {
  const key = (fingerprint: string) => ({ host: 'host', port: 22, algorithm: 'ED25519', fingerprint })
  const status = { connectionId: 'c1', label: 'dev@host' }
  beforeEach(() => {
    vi.clearAllMocks()
    useRemoteSSHStore.setState({ open: true, step: 'hostkey', error: null, listing: null, prompt: { key: key('SHA256:a'), token: 't1', label: 'dev@host' } } as never)
  })

  it('opens the folder picker once the key is accepted', async () => {
    AcceptHostKey.mockResolvedValueOnce({ status })
    await useRemoteSSHStore.getState().acceptHostKey()
    expect(useRemoteSSHStore.getState()).toMatchObject({ step: 'browse', prompt: null, error: null, busy: false })
  })

  it.each([['SHA256:a', 'known_hosts'], ['SHA256:b', 'different key']])('asks again and says why when %s comes back', async (fingerprint, reason) => {
    AcceptHostKey.mockResolvedValueOnce({ status, hostKeyPrompt: key(fingerprint), promptToken: 't2' })
    await useRemoteSSHStore.getState().acceptHostKey()
    const state = useRemoteSSHStore.getState()
    expect(state).toMatchObject({ step: 'hostkey', busy: false, prompt: { token: 't2', key: { fingerprint } } })
    expect(state.error).toContain(reason)
    expect(Browse).not.toHaveBeenCalled()
  })
})
