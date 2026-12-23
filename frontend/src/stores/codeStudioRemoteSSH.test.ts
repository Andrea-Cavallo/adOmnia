import { beforeEach, describe, expect, it, vi } from 'vitest'

const { Disconnect } = vi.hoisted(() => ({ Disconnect: vi.fn(async () => undefined) }))
vi.mock('../../bindings/github.com/Andrea-Cavallo/adOmnia/remotessh', () => ({ Disconnect }))

import { useCodeStudioStore } from './codeStudio'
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

  it('a refused save keeps the connection and the buffer', async () => {
    saveDocument.mockResolvedValueOnce(false)
    await useRemoteSSHStore.getState().disconnect('c1')
    await useRemoteSSHStore.getState().settleUnsaved(true)
    expect(closeActiveSession).not.toHaveBeenCalled()
    expect(Disconnect).not.toHaveBeenCalled()
  })
})
