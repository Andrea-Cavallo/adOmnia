import { beforeEach, expect, it, vi } from 'vitest'
import type { GoIDESession } from '@/lib/code-studio-api'
import { readRunHistory } from '@/lib/code-studio/codeStudioRunHistory'
import { sessionStorageKey } from '@/lib/code-studio/remoteSession'
import { useCodeStudioStore } from './codeStudio'

const session = (id: string) => ({ id, project: { name: 'app', rootPath: '/srv/app', realPath: '/srv/app' } }) as unknown as GoIDESession
const sessions = ['ssh~a~s1', 'ssh~b~s1', 'local'].map(session)

beforeEach(() => {
  const data = new Map<string, string>()
  vi.stubGlobal('localStorage', { getItem: (key: string) => data.get(key) ?? null, setItem: (key: string, value: string) => { data.set(key, value) }, removeItem: (key: string) => { data.delete(key) } })
})

it('keeps the run history of the same path on two servers and here apart', () => {
  useCodeStudioStore.setState({ sessions, configByRun: Object.fromEntries(sessions.map(({ id }) => [`${id}~run`, 'shared-config'])) })
  for (const { id } of sessions) {
    const payload = { id: `${id}~run`, sessionId: id, kind: 'run', status: 'exited', exitCode: 0, command: `run on ${id}`, workingDirectory: '', startedAt: '', durationMillis: 1 }
    useCodeStudioStore.getState().handleEvent({ version: 1, type: 'run.finished', sessionId: id, resourceId: payload.id, sequence: 0, timestamp: '', payload })
  }
  for (const item of sessions) expect(readRunHistory(sessionStorageKey(item)).map((entry) => entry.command)).toEqual([`run on ${item.id}`])
})
