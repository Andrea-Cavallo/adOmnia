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

describe('a run ended by a lost connection', () => {
  it('says why in the console, on a line that is not taken for the header', () => {
    const payload = { id: 'ssh~c~s~run-1', sessionId: 'ssh~c~s', kind: 'run', status: 'failed', error: 'The connection to the server was lost before this finished.', command: 'go run .', workingDirectory: '', startedAt: '', durationMillis: 5 }
    useCodeStudioStore.setState({ executions: [], consoleByRun: {} })
    useCodeStudioStore.getState().handleEvent({ version: 1, type: 'run.finished', sessionId: 'ssh~c~s', resourceId: payload.id, sequence: 0, timestamp: '', payload })
    const last = useCodeStudioStore.getState().consoleByRun[payload.id].slice(-1)[0]
    expect(last?.text).toContain('connection to the server was lost')
    expect(last?.sequence).toBeGreaterThan(0)
  })
})

describe('a run that ends before its start is answered', () => {
  it('stays finished when the late answer still says running', async () => {
    const running = { id: 'fast', sessionId: 'ssh~c~s', kind: 'build', status: 'running', command: 'go build', workingDirectory: '', startedAt: '', durationMillis: 0 }
    const finished = { ...running, status: 'exited', exitCode: 0, durationMillis: 5 }
    useCodeStudioStore.setState({ executions: [], consoleByRun: {} })
    open('ssh~c~s', async () => true)
    api.startGoIDERun.mockImplementationOnce(async () => {
      useCodeStudioStore.getState().handleEvent({ version: 1, type: 'run.finished', sessionId: 'ssh~c~s', resourceId: 'fast', sequence: 1, timestamp: '', payload: finished })
      return running
    })
    await useCodeStudioStore.getState().startRun('build')
    expect(useCodeStudioStore.getState().executions).toEqual([finished])
  })
})
