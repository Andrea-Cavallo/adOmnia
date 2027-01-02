import { describe, expect, it, vi } from 'vitest'

vi.mock('../../bindings/github.com/Andrea-Cavallo/adOmnia/sshstudio', () => ({}))
vi.mock('../../bindings/github.com/Andrea-Cavallo/adOmnia/remotessh', () => ({}))

import { formatBytes, groupHosts, hostOfRoute, joinPath, loadBetween, parentFolder, parseTags, routeOf, showPane, type Profile, type Stats } from './ssh-studio-api'

const host = (name: string, group = '', address = ''): Profile => ({ id: name, name, group, host: address } as Profile)

describe('SSH Studio helpers', () => {
  it('groups hosts and searches every visible field', () => {
    const hosts = [host('web', 'prod', '10.0.0.5'), host('pi'), host('db', 'prod')]
    expect(groupHosts(hosts, '').map(([group, items]) => [group, items.length])).toEqual([['', 1], ['prod', 2]])
    expect(groupHosts(hosts, '10.0')[0][1][0].name).toBe('web')
    expect(groupHosts(hosts, 'nothing')).toEqual([])
  })
  it('walks remote paths without leaving the root', () => {
    expect([parentFolder('/srv/app'), parentFolder('/srv'), parentFolder('/')]).toEqual(['/srv', '/', '/'])
    expect([joinPath('/', 'a'), joinPath('/srv', 'a')]).toEqual(['/a', '/srv/a'])
  })
  it('finds hosts by tag', () => {
    const tagged = { ...host('web'), tags: ['Production'] } as Profile
    expect(groupHosts([tagged, host('pi')], 'prod').flatMap(([, items]) => items.map((item) => item.name))).toEqual(['web'])
    expect(parseTags(' a, b,,a ')).toEqual(['a', 'b'])
  })
  it('replaces the focused pane, never a visible one', () => {
    expect(showPane(['a', 'b'], 'b', 'c')).toEqual(['a', 'c'])
    expect(showPane(['a', 'b'], 'b', 'a')).toEqual(['a', 'b'])
    expect(showPane([], undefined, 'c')).toEqual(['c'])
  })
  it('tells its routes from the ones of Remote SSH', () => {
    expect([hostOfRoute(routeOf('p1')), hostOfRoute('c1'), hostOfRoute('')]).toEqual(['p1', null, null])
  })
  it('measures the load between two readings', () => {
    const at = (uptime: number, cpuBusy: number, cpuTotal: number, received: number) => ({ uptime, cpuBusy, cpuTotal, received, sent: 0 } as Stats)
    expect(loadBetween(at(10, 50, 100, 1000), at(12, 100, 300, 5000))).toEqual({ cpu: 25, received: 2000, sent: 0 })
    expect(loadBetween(at(100, 50, 100, 0), at(2, 1, 5, 0))).toBeNull()
  })
  it('formats sizes', () => {
    expect([0, 1023, 1024, 5 * 1024 ** 3].map((size) => formatBytes(size))).toEqual(['0 B', '1023 B', '1.0 KB', '5.0 GB'])
  })
})
