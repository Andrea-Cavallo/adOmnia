import { expect, it } from 'vitest'
import { agentFolders } from './agentFolders'

it('groups agents by their working directory including project defaults and Windows aliases', () => {
  const agents = [
    { id: 'a', folder: '' },
    { id: 'b', folder: 'C:\\Dev\\App\\' },
    { id: 'c', folder: 'c:/dev/app' },
    { id: 'd', folder: 'C:/previous' },
  ]
  const groups = agentFolders(agents, 'C:/Dev/App', [{ agentId: 'd', folder: 'C:/Dev/App' }])
  expect(groups).toHaveLength(1)
  expect(groups[0].name).toBe('App')
  expect(groups[0].agents).toEqual(agents)
})

it('distinguishes identically named folders and respects case on Unix', () => {
  const agents = ['/foo/app', '/bar/app', '/foo/App'].map(folder => ({ id: folder, folder }))
  expect(agentFolders(agents, '/', []).map(group => group.name)).toEqual(['/foo/app', '/bar/app', 'App'])
})
