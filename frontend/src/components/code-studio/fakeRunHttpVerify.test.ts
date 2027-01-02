// @vitest-environment happy-dom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

// Il runtime Wails interroga il suo server già all'import: qui non c'è.
vi.hoisted(() => { vi.stubGlobal('fetch', () => new Promise(() => {})) })
const mocks = vi.hoisted(() => ({ ensure: vi.fn(), wait: vi.fn(), begin: vi.fn(), end: vi.fn(), execute: vi.fn(), route: vi.fn(), events: new Set<(event: object) => void>() }))
vi.mock('@/lib/devsession/debugRequest', () => ({ ensureDebugSession: mocks.ensure, waitForService: mocks.wait }))
vi.mock('@/lib/devsession-api', () => ({ CORRELATION_HEADER: 'X-AdOmnia-Request-ID', beginLiveRequest: mocks.begin, endLiveRequest: mocks.end }))
vi.mock('@/lib/executeRequest', () => ({ executeRequest: mocks.execute }))
vi.mock('../../../bindings/github.com/Andrea-Cavallo/adOmnia/remotessh', () => ({ RequestRoute: mocks.route }))
vi.mock('@/lib/code-studio-debug-api', () => ({}))
vi.mock('@/lib/code-studio-api', () => ({ subscribeGoIDEEvents: (listener: (event: object) => void) => { mocks.events.add(listener) } }))
vi.mock('./fakeRunEngine', () => ({}))
vi.mock('@/stores/codeStudio', async () => {
  const { create } = await import('zustand')
  return { useCodeStudioStore: create(() => ({ sessions: [], documents: [] })) }
})

import { useApiCodeLinkStore } from '@/lib/api-code-link/linkStore'
import type { LiveSession } from '@/lib/devsession-api'
import type { ScopedExplainTarget } from '@/lib/code-studio/explainTarget'
import { blankRequest, type RequestItem, type ResponseData } from '@/lib/types'
import { useCodeStudioStore } from '@/stores/codeStudio'
import { openFakeRun, setHttp, useFakeRunStore } from '@/stores/codeStudioFakeRun'
import { useDevContextStore } from '@/stores/devcontext'
import { useDevSessionStore } from '@/stores/devSession'
import { useEnvironmentsStore } from '@/stores/environments'
import { useHostsStore } from '@/stores/hosts'
import { useTabsStore } from '@/stores/tabs'
import { logDiskChanges, useDiskLog } from '@/stores/codeStudioDiskLog'
import { endDebuggerBehind } from '@/stores/codeStudioDebugBehind'
import { useCodeStudioLspStore } from '@/stores/codeStudioLsp'
import { confirmHttpVerification, openDebugger, previewHttpVerification } from './fakeRunHttpVerify'
import { declineVerification, stopVerification, useFakeRunVerifyStore } from './fakeRunVerify'

const BODY = 'func get(w http.ResponseWriter, r *http.Request) {\n}'
const target: ScopedExplainTarget = { name: 'get', scope: 'get#0', kind: 'function', line: 1, column: 6, startLine: 1, endLine: 2, body: BODY }
const trace = { steps: [{ path: 'orders.go', line: 1, function: 'get', note: '', stack: [], variables: [] }], returns: ['200', '{"id":42}'], panic: null, assumptions: [] }
const http = { method: 'POST', path: '/orders/{{id}}?full=1', headers: { Authorization: 'Bearer abc' }, body: '{"n":1}' }
const service = (changes: Partial<LiveSession> = {}): LiveSession => ({ id: 'live', goSessionId: 's', service: 'shop', projectRoot: '/shop', kind: 'debug', resourceId: 'r', title: 'shop', port: 8080, state: 'running', startedAt: '2027-01-02T10:00:00Z', ...changes })
const answer = (changes: Partial<ResponseData> = {}): ResponseData => ({ status: 200, statusText: 'OK', headers: {}, body: '{"id":42}', contentType: 'application/json', ms: 1, size: 9, ...changes })
const route = (method: string, path: string) => ({ id: `${method} ${path}`, kind: 'route', label: path, confidence: 'certain', sources: [], attrs: { method, path, declFile: 'orders.go', declLine: '1', declName: 'get' } })
const document = (changes: object = {}) => ({ document: { id: 'd', sessionId: 's', relativePath: 'orders.go' }, buffer: BODY, savedContent: BODY, dirty: false, modifiedAt: '2027-01-02T09:00:00Z', ...changes })

const state = () => useFakeRunVerifyStore.getState().verifications.s
const tabs = () => useTabsStore.getState().tabs
const setService = (...sessions: LiveSession[]) => useDevSessionStore.setState({ sessions: Object.fromEntries(sessions.map((item) => [item.id, item])), order: sessions.map(({ id }) => id) })
const setDocuments = (...documents: object[]) => useCodeStudioStore.setState({ documents } as never)
const setRoutes = (...entities: object[]) => useDevContextStore.setState({ snapshots: { s: { root: '/shop', entities } } } as never)
const showDone = (request: object = {}, changes: object = {}) => {
  setHttp('s', { ...http, ...request })
  useFakeRunStore.setState(({ runs }) => ({ runs: { s: { ...runs.s, phase: 'done', trace, sources: [{ path: 'orders.go', name: 'get', startLine: 1, code: BODY }], step: 0, error: null, stale: false, ...changes } as never } }))
}
const confirmUrl = () => { const now = state(); return now?.phase === 'confirm-http' ? `${now.plan.base}${now.plan.sent.path}` : null }

/** Fino alla richiesta inviata; restituisce come rispondere. */
async function sent() {
  let respond!: (response: ResponseData) => void
  mocks.execute.mockImplementation(() => new Promise((resolve) => { respond = (response) => resolve({ response }) }))
  await previewHttpVerification('s')
  const finished = confirmHttpVerification('s')
  await vi.waitFor(() => expect(mocks.execute).toHaveBeenCalled())
  return async (response = answer()) => { respond(response); await finished }
}
const signal = (): AbortSignal => mocks.execute.mock.calls[0][2].signal

beforeEach(() => {
  mocks.route.mockResolvedValue('')
  useHostsStore.setState({ profiles: [], activeProfileId: null })
  mocks.ensure.mockImplementation(async (found) => found ?? service())
  mocks.wait.mockImplementation(async (found) => found)
  mocks.begin.mockImplementation(async ({ tabId, sessionId }) => ({ id: 'run-1', sessionId, tabId, correlationId: 'c', state: 'sent', startedAt: '2027-01-02T10:01:00Z', hits: [] }))
  mocks.end.mockImplementation(async (id) => ({ ...useDevSessionStore.getState().runs[id], state: 'completed' }))
  useCodeStudioStore.setState({ sessions: [{ id: 's', project: { realPath: '/shop' } }], documents: [document()] } as never)
  useEnvironmentsStore.setState({ getResolvedVars: () => ({ id: '42' }) })
  useTabsStore.setState({ tabs: [], activeTabId: null })
  useDevSessionStore.setState({ runs: {}, runOrder: [], runByTab: {} })
  useDiskLog.setState({ s: undefined })
  setService(service())
  setRoutes(route('POST', '/orders/{id}'))
  openFakeRun('s', 'd', 'orders.go', 'go', target)
  showDone()
})
afterEach(() => {
  useFakeRunStore.setState({ runs: {} })
  useFakeRunVerifyStore.setState({ verifications: {} })
  vi.clearAllMocks()
})

describe('verify an HTTP handler', () => {
  it('shows the final request first, and starts or sends nothing until it is confirmed', async () => {
    await previewHttpVerification('s')
    expect(confirmUrl()).toBe('http://localhost:8080/orders/42?full=1')
    declineVerification('s')
    await confirmHttpVerification('s')
    expect(mocks.ensure).not.toHaveBeenCalled()
    expect(mocks.execute).not.toHaveBeenCalled()
    expect(tabs()).toEqual([])
  })

  it('sends exactly what was confirmed and compares the answer', async () => {
    const respond = await sent()
    useEnvironmentsStore.setState({ getResolvedVars: () => ({ id: '43' }) })
    const [request, , options] = mocks.execute.mock.calls[0]
    expect(request).toMatchObject({ method: 'POST', url: 'http://localhost:8080/orders/42?full=1', followRedirects: false, bodies: [{ raw: '{"n":1}' }] })
    expect(request.headers.slice(0, 1)).toMatchObject([{ key: 'Authorization', value: 'Bearer abc' }])
    expect(options).toMatchObject({ asWritten: true, record: false })
    await respond()
    expect(state()).toMatchObject({ phase: 'done', verdict: { outcome: 'matches' } })
    expect(tabs()[0]).toMatchObject({ loading: false, response: { status: 200 } })
    expect(mocks.end).toHaveBeenCalledWith('run-1', 200, 1, '')
  })

  it('opens its own tab, linked to the route, and leaves a saved request for the same route alone', async () => {
    const saved: RequestItem = { ...blankRequest('POST', 'Saved'), url: 'http://localhost:8080/orders/1' }
    useTabsStore.getState().openTab(saved, 'collection')
    const before = structuredClone(tabs()[0])
    const respond = await sent()
    await respond(answer({ status: 500 }))
    expect(tabs()).toHaveLength(2)
    expect(tabs()[0]).toEqual(before)
    expect(tabs()[1]).toMatchObject({ request: { url: '{{service:shop}}/orders/{{id}}?full=1', name: 'Fake Run: get' } })
    expect(tabs()[1].collectionId).toBeUndefined()
    expect(useApiCodeLinkStore.getState().link).toMatchObject({ routeId: 'POST /orders/{id}', requestTabId: tabs()[1].id })
    expect(state()).toMatchObject({ verdict: { outcome: 'different' } })
  })

  it('uses its tab again for the same route, until the user edits it', async () => {
    const again = async (path: string) => {
      vi.clearAllMocks()
      showDone({ path })
      const respond = await sent()
      await respond()
      return tabs().map(({ request }) => request.url.replace(/^.*?orders/, ''))
    }
    expect(await again('/orders/1')).toEqual(['/1'])
    const [{ id }] = tabs()
    expect(await again('/orders/2')).toEqual(['/2'])
    expect(tabs()[0]).toMatchObject({ id, response: { status: 200 }, dirty: false })
    useTabsStore.getState().updateRequest(id, { ...tabs()[0].request, name: 'Mine' })
    expect(await again('/orders/3')).toEqual(['/2', '/3'])
    expect(tabs()[0].request.name).toBe('Mine')
    useTabsStore.setState({ tabs: tabs().filter((tab) => tab.id === id) })
    expect(await again('/orders/4')).toEqual(['/2', '/4'])
  })

  it('goes to the local service even when its name points to a remote target', async () => {
    const { prefs } = useDevSessionStore.getState()
    useDevSessionStore.setState({ prefs: { ...prefs, targets: { shop: { kind: 'remote', url: 'https://prod.example' } } } })
    const respond = await sent()
    expect(mocks.execute.mock.calls[0][0].url).toBe('http://localhost:8080/orders/42?full=1')
    expect(tabs()[0].request.url).toMatch(/^http:\/\/localhost:8080/)
    await respond()
    useDevSessionStore.setState({ prefs })
  })

  it('starts the service of this project when none is running, and says that its port is not known yet', async () => {
    setService()
    await previewHttpVerification('s')
    expect(state()).toMatchObject({ phase: 'confirm-http', plan: { base: null } })
    mocks.execute.mockResolvedValue({ response: answer() })
    await confirmHttpVerification('s')
    expect(mocks.ensure).toHaveBeenCalledWith(null, null, expect.any(Function), 's', expect.any(AbortSignal))
    expect(state()?.phase).toBe('refused')
    expect(mocks.execute).not.toHaveBeenCalled()
    // La sessione avviata adesso è nota.
    await previewHttpVerification('s')
    mocks.ensure.mockImplementationOnce(async () => { setService(service({ port: 9000 })); return service({ port: 9000 }) })
    await confirmHttpVerification('s')
    expect(mocks.execute.mock.calls[0][0].url).toBe('http://localhost:9000/orders/42?full=1')
    expect(state()?.phase).toBe('done')
  })

  it('keeps its panel while the debugger starts, and only then', async () => {
    setService()
    await previewHttpVerification('s')
    const asked: boolean[] = []
    mocks.ensure.mockImplementationOnce(async () => { asked.push(endDebuggerBehind('s')); setService(service()); return service() })
    mocks.execute.mockResolvedValue({ response: answer() })
    await confirmHttpVerification('s')
    expect(asked).toEqual([true])
    await previewHttpVerification('s')
    mocks.ensure.mockRejectedValueOnce(new Error('no Delve'))
    await confirmHttpVerification('s')
    expect(endDebuggerBehind('s')).toBe(false)
  })

  it('at a breakpoint the debugger opens, and the verdict brings Fake Run back', async () => {
    const shown = () => useCodeStudioLspStore.getState().toolWindow
    useCodeStudioStore.setState({ activeSessionId: 's', layout: { bottomOpen: true } } as never)
    let respond = await sent()
    openDebugger('s')
    expect(shown()).toBe('debug')
    await respond()
    expect(shown()).toBe('fakerun')
    for (const leave of [() => useCodeStudioLspStore.setState({ toolWindow: 'terminal' }), () => useCodeStudioStore.setState({ activeSessionId: 'z' } as never)]) {
      vi.clearAllMocks()
      useCodeStudioStore.setState({ activeSessionId: 's' } as never)
      respond = await sent()
      openDebugger('s')
      leave()
      const chosen = shown()
      await respond()
      expect(state()?.phase).toBe('done')
      expect(shown()).toBe(chosen)
    }
  })

  it('does not send to an address that is not the confirmed one', async () => {
    await previewHttpVerification('s')
    mocks.wait.mockResolvedValueOnce(service({ port: 9999 }))
    await confirmHttpVerification('s')
    expect(state()).toMatchObject({ phase: 'refused', reason: expect.stringContaining('address of the service changed') })
    expect(mocks.execute).not.toHaveBeenCalled()
  })

  it.each([
    ['unsaved code', () => setDocuments(document(), document({ document: { id: 't', sessionId: 's', relativePath: 'tax.go' }, dirty: true })), 'Save tax.go first'],
    ['a service older than the code', () => setDocuments(document({ modifiedAt: '2027-01-02T12:00:00+01:00' })), 'started before the last change to orders.go'],
    ['a service older than a closed file changed on the disk', () => {
      setService(service({ startedAt: '2025-01-02T10:00:00Z' }))
      setDocuments(document({ modifiedAt: '2025-01-02T09:00:00Z' }))
      logDiskChanges('s', { changes: [{ path: '/shop/tax.go', relativePath: 'tax.go', kind: 2 }], overflow: false, limited: false })
    }, 'started before the last change to tax.go'],
    ['a route that is gone', () => setRoutes(), 'no longer the handler'],
    ['more routes and none chosen', () => { setRoutes(route('GET', '/a'), route('GET', '/b')) }, 'Choose the route'],
    ['a path still to fill in', () => showDone({ path: '/orders/{id}' }), 'Replace {id}'],
    ['a variable with no value', () => showDone({ path: '/orders/{{nope}}' }), '{{nope}}'],
  ])('refuses %s before asking', async (_, arrange, reason) => {
    arrange()
    await previewHttpVerification('s')
    expect(state()).toMatchObject({ phase: 'refused', reason: expect.stringContaining(reason) })
  })

  it('warns when the request does not look like the route, also next to the verdict', async () => {
    showDone({ path: '/carts/1' })
    const respond = await sent()
    await respond()
    expect(state()).toMatchObject({ phase: 'done', verdict: { note: expect.stringContaining('another handler may answer') } })
  })

  it('waits through a breakpoint for the answer of its own request', async () => {
    const respond = await sent()
    const tabId = tabs()[0].id
    const apply = useDevSessionStore.getState().apply
    apply({ type: 'request.updated', sessionId: 'live', payload: { ...useDevSessionStore.getState().runs['run-1'], state: 'paused' } })
    apply({ type: 'request.completed', sessionId: 'live', payload: { id: 'run-2', sessionId: 'live', tabId, startedAt: '2027-01-02T11:00:00Z', state: 'completed', status: 404, hits: [] } })
    expect(state()).toMatchObject({ phase: 'requesting', runId: 'run-1' })
    await respond()
    expect(state()).toMatchObject({ phase: 'done', verdict: { outcome: 'matches' } })
  })

  it('a failed request has a reason and no verdict', async () => {
    const respond = await sent()
    await respond(answer({ status: 0, error: { code: 'TIMEOUT', message: 'request timed out' } }))
    expect(state()).toMatchObject({ phase: 'refused', reason: 'The request failed: request timed out' })
  })

  it.each([
    ['stopped', () => void stopVerification('s'), 'Stopped.'],
    ['cancelled in its tab', () => { window.document.dispatchEvent(new CustomEvent('adomnia:cancel-request', { detail: { tabId: tabs()[0].id } })) }, 'cancelled'],
    ['left without its tab', () => useTabsStore.setState({ tabs: [] }), 'tab was closed'],
    ['left without its service', () => setService(service({ endedAt: '2027-01-02T10:02:00Z' })), 'service stopped'],
    ['overtaken by an edit', () => setDocuments(document({ buffer: `${BODY}\n`, dirty: true })), 'code changed'],
  ])('a request %s is given up, says it was sent, and its late answer is ignored', async (_, act, reason) => {
    const respond = await sent()
    window.document.dispatchEvent(new CustomEvent('adomnia:cancel-request', { detail: { tabId: 'another' } }))
    expect(state()?.phase).toBe('requesting')
    act()
    expect(signal().aborted).toBe(true)
    const given = state()
    expect(given).toMatchObject({ phase: 'refused', reason: expect.stringContaining(reason) })
    expect(given).toMatchObject({ reason: expect.stringContaining('already sent') })
    await respond()
    expect(state()).toBe(given)
    expect(mocks.end).toHaveBeenCalledTimes(1)
  })

  it.each([
    ['the inputs change', () => setHttp('s', http)],
    ['the project is closed', () => useCodeStudioStore.setState({ sessions: [] })],
  ])('when %s the request is dropped with its answer', async (_, act) => {
    const respond = await sent()
    act()
    expect(signal().aborted).toBe(true)
    expect(state()).toBeUndefined()
    await respond()
    expect(state()).toBeUndefined()
  })

  it('another project on screen does not stop the request, and the answer stays with its own', async () => {
    const respond = await sent()
    useCodeStudioStore.setState({ activeSessionId: 'z' } as never)
    await respond()
    expect(useFakeRunVerifyStore.getState().verifications).toMatchObject({ s: { phase: 'done' } })
    expect(useFakeRunVerifyStore.getState().verifications.z).toBeUndefined()
  })

  it('stopped while the service starts, sends nothing when it is ready', async () => {
    let ready!: (value: LiveSession) => void
    mocks.wait.mockReturnValueOnce(new Promise((resolve) => { ready = resolve }))
    await previewHttpVerification('s')
    const finished = confirmHttpVerification('s')
    await vi.waitFor(() => expect(mocks.wait).toHaveBeenCalled())
    await stopVerification('s')
    ready(service())
    await finished
    expect(state()).toMatchObject({ phase: 'refused', reason: 'Stopped. Nothing was compared.' })
    expect(mocks.begin).not.toHaveBeenCalled()
    expect(tabs()).toEqual([])
  })

  describe('goes only to this computer', () => {
    const mapHost = (host: string, ip: string, enabled = true) => useHostsStore.setState({ profiles: [{ id: 'p', name: 'p', entries: [{ id: 'e', host, ip, enabled }] }], activeProfileId: 'p' } as never)

    it.each([
      ['requests go through an SSH server', () => mocks.route.mockResolvedValue('server-1'), 'SSH server'],
      ['the hosts map moves localhost', () => mapHost(' LOCALHOST ', '10.0.0.9'), '10.0.0.9'],
      ['the hosts map moves this port', () => mapHost('localhost:8080', '10.0.0.9'), '10.0.0.9'],
      ['the route of the requests is unknown', () => mocks.route.mockRejectedValue(new Error('no answer')), 'No answer'],
    ])('refuses when %s', async (_, arrange, reason) => {
      arrange()
      await previewHttpVerification('s')
      expect(state()).toMatchObject({ phase: 'refused', reason: expect.stringContaining(reason) })
    })

    it('accepts a hosts entry that stays here, is off, or is for another port', async () => {
      for (const arrange of [() => mapHost('localhost', '127.0.0.1'), () => mapHost('localhost', '10.0.0.9', false), () => mapHost('localhost:9', '10.0.0.9')]) {
        arrange()
        await previewHttpVerification('s')
        expect(state()?.phase).toBe('confirm-http')
        declineVerification('s')
      }
    })

    it.each([
      ['SSH server', () => mocks.route.mockResolvedValue('server-1')],
      ['10.0.0.9', () => mapHost('localhost', '10.0.0.9')],
    ])('checks again just before it sends: %s', async (reason, arrange) => {
      await previewHttpVerification('s')
      arrange()
      await confirmHttpVerification('s')
      expect(mocks.execute).not.toHaveBeenCalled()
      expect(state()).toMatchObject({ phase: 'refused', reason: expect.stringContaining(reason) })
      expect(state()).not.toMatchObject({ reason: expect.stringContaining('already sent') })
      expect(mocks.end).toHaveBeenCalledOnce()
    })

    it('does nothing when the panel was left while it was checking', async () => {
      let answerRoute!: (id: string) => void
      mocks.route.mockReturnValue(new Promise((resolve) => { answerRoute = resolve }))
      const preview = previewHttpVerification('s')
      expect(state()?.phase).toBe('previewing')
      declineVerification('s')
      answerRoute('')
      await preview
      expect(state()).toBeUndefined()
    })
  })

  describe('variables', () => {
    const vars = (values: Record<string, string>) => useEnvironmentsStore.setState({ getResolvedVars: () => values })
    const used = { path: '/orders/{{id}}', headers: { 'X-{{team}}': '{{token}}' }, body: '{"name":"{{name}}","n":{{n}}}' }

    it('are resolved once: what is shown is what is sent, and the verdict says what the simulation saw', async () => {
      vars({ id: '42', team: 'A', token: 't0k', name: 'a "b"', n: '3' })
      showDone(used)
      const respond = await sent()
      const shown = { path: '/orders/42', headers: { 'X-A': 't0k' }, body: '{"name":"a \\"b\\"","n":3}' }
      const [request, sendVars] = mocks.execute.mock.calls[0]
      expect(request).toMatchObject({ url: 'http://localhost:8080/orders/42', headers: expect.arrayContaining([expect.objectContaining({ key: 'X-A', value: 't0k' })]), bodies: [{ raw: shown.body }] })
      expect(Object.keys(sendVars).filter((name) => !name.startsWith('service:'))).toEqual([])
      expect(tabs()[0].request).toMatchObject({ headers: [{ key: 'X-{{team}}', value: '{{token}}' }], bodies: [{ raw: used.body }] })
      await respond()
      expect(state()).toMatchObject({ phase: 'done', verdict: { outcome: 'matches', note: expect.stringContaining('The simulation saw the names of the variables, not their values.') } })
    })

    it('shows the resolved values, and the name of one in the Vault', async () => {
      vars({ id: '42', team: 'A', token: 'vault:abc', name: 'x', n: '3' })
      showDone(used)
      await previewHttpVerification('s')
      expect(state()).toMatchObject({ phase: 'confirm-http', plan: { sent: { path: '/orders/42', headers: { 'X-A': '{{token}}' }, body: '{"name":"x","n":3}' }, secrets: { token: 'vault:abc' } } })
    })

    it.each([['a header', { headers: { 'X-A': '{{nope}}' } }], ['the body', { body: '{{nope}}' }]])('refuses an unknown one in %s', async (_, request) => {
      showDone(request)
      await previewHttpVerification('s')
      expect(state()).toMatchObject({ phase: 'refused', reason: expect.stringContaining('{{nope}}') })
    })
  })

  it('with an unsaved edit inside the handler asks to save it, and does not take the handler for another one', async () => {
    const edited = BODY.replace('{\n', '{ // new\n')
    setDocuments(document({ buffer: edited, dirty: true }))
    openFakeRun('s', 'd', 'orders.go', 'go', { ...target, body: edited })
    showDone()
    await previewHttpVerification('s')
    expect(state()).toMatchObject({ phase: 'refused', reason: 'Save orders.go first: the service runs the saved code.' })
  })

  it('does not name another handler when the function has no route any more', async () => {
    setRoutes({ ...route('POST', '/orders/{id}'), attrs: { ...route('POST', '/orders/{id}').attrs, declFile: 'moved.go' } })
    await previewHttpVerification('s')
    expect(state()).toMatchObject({ phase: 'refused', reason: expect.stringContaining('no longer the handler') })
  })

  describe('another handler of the project', () => {
    const other = { ...route('POST', '/orders/export'), attrs: { method: 'POST', path: '/orders/export', declFile: 'export.go', declLine: '9', declName: 'exportOrders' } }

    it('that serves the path is named, and nothing is sent', async () => {
      setRoutes(route('POST', '/orders/{id}'), other)
      showDone({ path: '/orders/export' })
      await previewHttpVerification('s')
      expect(state()).toMatchObject({ phase: 'refused', reason: expect.stringContaining('exportOrders') })
      showDone({ path: '/orders/42' })
      await previewHttpVerification('s')
      expect(state()?.phase).toBe('confirm-http')
    })

    it('is refused also when this function does not serve the path at all', async () => {
      setRoutes(route('GET', '/orders/{id}'), other)
      showDone({ path: '/orders/export' })
      await previewHttpVerification('s')
      expect(state()).toMatchObject({ phase: 'refused', reason: expect.stringContaining('exportOrders') })
    })

    const at = (method: string, path: string, declFile: string) => ({ ...other, id: `${method} ${path} ${declFile}`, attrs: { ...other.attrs, method, path, declFile } })
    const main = (dir: string) => ({ id: dir, kind: 'service', label: dir, sources: [], attrs: { dir } })
    it.each([
      ['ANY against an exact method', [{ ...route('ANY', '/orders/{id}') }, at('POST', '/orders/{key}', 'export.go')]],
      ['another service', [main('a'), main('b'), { ...route('POST', '/orders/{id}'), sources: [{ file: 'a/main.go', line: 1 }] }, at('POST', '/orders/export', 'b/export.go')]],
      ['a service that is not known', [main('a'), main('b'), route('POST', '/orders/{id}'), at('POST', '/orders/export', 'export.go')]],
    ])('is only a warning when it is not certain: %s', async (_, entities) => {
      setRoutes(...entities)
      showDone({ path: '/orders/export' })
      await previewHttpVerification('s')
      expect(state()).toMatchObject({ phase: 'confirm-http', plan: { warnings: expect.arrayContaining([expect.stringContaining('exportOrders')]) } })
    })

    it('is refused in the same service, and a less precise one is not even named', async () => {
      setRoutes(main('cmd/api'), route('POST', '/orders/{id}'), at('ANY', '/orders/export', 'internal/export.go'), at('POST', '/orders/*', 'all.go'))
      showDone({ path: '/orders/export' })
      await previewHttpVerification('s')
      expect(state()).toMatchObject({ phase: 'refused', reason: expect.stringContaining('ANY /orders/export') })
      setRoutes(route('POST', '/orders/{id}'), at('POST', '/{rest...}', 'all.go'))
      await previewHttpVerification('s')
      expect(state()).toMatchObject({ plan: { warnings: [] } })
    })

    it('with the same route gives a warning: adOmnia cannot tell which one answers', async () => {
      setRoutes(route('POST', '/orders/{id}'), { ...other, attrs: { ...other.attrs, path: '/orders/{key}' } })
      await previewHttpVerification('s')
      expect(state()).toMatchObject({ phase: 'confirm-http', plan: { warnings: [expect.stringContaining('exportOrders')] } })
    })
  })

  describe('more services of the project', () => {
    const owned = (file: string) => { const item = route('POST', '/orders/{id}'); return { ...item, sources: [{ adapter: 'x', file, line: 3 }] } }
    const api = service({ id: 'api', title: 'cmd/api', port: 8081 })
    const worker = service({ id: 'worker', title: 'cmd/worker', port: 8082, startedAt: '2027-01-02T11:00:00Z' })

    it('uses the one that owns the route', async () => {
      setService(api, worker)
      setRoutes(owned('cmd/api/main.go'))
      await previewHttpVerification('s')
      expect(state()).toMatchObject({ phase: 'confirm-http', plan: { base: 'http://localhost:8081', service: { id: 'api' }, warnings: [] } })
    })

    it('waits for the port of the owner instead of using another one that listens', async () => {
      const silent = { ...api, port: undefined }
      setService(silent, worker)
      setRoutes(owned('cmd/api/main.go'))
      await previewHttpVerification('s')
      expect(state()).toMatchObject({ phase: 'confirm-http', plan: { base: null, service: { id: 'api' }, warnings: [] } })
      mocks.execute.mockResolvedValue({ response: answer() })
      mocks.wait.mockImplementationOnce(async () => { setService(api, worker); return api })
      await confirmHttpVerification('s')
      expect(mocks.execute.mock.calls[0][0].url).toMatch(/^http:\/\/localhost:8081\//)
    })

    it('does not use the only one running when the route is in another', async () => {
      setService(worker)
      setRoutes(owned('cmd/api/main.go'))
      await previewHttpVerification('s')
      expect(state()).toMatchObject({ phase: 'refused', reason: expect.stringMatching(/cmd\/worker.*cmd\/api/) })
      setService()
      await previewHttpVerification('s')
      mocks.ensure.mockResolvedValueOnce(worker)
      await confirmHttpVerification('s')
      expect(state()).toMatchObject({ phase: 'refused', reason: expect.stringMatching(/cmd\/worker.*cmd\/api/) })
      expect(mocks.execute).not.toHaveBeenCalled()
    })

    it('with a route in shared code says it cannot tell, unless the project has one program', async () => {
      const main = { id: 'go:cmd/api', kind: 'service', label: 'api', sources: [], attrs: { dir: 'cmd/api' } }
      setService(api)
      setRoutes(owned('internal/http/routes.go'))
      await previewHttpVerification('s')
      expect(state()).toMatchObject({ plan: { service: { id: 'api' }, warnings: [expect.stringContaining('cannot tell')] } })
      declineVerification('s')
      setRoutes(owned('internal/http/routes.go'), main)
      await previewHttpVerification('s')
      expect(state()).toMatchObject({ plan: { warnings: [] } })
    })

    it('does not take the name of a debug session for a folder', async () => {
      for (const title of ['shop', 'src/server.js', 'Debug OrderApp']) {
        setService(service({ title }))
        setRoutes(owned('cmd/api/main.go'))
        await previewHttpVerification('s')
        expect(state()).toMatchObject({ phase: 'confirm-http', plan: { warnings: [] } })
        declineVerification('s')
      }
    })

    describe('with a root program and a worker', () => {
      const main = (dir: string) => ({ id: `go:${dir}`, kind: 'service', label: dir, sources: [], attrs: { dir } })
      const programs = [main('.'), main('cmd/worker')]
      const root = service({ title: 'main' })
      const inWorker = owned('cmd/worker/main.go')
      const inRoot = owned('main.go')
      const preview = async (running: LiveSession | null, ...entities: object[]) => {
        setService(...(running ? [running] : []))
        setRoutes(...entities)
        await previewHttpVerification('s')
      }

      it.each([
        ['the root program', root, inWorker, /root program.*cmd\/worker/],
        ['the root program, not under the debugger', service({ kind: 'run', title: 'go run .' }), inWorker, /root program.*cmd\/worker/],
        ['the worker', worker, inRoot, /cmd\/worker.*root program/],
      ])('refuses %s for a route of the other, running or just started', async (_, running, entity, reason) => {
        await preview(running, entity, ...programs)
        expect(state()).toMatchObject({ phase: 'refused', reason: expect.stringMatching(reason) })
        await preview(null, entity, ...programs)
        expect(state()?.phase).toBe('confirm-http')
        mocks.ensure.mockResolvedValueOnce(running)
        await confirmHttpVerification('s')
        expect(state()).toMatchObject({ phase: 'refused', reason: expect.stringMatching(reason) })
        expect(mocks.execute).not.toHaveBeenCalled()
      })

      it.each([[root, inRoot], [worker, inWorker]])('uses the owner without a warning', async (running, entity) => {
        await preview(running, entity, ...programs)
        expect(state()).toMatchObject({ phase: 'confirm-http', plan: { service: { id: running.id }, warnings: [] } })
      })

      it.each(['remote host:4000', 'attach 42', 'Debug App'])('"%s" does not say which program it is: that is confirmed first, also after a start', async (title) => {
        const unknown = service({ title })
        await preview(null, inWorker, ...programs)
        mocks.ensure.mockImplementationOnce(async () => { setService(unknown); return unknown })
        await confirmHttpVerification('s')
        expect(mocks.execute).not.toHaveBeenCalled()
        expect(state()).toMatchObject({ phase: 'refused', reason: expect.stringContaining('cannot tell') })
        await previewHttpVerification('s')
        expect(state()).toMatchObject({ phase: 'confirm-http', plan: { warnings: [expect.stringContaining('cannot tell')] } })
        mocks.execute.mockResolvedValue({ response: answer() })
        await confirmHttpVerification('s')
        expect(state()?.phase).toBe('done')
      })

      it('with one program there is nothing to ask', async () => {
        await preview(service({ title: 'attach 42' }), inWorker, main('cmd/worker'))
        expect(state()).toMatchObject({ phase: 'confirm-http', plan: { warnings: [] } })
        declineVerification('s')
        await preview(root, owned('internal/x.go'), main('.'))
        expect(state()).toMatchObject({ phase: 'confirm-http', plan: { warnings: [] } })
      })

      it('a run in the folder of its program is the same service under the debugger', async () => {
        const run = service({ id: 'worker', kind: 'run', title: 'go run .', workingDirectory: '/shop/cmd/worker' })
        await preview(run, inWorker, ...programs)
        mocks.ensure.mockImplementationOnce(async () => { setService(worker); return worker })
        mocks.execute.mockResolvedValue({ response: answer() })
        await confirmHttpVerification('s')
        expect(state()?.phase).toBe('done')
      })
    })

    it('recognises a module folder that the debugger does not name, and ignores the debug of a test', async () => {
      setService(api, service({ id: 'test', title: 'TestOrders', port: undefined, startedAt: '2027-01-02T12:00:00Z' }))
      setRoutes(owned('backend/cmd/api/main.go'))
      await previewHttpVerification('s')
      expect(state()).toMatchObject({ plan: { service: { id: 'api' }, warnings: [] } })
    })

    it('reads the folder of a plain run too', async () => {
      setService(service({ id: 'api', kind: 'run', title: 'go run -race ./cmd/api', projectRoot: 'C:\\shop', workingDirectory: 'C:\\shop\\backend', port: 8081 }), { ...worker, title: 'backend/cmd/worker' })
      setRoutes(owned('backend/cmd/api/main.go'))
      await previewHttpVerification('s')
      expect(state()).toMatchObject({ plan: { service: { id: 'api' }, base: null } })
    })

    it('says so when it cannot tell', async () => {
      setService(api, worker)
      setRoutes(owned('internal/http/routes.go'))
      await previewHttpVerification('s')
      expect(state()).toMatchObject({ plan: { service: { id: 'worker' }, warnings: [expect.stringContaining('Several services')] } })
    })

    it('does not send to a service that is not the confirmed one', async () => {
      setService(api)
      await previewHttpVerification('s')
      setService(worker)
      await confirmHttpVerification('s')
      expect(state()).toMatchObject({ phase: 'refused', reason: expect.stringContaining('Verify again') })
      expect(mocks.ensure).not.toHaveBeenCalled()
      setService(service({ id: 'api', kind: 'run', title: 'go run ./cmd/api' }))
      await previewHttpVerification('s')
      mocks.ensure.mockResolvedValueOnce(worker)
      await confirmHttpVerification('s')
      expect(state()).toMatchObject({ phase: 'refused', reason: expect.stringContaining('cmd/worker') })
      expect(mocks.execute).not.toHaveBeenCalled()
    })
  })

  it('gives the restart question a signal: accepted after Stop, nothing starts', async () => {
    let asked!: () => void
    mocks.ensure.mockImplementationOnce(() => new Promise((_, reject) => { asked = () => reject(new Error('Debug cancelled.')) }))
    await previewHttpVerification('s')
    const finished = confirmHttpVerification('s')
    await vi.waitFor(() => expect(mocks.ensure).toHaveBeenCalled())
    await stopVerification('s')
    expect(mocks.ensure.mock.calls[0][4].aborted).toBe(true)
    asked()
    await finished
    expect(state()).toMatchObject({ phase: 'refused', reason: 'Stopped. Nothing was compared.' })
  })
})
