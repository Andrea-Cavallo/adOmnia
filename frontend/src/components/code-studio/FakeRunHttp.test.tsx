// @vitest-environment happy-dom
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

// Il runtime Wails interroga il suo server già all'import: qui non c'è.
vi.hoisted(() => { vi.stubGlobal('fetch', () => new Promise(() => {})) })
const mocks = vi.hoisted(() => ({ preview: vi.fn(), confirm: vi.fn(), debug: vi.fn() }))
vi.mock('@/lib/code-studio-debug-api', () => ({}))
vi.mock('@/lib/code-studio-api', () => ({ subscribeGoIDEEvents: vi.fn() }))
vi.mock('./fakeRunHttpVerify', () => ({ previewHttpVerification: mocks.preview, confirmHttpVerification: mocks.confirm, openDebugger: mocks.debug }))
vi.mock('./codeStudioAuthorize', () => ({ requestProjectTools: vi.fn() }))
vi.mock('./fakeRunEditor', async () => {
  const { create } = await import('zustand')
  return { useFakeRunLookup: create(() => ({ lookups: {}, focus: null })), openFakeRunAtCaret: vi.fn(), clearFakeRunLookup: vi.fn(), openFakeRunStepFile: vi.fn(), highlightFakeRunStep: () => () => {} }
})
vi.mock('./fakeRunAsk', () => ({ askWhy: vi.fn() }))
vi.mock('./fakeRunEngine', () => ({}))
vi.mock('./codeStudioCommands', () => ({ REMOTE_NO_AI: '' }))
vi.mock('./aiPolicyGate', () => ({ aiDestination: () => 'Sends' }))
vi.mock('@/lib/aiAvailability', () => ({ isAICompanionAvailable: () => true }))
vi.mock('@/stores/codeStudio', async () => {
  const { create } = await import('zustand')
  return { useCodeStudioStore: create(() => ({ sessions: [], documents: [] })) }
})

import { useCodeStudioStore } from '@/stores/codeStudio'
import { openFakeRun, setInputs, useFakeRunStore } from '@/stores/codeStudioFakeRun'
import { useDevContextStore } from '@/stores/devcontext'
import { useDevSessionStore } from '@/stores/devSession'
import { PanelVisibleContext } from '@/components/layout/PanelActivity'
import { CodeStudioFakeRunPanel } from './CodeStudioFakeRunPanel'
import { readHeaders } from './FakeRunRequestFields'
import { useDecidedMode } from './fakeRunRoutes'
import { useFakeRunVerifyStore } from './fakeRunVerify'

const open = (name: string) => openFakeRun('s', 'd', 'orders.go', 'go', { name, scope: `${name}#0`, kind: 'function', line: 1, column: 6, startLine: 1, endLine: 1, body: `func ${name}(r *http.Request) {}` })
const route = (method: string, path: string) => ({ id: `${method} ${path}`, kind: 'route', label: path, sources: [], attrs: { method, path, declFile: 'orders.go', declLine: '1', declName: 'get' } })

describe('Fake Run of an HTTP handler', () => {
  let host: HTMLDivElement
  let root: Root
  const run = () => useFakeRunStore.getState().runs.s
  const render = () => act(async () => root.render(<CodeStudioFakeRunPanel sessionId="s" visible />))
  const setRoutes = (...entities: object[]) => act(async () => useDevContextStore.setState({ snapshots: { s: { root: '/', entities } } } as never))
  const field = <T extends HTMLElement = HTMLInputElement>(label: string) => [...host.querySelectorAll('label')].find((item) => item.textContent!.startsWith(label))?.nextElementSibling as T
  const type = (label: string, text: string) => act(async () => {
    const element = field(label)
    Object.getOwnPropertyDescriptor(Object.getPrototypeOf(element), 'value')!.set!.call(element, text)
    element.dispatchEvent(new Event(element.tagName === 'SELECT' ? 'change' : 'input', { bubbles: true }))
  })
  const button = (label: string) => [...window.document.querySelectorAll('button')].find((item) => item.textContent === label)

  beforeEach(() => {
    vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
    useCodeStudioStore.setState({ sessions: [{ id: 's', project: { realPath: '/shop', authorization: 'tooling-permitted' } }] } as never)
    useDevContextStore.setState({ snapshots: {}, ensure: async () => {} })
    open('get')
    host = window.document.body.appendChild(window.document.createElement('div'))
    root = createRoot(host)
  })
  afterEach(() => {
    act(() => root.unmount())
    host.remove()
    useFakeRunStore.setState({ runs: {} })
    useDecidedMode.setState({}, true)
    useFakeRunVerifyStore.setState({ verifications: {} })
    vi.clearAllMocks()
  })

  it('starts as a request when its route is found, and becomes a function call only by choice', async () => {
    await render()
    expect(field('Simulate as')).toBeUndefined()
    await setRoutes(route('POST', '/orders/{id}'))
    expect(run()).toMatchObject({ phase: 'inputs', http: { method: 'POST', path: '/orders/{id}' } })
    expect(field('Path').value).toBe('/orders/{id}')
    await type('Simulate as', 'function')
    expect(run().http).toBeNull()
    expect(field('r').tagName).toBe('TEXTAREA')
    await setRoutes(route('POST', '/orders/{id}'))
    expect(run().http).toBeNull()
  })

  it('another function without a route stays a function call, and the handler is a request again', async () => {
    await render()
    await setRoutes(route('POST', '/orders'))
    await act(async () => open('helper'))
    expect(run().http).toBeNull()
    expect(field('Simulate as')).toBeUndefined()
    await act(async () => open('get'))
    expect(run().http).toMatchObject({ path: '/orders' })
  })

  it('does not replace values already typed', async () => {
    setInputs('s', [{ name: 'r', type: '*http.Request', value: 'nil' }])
    await render()
    await setRoutes(route('POST', '/orders'))
    expect(run()).toMatchObject({ http: null, inputs: [{ value: 'nil' }] })
  })

  it('with more routes the user chooses one before anything can start', async () => {
    await render()
    await setRoutes(route('GET', '/a'), route('POST', '/b/{id}'))
    expect(field<HTMLSelectElement>('Simulate as').selectedOptions[0].textContent).toBe('Choose a route…')
    expect([button('Prepare')!.disabled, button('Run')!.disabled]).toEqual([true, true])
    await type('Simulate as', 'POST /b/{id}')
    expect(run().http).toMatchObject({ method: 'POST', path: '/b/{id}' })
    expect(button('Run')!.disabled).toBe(false)
  })

  it('edits method, path, headers and body, and refuses a path to another host', async () => {
    await render()
    await setRoutes(route('POST', '/orders'))
    await type('Method', 'PUT')
    await type('Path', '/orders/7')
    await type('Headers', 'Content-Type: application/json\nX-Ti')
    expect(field('Headers').value).toBe('Content-Type: application/json\nX-Ti')
    expect(host.textContent).toContain('Line 2 is not used')
    await type('Headers', 'Content-Type: application/json\nX-Time: 10:30')
    await type('Body', '{"n":1}')
    expect(run()).toMatchObject({ phase: 'ready', http: { method: 'PUT', path: '/orders/7', headers: { 'Content-Type': 'application/json', 'X-Time': '10:30' }, body: '{"n":1}' } })
    await type('Path', '//evil.example/x')
    expect(host.textContent).toContain('without a host')
    expect(button('Run')!.disabled).toBe(true)
  })

  it('reads a header without a value, and keeps the last of two with the same name', () => {
    expect(readHeaders('A:\n\nB: 1\nB: 2\n')).toEqual({ headers: { A: '', B: '2' }, wrong: null })
  })

  describe('verification', () => {
    const trace = { steps: [{ path: 'orders.go', line: 1, function: 'get', note: '', stack: [], variables: [] }], returns: ['200', '{}'], panic: null, assumptions: [] }
    const http = { method: 'DELETE', path: '/orders/7', headers: { 'X-A': 'b' }, body: 'text' }
    const show = async (phase: object) => {
      useFakeRunStore.setState(({ runs }) => ({ runs: { s: { ...runs.s, http, phase: 'done', trace, sources: [], step: 0, error: null, stale: false } as never } }))
      await act(async () => useFakeRunVerifyStore.setState({ verifications: { s: { trace, inputs: run().inputs, attempt: Symbol('x'), ...phase } as never } }))
      await render()
    }

    it('asks with the warning, the method and the final address', async () => {
      await show({ phase: 'confirm-http', plan: { http: { ...http, path: '/orders/{{id}}' }, sent: http, secrets: {}, service: { service: 'shop', title: 'cmd/api' }, base: 'http://localhost:8080', warnings: ['Look here.'] } })
      const dialog = window.document.querySelector('[role=dialog]')!
      expect(dialog.textContent).toContain('This sends a real request to your service. It can change data.')
      expect(dialog.querySelector('pre')!.textContent).toBe('DELETE http://localhost:8080/orders/7\nX-A: b\n\ntext')
      expect(dialog.textContent).toContain('Send DELETE /orders/7 for real?')
      expect(dialog.textContent).toContain('Service: shop (cmd/api)')
      expect(dialog.textContent).toContain('Look here.')
      expect(dialog.textContent).toContain('adOmnia adds X-AdOmnia-Request-ID and traceparent to follow the request')
      expect(mocks.confirm).not.toHaveBeenCalled()
      await act(async () => button('Send')!.click())
      expect(mocks.confirm).toHaveBeenCalledExactlyOnceWith('s')
    })

    it('names only the headers that adOmnia really adds', async () => {
      const text = () => window.document.querySelector('[role=dialog]')!.textContent
      const plan = { http, sent: { ...http, headers: { Traceparent: 'mine' } }, secrets: {}, service: null, base: null, warnings: [] }
      await show({ phase: 'confirm-http', plan })
      expect(text()).toContain('adOmnia adds X-AdOmnia-Request-ID to follow the request')
      const { prefs } = useDevSessionStore.getState()
      await act(async () => useDevSessionStore.setState({ prefs: { ...prefs, correlationHeader: false } }))
      expect(text()).not.toContain('adOmnia adds')
      useDevSessionStore.setState({ prefs })
    })

    it('is not asked over another section of the app', async () => {
      await show({ phase: 'refused', reason: 'x' })
      const shown = (visible: boolean) => act(async () => root.render(<PanelVisibleContext value={visible}><CodeStudioFakeRunPanel sessionId="s" visible /></PanelVisibleContext>))
      await shown(false)
      await act(async () => useFakeRunVerifyStore.setState({ verifications: { s: { trace, inputs: run().inputs, attempt: Symbol('x'), phase: 'confirm-http', plan: { http, sent: http, secrets: {}, service: null, base: null, warnings: [] } } as never } }))
      expect(window.document.querySelector('[role=dialog]')).toBeNull()
      await shown(true)
      expect(window.document.querySelector('[role=dialog]')).toBeNull()
    })

    it('says when it is paused at a breakpoint, and can be stopped', async () => {
      const controller = new AbortController()
      await show({ phase: 'requesting', message: 'Waiting for the response…', controller, liveSessionId: 'live', runId: 'r1' })
      expect(host.textContent).toContain('Waiting for the response…')
      await act(async () => useDevSessionStore.setState({ runs: { r1: { state: 'paused' } } } as never))
      expect(host.textContent).toContain('Paused at a breakpoint. The comparison continues when the response arrives.')
      await act(async () => button('Open the debugger')!.click())
      expect(mocks.debug).toHaveBeenCalledExactlyOnceWith('s')
      await act(async () => button('Stop')!.click())
      expect(controller.signal.aborted).toBe(true)
      expect(host.textContent).toContain('Stopped. Nothing was compared. The request was already sent')
    })

    it('uses the HTTP check for a request', async () => {
      await show({ phase: 'refused', reason: 'x' })
      await act(async () => button('Verify for real')!.click())
      expect(mocks.preview).toHaveBeenCalledExactlyOnceWith('s')
    })
  })
})
