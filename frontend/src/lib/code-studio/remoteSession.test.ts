import { expect, it } from 'vitest'
import { localSessions, projectStorageKey, sessionMenuLabel, sessionStorageKey } from './remoteSession'

it('keeps the same path on two servers and on this computer apart, across sessions', () => {
  expect(projectStorageKey('session-1', '/srv/app')).toBe('/srv/app')
  expect(projectStorageKey('ssh~a~s1', '/srv/app')).toBe(projectStorageKey('ssh~a~s2', '/srv/app'))
  expect(projectStorageKey('ssh~a~s1', '/srv/app')).not.toBe(projectStorageKey('ssh~b~s1', '/srv/app'))
})

it('looks a folder of this computer up among local projects only', () => {
  const project = { realPath: '/srv/app' }
  const sessions = ['ssh~a~s1', 'ssh~b~s1', 'local'].map((id) => ({ id, project }))
  expect(localSessions(sessions).map((session) => session.id)).toEqual(['local'])
  expect(new Set(sessions.map(sessionStorageKey)).size).toBe(3)
})

it('tells projects with the same name apart in the project list', () => {
  const at = (id: string, rootPath: string, name = 'project') => ({ id, project: { name, rootPath } })
  const all = [at('ssh~a~s1', '/srv/project'), at('ssh~b~s1', '/srv/project'), at('local', 'C:/work/project'), at('alone', 'C:/work/other', 'other')]
  expect(sessionMenuLabel(all[0], all, 'dev@one:22')).toBe('project · SSH · dev@one:22 · /srv/project')
  expect(all.map((session) => sessionMenuLabel(session, all))).toEqual([
    'project · SSH · a · /srv/project', 'project · SSH · b · /srv/project', 'project · C:/work/project', 'other',
  ])
})
