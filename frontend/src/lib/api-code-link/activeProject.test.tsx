// @vitest-environment happy-dom
import { act } from 'react'
import { createRoot } from 'react-dom/client'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { useRouteForRequest } from '@/lib/devsession/useRouteForRequest'
import { useCodeStudioStore } from '@/stores/codeStudio'
import { useDevContextStore } from '@/stores/devcontext'
import { openRequestInCodeStudio } from './actions'
import { useApiCodeLinkStore } from './linkStore'

const scan = vi.hoisted(() => vi.fn())
vi.mock('@/lib/devcontext-api', async (original) => ({ ...await original<object>(), scanRecentProjectRoutes: scan }))

const studio = useCodeStudioStore.getState()
const context = useDevContextStore.getState()
const selectSession = vi.fn(async () => {})
const openLocation = vi.fn(async () => {})

const health = (root: string, file: string, method = 'GET', path = '/health') => ({
  root, entities: [{ id: `route:${method} ${path}`, kind: 'route', label: path, attrs: { method, path, declFile: file, declLine: '41', declName: file }, sources: [] }],
})

// "adOmnia" sorts before "adomnia-logistics": the alphabetical winner is the wrong project.
beforeEach(() => {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  useCodeStudioStore.setState({
    initialized: true, activeSessionId: 'logistics', selectSession, openLocation,
    sessions: [{ id: 'app', project: { name: 'adOmnia', rootPath: '/w/adOmnia' } }, { id: 'logistics', project: { name: 'adomnia-logistics', rootPath: '/w/adomnia-logistics' } }] as typeof studio.sessions,
  })
  useDevContextStore.setState({
    ensure: async () => {},
    // ANY scores lower than GET: the active project must win even with the weaker match.
    snapshots: { app: health('/w/adOmnia', 'gateway.go'), logistics: health('/w/adomnia-logistics', 'handlers.go', 'ANY') } as unknown as typeof context.snapshots,
  })
})

afterEach(() => {
  useCodeStudioStore.setState(studio, true)
  useDevContextStore.setState(context, true)
  useApiCodeLinkStore.getState().closeChooser()
  vi.clearAllMocks()
  vi.unstubAllGlobals()
})

it('shows the handler of the active project and follows a project switch', async () => {
  const seen: Array<string | undefined> = []
  const Probe = () => { seen.push(useRouteForRequest('GET', 'http://localhost:8081/health')?.goSessionId); return null }
  const root = createRoot(document.createElement('div'))
  await act(async () => root.render(<Probe />))
  await vi.waitFor(() => expect(seen[seen.length - 1]).toBe('logistics'))
  expect(seen).not.toContain('app')
  await act(async () => useCodeStudioStore.setState({ activeSessionId: 'app' }))
  expect(seen[seen.length - 1]).toBe('app')
  act(() => root.unmount())
})

it('opens the handler without leaving the active project', async () => {
  await openRequestInCodeStudio({ requestTabId: '', method: 'GET', url: 'http://localhost:8081/health' })
  expect(openLocation).toHaveBeenCalledWith('handlers.go', 41, 1)
  expect(selectSession).not.toHaveBeenCalled()
})

it('asks before switching to the only project that serves the request', async () => {
  useDevContextStore.setState({ snapshots: { app: health('/w/adOmnia', 'gateway.go'), logistics: health('/w/adomnia-logistics', 'x.go', 'GET', '/other') } as unknown as typeof context.snapshots })
  await openRequestInCodeStudio({ requestTabId: '', method: 'GET', url: 'http://localhost:8081/health' })
  expect(selectSession).not.toHaveBeenCalled()
  expect(useApiCodeLinkStore.getState().chooser?.choices).toHaveLength(1)
})

it('offers a recent project that is not open and opens it only on choice', async () => {
  const openProject = vi.fn(async (path?: string) => {
    useCodeStudioStore.setState((state) => ({ activeSessionId: 'new', sessions: [...state.sessions, { id: 'new', project: { name: 'billing', rootPath: path } }] as typeof studio.sessions }))
  })
  const recent = (rootPath: string, available = true) => ({ name: rootPath, rootPath, realPath: rootPath, available })
  useCodeStudioStore.setState({ openProject, recentProjects: [recent('/w/adOmnia'), recent('/w/billing'), recent('/w/gone', false)] as unknown as typeof studio.recentProjects })
  scan.mockResolvedValue(health('/w/billing', 'invoices.go', 'GET', '/invoices'))
  await openRequestInCodeStudio({ requestTabId: '', method: 'GET', url: 'http://localhost:8081/invoices' })
  expect(scan.mock.calls).toEqual([['/w/billing']])
  expect(openProject).not.toHaveBeenCalled()
  await useApiCodeLinkStore.getState().chooser?.choices[0].run()
  expect(openProject).toHaveBeenCalledWith('/w/billing')
  expect(openLocation).toHaveBeenCalledWith('invoices.go', 41, 1)
})
