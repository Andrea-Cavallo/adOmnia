import { describe, expect, it } from 'vitest'
import { scanWorkspaceState } from './WorkspacePanel'

describe('scanWorkspaceState (F-6e1e357ec2)', () => {
  it('finds secrets in open tabs, not only collections and environments', () => {
    const state = JSON.stringify({
      version: 2,
      openTabs: [{ id: 't1', name: 'Login', response: { body: 'Authorization: Bearer abcdefghijklmnopqrstuvwxyz0123456789' } }],
      settings: {},
      flows: [],
    })
    expect(scanWorkspaceState(state, [], []).totalFindings).toBeGreaterThan(0)
  })

  it('finds secrets in flows and dockerLab state', () => {
    const state = JSON.stringify({
      flows: [{ id: 'f1', name: 'Flow', steps: [{ request: { url: 'https://x.example/?password=secret123' } }] }],
      dockerLab: { lastLab: { env: 'postgres://user:password123@db:5432/app' } },
    })
    expect(scanWorkspaceState(state, [], []).totalFindings).toBeGreaterThan(0)
  })

  it('still scans collections and environments passed in', () => {
    const state = JSON.stringify({ version: 2, openTabs: [] })
    const collections = [{
      id: 'c1', name: 'API', children: [{
        id: 'r1', name: 'Login', type: 'request', method: 'POST', url: 'https://x.example/login',
        headers: [{ id: 'h', key: 'Authorization', value: 'Bearer abcdefghijklmnopqrstuvwxyz0123456789', enabled: true }],
        params: [], bodies: [], auth: { type: 'none' },
      }],
    }] as never
    expect(scanWorkspaceState(state, collections, []).totalFindings).toBeGreaterThan(0)
  })

  it('reports no findings for a clean state', () => {
    const state = JSON.stringify({
      version: 2,
      openTabs: [{ id: 't1', name: 'Home' }],
      settings: { appearance: { theme: 'dark' } },
      flows: [],
    })
    expect(scanWorkspaceState(state, [], []).totalFindings).toBe(0)
  })
})
