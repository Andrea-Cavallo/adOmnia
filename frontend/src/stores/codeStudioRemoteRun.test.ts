import { beforeEach, describe, expect, it, vi } from 'vitest'

const api = vi.hoisted(() => ({ startGoIDERun: vi.fn(async (request: { sessionId: string }) => ({ id: 'run', sessionId: request.sessionId, kind: 'build', status: 'running', command: 'go build', workingDirectory: '', startedAt: '', durationMillis: 0 })) }))
vi.mock('@/lib/code-studio-api', async (original) => ({ ...await original<object>(), ...api }))

import { useCodeStudioStore, type GoIDEEditorDocument } from './codeStudio'

const dirty = (sessionId: string) => ({ document: { id: 'd', sessionId, relativePath: 'main.go' }, dirty: true }) as unknown as GoIDEEditorDocument
const open = (sessionId: string, saveAllDocuments: () => Promise<boolean>) =>
  useCodeStudioStore.setState({ activeSessionId: sessionId, documents: [dirty(sessionId)], error: null, saveAllDocuments })

describe('save before a remote run', () => {
  beforeEach(() => { api.startGoIDERun.mockClear() })

  it('does not start when a required save fails', async () => {
    open('ssh~c~s', async () => false)
    await useCodeStudioStore.getState().startRun('build')
    expect(api.startGoIDERun).not.toHaveBeenCalled()
    expect(useCodeStudioStore.getState().error).toMatch(/Not started: main.go/)
  })

  it('saves first, then starts', async () => {
    const save = vi.fn(async () => { expect(api.startGoIDERun).not.toHaveBeenCalled(); return true })
    open('ssh~c~s', save)
    await useCodeStudioStore.getState().startRun('build')
    expect(save).toHaveBeenCalledWith('ssh~c~s')
    expect(api.startGoIDERun).toHaveBeenCalledOnce()
  })

  it('leaves local projects as they were', async () => {
    const save = vi.fn(async () => false)
    open('local', save)
    await useCodeStudioStore.getState().startRun('build')
    expect(save).not.toHaveBeenCalled()
    expect(api.startGoIDERun).toHaveBeenCalledOnce()
  })
})
