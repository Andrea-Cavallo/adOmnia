import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('@/stores/codeStudio', async () => {
  const { create } = await import('zustand')
  return { useCodeStudioStore: create(() => ({ sessions: [], documents: [] })) }
})
vi.mock('@/stores/devcontext', async () => {
  const { create } = await import('zustand')
  return { useDevContextStore: create(() => ({ snapshots: {} })) }
})

import type { ScopedExplainTarget } from '@/lib/code-studio/explainTarget'
import { useCodeStudioStore } from '@/stores/codeStudio'
import { openFakeRun, useFakeRunStore } from '@/stores/codeStudioFakeRun'
import { useDevContextStore } from '@/stores/devcontext'
import { chooseRoute, chosenRoute, currentRoutes, routeOfRun } from './fakeRunRoutes'

const BODY = 'func (h *Orders) Get(w http.ResponseWriter, r *http.Request) {\n}'
const target: ScopedExplainTarget = { name: '(*Orders).Get', scope: 'Get#0', kind: 'method', line: 5, column: 18, startLine: 5, endLine: 6, body: BODY }
const text = `package api\n\n// Get\n// reads\n${BODY}\n`
const route = (method: string, path: string, attrs: Record<string, string> = {}) => ({
  id: `${method} ${path}`, kind: 'route', label: `${method} ${path}`, confidence: 'inferred', sources: [{ detector: 'x', file: 'routes.go', line: 9 }],
  attrs: { method, path, declFile: 'orders.go', declLine: '5', declName: 'Orders.Get', ...attrs },
})
const setRoutes = (...entities: object[]) => useDevContextStore.setState({ snapshots: { s: { root: '/shop', entities } } } as never)
const setDocument = (buffer: string, savedContent = buffer) => useCodeStudioStore.setState({ documents: [{ document: { id: 'd', sessionId: 's', relativePath: 'orders.go' }, buffer, savedContent, dirty: buffer !== savedContent }] } as never)
const run = () => useFakeRunStore.getState().runs.s
const found = () => currentRoutes(run()).map(({ id }) => id)

beforeEach(() => {
  useCodeStudioStore.setState({ sessions: [{ id: 's', project: { realPath: '/shop' } }] } as never)
  setDocument(text)
  openFakeRun('s', 'd', 'orders.go', 'go', target)
})
afterEach(() => useFakeRunStore.setState({ runs: {} }))

describe('handler routes', () => {
  it('are those whose declaration is this function', () => {
    setRoutes(route('GET', '/orders/{id}'), route('GET', '/a', { declLine: '9' }), route('GET', '/b', { declFile: 'other.go' }), route('GET', '/c', { declName: 'Carts.List' }),
      { ...route('GET', '/d'), attrs: { method: 'GET', path: '/d' } }, { ...route('GET', '/e'), kind: 'topic' })
    expect(found()).toEqual(['GET /orders/{id}'])
  })

  it('follow the saved text, not lines still to be saved', () => {
    setRoutes(route('GET', '/orders/{id}'))
    setDocument(`// new\n\n${text}`, text)
    openFakeRun('s', 'd', 'orders.go', 'go', { ...target, line: 7, startLine: 7, endLine: 8 })
    expect(found()).toEqual(['GET /orders/{id}'])
    setDocument(`// new\n\n${text}`)
    expect(found()).toEqual([])
  })

  it('accept the line of an annotation above the function in other languages', () => {
    const java = { ...target, name: 'get(Long)', line: 5, startLine: 5, body: 'Order get(Long id) {\n}' }
    const file = 'class Orders {\n\n@GetMapping("/orders/{id}")\n@Valid\nOrder get(Long id) {\n}\n'
    setDocument(file)
    useFakeRunStore.setState({ runs: {} })
    setRoutes(route('GET', '/orders/{id}', { declLine: '3', declName: 'Orders.get' }), route('GET', '/x', { declLine: '1', declName: 'Orders.get' }))
    openFakeRun('s', 'd', 'orders.go', 'java', java)
    expect(found()).toEqual(['GET /orders/{id}'])
  })

  it('with more than one, the request says which; otherwise the user chooses', () => {
    setRoutes(route('GET', '/orders/{id}'), route('GET', '/orders/last'), route('POST', '/orders/{id}'))
    const routes = currentRoutes(run())
    const serving = (method: string, path: string) => chosenRoute(routes, { method, path, headers: {}, body: '' })?.id
    expect(serving('GET', '/orders/last')).toBe('GET /orders/last')
    expect(serving('POST', '/orders/7?x=1')).toBe('POST /orders/{id}')
    expect(serving('GET', '')).toBeUndefined()
    expect(serving('GET', '/%zz')).toBeUndefined()
    chooseRoute('s', routes[2])
    expect(run()).toMatchObject({ phase: 'inputs', http: { method: 'POST', path: '/orders/{id}' } })
    expect(routeOfRun('s')).toBe('POST /orders/{id}')
  })
})
