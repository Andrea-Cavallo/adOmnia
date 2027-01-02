import { describe, expect, it } from 'vitest'
import type { DevEntity } from '@/lib/devcontext-api'
import { canDebugRoute, sortedRoutes } from './CodeStudioRoutesPanel'

const route = (method: string, path: string, attrs: Record<string, string> = {}, file = 'internal/api/api.go'): DevEntity => ({
  id: `route:${method}:${path}`, kind: 'route', label: `${method} ${path}`, attrs: { method, path, ...attrs },
  sources: [{ detector: 'test', file, line: 3 }], confidence: 'certain',
})

describe('CodeStudioRoutesPanel helpers', () => {
  it('lists only routes, by path then method', () => {
    const table: DevEntity = { ...route('GET', '/x'), id: 'table:x', kind: 'table' }
    const sorted = sortedRoutes([route('POST', '/orders'), table, route('GET', '/health'), route('GET', '/orders')])
    expect(sorted.map((item) => item.label)).toEqual(['GET /health', 'GET /orders', 'POST /orders'])
  })

  it('offers Debug only for Go handlers, where Delve runs', () => {
    expect(canDebugRoute(route('GET', '/orders', { declFile: 'internal/api/api.go', declLine: '30' }))).toBe(true)
    expect(canDebugRoute(route('GET', '/orders', { declFile: 'src/Orders.java', declLine: '12' }))).toBe(false)
    expect(canDebugRoute(route('GET', '/orders', {}, 'app/main.py'))).toBe(false)
  })
})
