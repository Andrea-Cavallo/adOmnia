import { expect, it } from 'vitest'
import { projectStorageKey } from './remoteSession'

it('keeps the same path on two servers and on this computer apart, across sessions', () => {
  expect(projectStorageKey('session-1', '/srv/app')).toBe('/srv/app')
  expect(projectStorageKey('ssh~a~s1', '/srv/app')).toBe(projectStorageKey('ssh~a~s2', '/srv/app'))
  expect(projectStorageKey('ssh~a~s1', '/srv/app')).not.toBe(projectStorageKey('ssh~b~s1', '/srv/app'))
})
