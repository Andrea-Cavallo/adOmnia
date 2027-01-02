// @vitest-environment happy-dom
import { beforeEach, describe, expect, it, vi } from 'vitest'

const mocks = vi.hoisted(() => ({ complete: vi.fn(), excluded: vi.fn(), prepare: vi.fn(), expand: vi.fn(), preview: vi.fn(), symbols: vi.fn(), configure: vi.fn(), ai: { provider: 'openai', model: 'm', baseURL: '' } }))
vi.mock('../../bindings/github.com/Andrea-Cavallo/adOmnia/aiengine', () => ({ Complete: mocks.complete }))
vi.mock('@/lib/aiEngine', () => ({ ensureAIConfigured: mocks.configure }))
vi.mock('@/lib/code-studio-api', () => ({ listGoIDEAIExcludedPaths: mocks.excluded, getGoIDEAIPolicy: async () => 'allowed', isLocalAIProvider: () => false }))
vi.mock('@/lib/code-studio-lsp-api', () => ({ requestPrepareHierarchy: mocks.prepare, requestExpandHierarchy: mocks.expand, requestHierarchyPreview: mocks.preview, requestUsedDefinitions: async () => [], requestDocumentSymbols: mocks.symbols }))
vi.mock('@/components/code-studio/codeStudioLspSync', () => ({ flushCodeStudioDocument: async () => 1 }))
vi.mock('@/stores/settings', () => ({ useSettingsStore: { getState: () => ({ settings: { ai: mocks.ai } }) } }))
vi.mock('./codeStudio', async () => {
  const { create } = await import('zustand')
  return { useCodeStudioStore: create(() => ({ sessions: [], documents: [] })) }
})

import type { ScopedExplainTarget } from '@/lib/code-studio/explainTarget'
import { useCodeStudioStore } from './codeStudio'
import { logDiskChanges } from './codeStudioDiskLog'
import { cancel, fakeRunStepLine, fakeRunTargetLocation, goToStep, openFakeRun, prepareInputs, reset, run, setDescription, setHttp, setInputs, useFakeRunStore } from './codeStudioFakeRun'

const BODY = 'func Add(a, b int) int {\n\treturn a + b\n}'
const target: ScopedExplainTarget = { name: 'Add', scope: 'Add#0', kind: 'function', line: 1, column: 6, startLine: 1, endLine: 3, body: BODY }
const state = (id = 's') => useFakeRunStore.getState().runs[id]
const setFiles = (files: Record<string, string>) => useCodeStudioStore.setState({
  documents: Object.entries(files).map(([relativePath, buffer]) => ({ document: { id: relativePath, sessionId: 's', relativePath }, buffer, savedContent: buffer })),
} as never)
const setSessions = (...ids: string[]) => useCodeStudioStore.setState({ sessions: ids.map((id) => ({ id, project: { realPath: '/shop' } })) } as never)
const open = (next = target, sessionId = 's') => openFakeRun(sessionId, 'add.go', 'add.go', 'go', next)
const trace = (line = 2, extra = {}) => JSON.stringify({ steps: [1, line].map((at) => ({ path: 'add.go', line: at, function: 'Add', note: 'Adds', stack: [], variables: [] })), returns: ['3'], panic: null, assumptions: [], ...extra })
const values = () => state().inputs.map(({ value }) => value)
const sent = (call = 0) => String(mocks.complete.mock.calls[call][1])
/** La prossima risposta dell'AI arriva quando lo decide il test. */
function pendingAnswer(): (answer: string) => void {
  let answer: (text: string) => void = () => {}
  mocks.complete.mockReturnValueOnce(new Promise((resolve) => { answer = resolve }))
  return (text) => answer(text)
}
const sending = () => vi.waitFor(() => expect(mocks.complete).toHaveBeenCalled())

beforeEach(() => {
  vi.resetAllMocks()
  mocks.ai = { provider: 'openai', model: 'm', baseURL: '' }
  mocks.excluded.mockResolvedValue([])
  mocks.prepare.mockResolvedValue([])
  mocks.complete.mockResolvedValue(trace())
  useFakeRunStore.setState({ runs: {} })
  setSessions('s')
  setFiles({ 'add.go': BODY })
  open()
})

describe('opening', () => {
  it('starts from the fields of the signature, without any request', () => {
    expect(state()).toMatchObject({ phase: 'inputs', functionKey: '/shop\u0000add.go\u0000Add#0', inputs: [{ name: 'a', type: 'int', value: '' }, { name: 'b', type: 'int', value: '' }] })
    expect(mocks.complete).not.toHaveBeenCalled()
  })

  it('is ready when the function has no inputs, and has one free field when the signature is not readable', () => {
    open({ ...target, scope: 'Now#0', body: 'func Now() {}' })
    expect(state()).toMatchObject({ phase: 'ready', inputs: [] })
    open({ ...target, scope: 'X#0', body: 'odd' })
    expect(state()).toMatchObject({ phase: 'inputs', inputs: [{ name: 'input', type: '', value: '' }] })
  })

  it('keeps what was typed for each function until the project closes', () => {
    const other = { ...target, name: 'Sub', scope: 'Sub#0', body: 'func Sub(a int) int {\n\treturn -a\n}' }
    setDescription('s', 'three and four')
    setInputs('s', [{ name: 'a', type: 'int', value: '3' }, { name: 'b', type: 'int', value: '4' }])
    open(other)
    expect(state()).toMatchObject({ description: '', inputs: [{ name: 'a', value: '' }] })
    open({ ...target, body: BODY.replace('b int', 'b int, c int') })
    expect(state()).toMatchObject({ phase: 'inputs', description: 'three and four', inputs: [{ value: '3' }, { value: '4' }, { value: '' }] })
    open(other)
    setSessions()
    setSessions('s')
    open()
    expect(state()).toMatchObject({ description: '', inputs: [{ value: '' }, { value: '' }] })
  })

  it('does nothing over SSH or without the project', () => {
    setSessions('s', 'ssh~host~1')
    open(target, 'ssh~host~1')
    open(target, 'gone')
    expect(Object.keys(useFakeRunStore.getState().runs)).toEqual(['s'])
  })

  it('keeps everything for the same function, and the valid values when it was edited', async () => {
    setDescription('s', 'one and two')
    setInputs('s', [{ name: 'a', type: 'int', value: '1' }, { name: 'b', type: 'int', value: '2' }])
    await run('s')
    const done = state()
    open()
    expect(state()).toBe(done)
    open({ ...target, body: 'func Add(a int, b string) int {\n}' })
    expect(state()).toMatchObject({ phase: 'inputs', description: 'one and two', trace: null })
    expect(values()).toEqual(['1', ''])
  })
})

describe('preparing', () => {
  it('proposes the inputs, with secrets hidden on the way out and restored here', async () => {
    setDescription('s', 'password: hunter2222')
    mocks.complete.mockImplementation(async (_system: string, user: string) => JSON.stringify({ inputs: [{ name: 'a', type: 'x', value: '1' }, { name: 'b', type: 'x', value: /ADOMNIA_REDACTED_\d+/.exec(user)?.[0] }] }))
    await prepareInputs('s')
    expect(sent()).not.toContain('hunter2222')
    expect(state()).toMatchObject({ phase: 'ready', inputs: [{ name: 'a', type: 'int', value: '1' }, { name: 'b', type: 'int', value: 'hunter2222' }] })
    // b non ha un nome da segreto: il valore va nascosto perché è già stato riconosciuto.
    mocks.complete.mockResolvedValue(trace())
    await run('s')
    expect(state().phase).toBe('done')
    expect(sent(1)).not.toContain('hunter2222')
  })

  it('proposes a request for an HTTP handler', async () => {
    setHttp('s', { method: 'GET', path: '/', headers: {}, body: '' }, false)
    expect(state().phase).toBe('inputs')
    mocks.complete.mockResolvedValue('{"method":"post","path":"/add","headers":{},"body":"{}"}')
    await prepareInputs('s')
    expect(state()).toMatchObject({ phase: 'ready', http: { method: 'POST', path: '/add' } })
    mocks.complete.mockResolvedValue(trace(2, { returns: ['200', '{}'] }))
    await run('s')
    expect(state()).toMatchObject({ phase: 'done', trace: { returns: ['200', '{}'] } })
    setHttp('s', null)
    expect(state()).toMatchObject({ phase: 'inputs', http: null, trace: null })
  })

  it('shows an unreadable answer as an error to retry', async () => {
    mocks.complete.mockResolvedValueOnce('Sure!')
    await prepareInputs('s')
    expect(state()).toMatchObject({ phase: 'error', failed: 'prepare', error: 'The AI answer was not readable. Try again.' })
    reset('s')
    expect(state()).toMatchObject({ phase: 'inputs', error: null })
  })
})

describe('running', () => {
  it('shows the trace and moves between its steps', async () => {
    await run('s')
    expect(state()).toMatchObject({ phase: 'done', step: 0, stale: false, trace: { returns: ['3'] } })
    goToStep('s', 1)
    expect(state().step).toBe(1)
    goToStep('s', 9)
    expect(state().step).toBe(1)
    goToStep('s', -1)
    expect(state().step).toBe(0)
  })

  it('hides a secret input and the secrets in the code, and restores them in the trace', async () => {
    const body = 'func Add(password string) {\n\ttoken := "abcd1234"\n}'
    setFiles({ 'add.go': body })
    open({ ...target, scope: 'P#0', body })
    setInputs('s', [{ name: 'password', type: 'string', value: '"hunter2222"' }])
    mocks.complete.mockImplementation(async (_system: string, user: string) => trace(2, { returns: [/"ADOMNIA_REDACTED_\d+(?=\\")/.exec(user.slice(user.indexOf('Inputs:')).replace(/\\"/, '"'))?.[0] + '"'] }))
    await run('s')
    expect(sent()).not.toMatch(/hunter2222|abcd1234/)
    expect(state().trace?.returns).toEqual(['"hunter2222"'])
  })

  it('sends nothing when the file is excluded or the AI settings change', async () => {
    mocks.excluded.mockResolvedValueOnce(['add.go'])
    await run('s')
    expect(state()).toMatchObject({ phase: 'error', failed: 'run', error: 'Not sent: add.go is excluded from AI by .adomnia/aiignore.' })
    mocks.configure.mockImplementation(async () => { mocks.ai = { ...mocks.ai, model: 'other' } })
    await run('s')
    expect(state().error).toContain('AI settings changed')
    expect(mocks.complete).not.toHaveBeenCalled()
  })

  it('opens the steps of a library file at its real path', async () => {
    setFiles({ '/home/me/lib/add.go': BODY })
    openFakeRun('s', 'd', '/home/me/lib/add.go', 'go', target)
    await run('s')
    expect(sent()).not.toContain('/home/me')
    expect(state().trace?.steps[0].path).toBe('/home/me/lib/add.go')
  })

  it('simulates the text in the editor: moved, or edited', async () => {
    setFiles({ 'add.go': `// new\n${BODY}` })
    mocks.complete.mockResolvedValue(trace(3, {}).replace('"line":1', '"line":2'))
    await run('s')
    expect(sent()).toContain('3| \treturn a + b')
    expect(state()).toMatchObject({ phase: 'done', target: { line: 2 } })
    const edited = BODY.replace('a + b', 'a - b')
    setFiles({ 'add.go': edited })
    mocks.symbols.mockResolvedValue({ symbols: [{ name: 'Add', kind: 12, range: { startLine: 1, startColumn: 1, endLine: 3, endColumn: 2 }, selectionRange: { startLine: 1, startColumn: 6, endLine: 1, endColumn: 9 } }] })
    mocks.complete.mockResolvedValue(trace())
    await run('s')
    expect(sent(1)).toContain('return a - b')
    expect(state()).toMatchObject({ phase: 'done', stale: false, target: { body: edited } })
    setFiles({ 'add.go': edited.replace('b int', 'b int, c int') })
    await run('s')
    expect(mocks.complete).toHaveBeenCalledTimes(2)
    expect(state()).toMatchObject({ phase: 'error', failed: 'run', error: 'The parameters changed. Check the inputs, then run again.' })
    expect(state().inputs).toHaveLength(3)
  })

  it('asks to open the function again when it is gone, or its file closed', async () => {
    setFiles({ 'add.go': 'package x' })
    mocks.symbols.mockResolvedValue({ symbols: [] })
    await run('s')
    expect(state().error).toContain('The function changed')
    setFiles({})
    await run('s')
    expect(state().error).toContain('Open the file')
    expect(mocks.complete).not.toHaveBeenCalled()
  })

  it('drops the result when the inputs change, not when the description does', async () => {
    await run('s')
    setDescription('s', 'x')
    expect(state().phase).toBe('done')
    setInputs('s', state().inputs)
    expect(state()).toMatchObject({ phase: 'ready', trace: null })
  })
})

describe('late answers', () => {
  it('allows one request at a time and no edits meanwhile', async () => {
    const answer = pendingAnswer()
    const running = run('s')
    await sending()
    await prepareInputs('s')
    setInputs('s', [])
    setDescription('s', 'late')
    expect(mocks.complete).toHaveBeenCalledTimes(1)
    expect(state()).toMatchObject({ phase: 'running', description: '' })
    expect(state().inputs).toHaveLength(2)
    answer(trace())
    await running
    expect(state().phase).toBe('done')
  })
  it.each([
    ['cancel', () => cancel('s'), 'inputs'],
    ['reset', () => reset('s'), 'inputs'],
    ['another function', () => open({ ...target, scope: 'Other#0' }), 'inputs'],
    ['a closed session', () => setSessions(), undefined],
  ])('ignores the answer after %s', async (_case, act, phase) => {
    const answer = pendingAnswer()
    const running = run('s')
    await sending()
    act()
    answer(trace())
    await running
    expect(state()?.phase).toBe(phase)
  })
  it('ignores the old answer after a new run', async () => {
    const [first, second] = [pendingAnswer(), pendingAnswer()]
    const old = run('s')
    await sending()
    cancel('s')
    const current = run('s')
    await vi.waitFor(() => expect(mocks.complete).toHaveBeenCalledTimes(2))
    first(trace(2, { returns: ['old'] }))
    await old
    expect(state().phase).toBe('running')
    second(trace(2, { returns: ['new'] }))
    await current
    expect(state().trace?.returns).toEqual(['new'])
  })
  it('sends nothing when cancelled before the request leaves', async () => {
    mocks.configure.mockImplementation(async () => cancel('s'))
    await run('s')
    expect(mocks.complete).not.toHaveBeenCalled()
    expect(state()).toMatchObject({ phase: 'inputs', error: null })
  })
  it('keeps each session apart', async () => {
    setSessions('s', 't')
    open(target, 't')
    await run('s')
    expect(state('t').phase).toBe('inputs')
  })
})

describe('edited code', () => {
  const CALLED = 'func sum() {\n}'
  beforeEach(async () => {
    const item = (name: string, path: string, line: number) => ({ name, token: name, location: { path: `/shop/${path}`, external: false, range: { startLine: line, startColumn: 6 } } })
    mocks.prepare.mockResolvedValue([item('Add', 'add.go', 1)])
    mocks.expand.mockImplementation(async (_id: string, _direction: string, token: string) => (token === 'Add' ? [item('sum', 'sum.go', 1)] : []))
    mocks.preview.mockResolvedValue({ found: true, code: CALLED, startLine: 1, truncated: false })
    setFiles({ 'add.go': BODY, 'sum.go': CALLED })
    await run('s')
  })
  it.each(['add.go', 'sum.go'])('marks the result when %s changes, and clears it on undo', (path) => {
    const files: Record<string, string> = { 'add.go': BODY, 'sum.go': CALLED }
    setFiles({ ...files, [path]: files[path].replace('{\n', '{\n\tx()\n') })
    expect(state()).toMatchObject({ phase: 'done', stale: true })
    setFiles({ 'add.go': BODY, 'sum.go': CALLED })
    expect(state().stale).toBe(false)
  })
  it('stays marked when the edited file is closed', () => {
    setFiles({ 'add.go': BODY, 'sum.go': 'func sum() { x() }' })
    setFiles({ 'add.go': BODY })
    expect(state().stale).toBe(true)
  })
  it('marks an answer about code edited while it was coming', async () => {
    const answer = pendingAnswer()
    mocks.complete.mockClear()
    const running = run('s')
    await sending()
    setFiles({ 'add.go': BODY.replace('+', '-'), 'sum.go': CALLED })
    answer(trace())
    await running
    expect(state()).toMatchObject({ phase: 'done', stale: true })
  })
  it('follows lines moved by edits elsewhere', () => {
    setFiles({ 'add.go': `// a\n// b\n${BODY}`, 'sum.go': CALLED })
    expect(state().stale).toBe(false)
    expect(fakeRunTargetLocation(state())).toEqual({ relativePath: 'add.go', line: 3 })
    expect(fakeRunStepLine(state(), 'add.go', 2)).toBe(4)
    expect(fakeRunStepLine(state(), 'sum.go', 2)).toBe(2)
    expect(fakeRunStepLine(state(), 'other.go', 2)).toBeNull()
    setFiles({ 'add.go': 'package x' })
    expect(fakeRunTargetLocation(state())).toBeNull()
  })

  const disk = (path: string, kind: 1 | 2 | 3 = 2, sessionId = 's') => logDiskChanges(sessionId, { changes: [{ path: `/shop/${path}`, relativePath: path, kind }], overflow: false, limited: false })

  it('marks the result when a closed file it read changes on the disk', async () => {
    setFiles({ 'add.go': BODY })
    disk('other.go')
    disk('sum.go', 2, 'z')
    disk('add.go')
    expect(state().stale).toBe(false)
    disk('sum.go')
    expect(state()).toMatchObject({ stale: true, changed: [false, true] })
    // Aperto, conta il suo testo: è quello letto.
    setFiles({ 'add.go': BODY, 'sum.go': CALLED })
    expect(state().stale).toBe(false)
    setFiles({ 'add.go': BODY })
    expect(state().stale).toBe(false)
    logDiskChanges('s', { changes: [], overflow: true, limited: false })
    expect(state().stale).toBe(true)
  })

  it('marks an answer about a closed file that changed on the disk while it was coming', async () => {
    setFiles({ 'add.go': BODY })
    const answer = pendingAnswer()
    mocks.complete.mockClear()
    vi.useFakeTimers({ toFake: ['Date'] })
    try {
      const running = run('s')
      await sending()
      vi.setSystemTime(Date.now() + 1000)
      disk('sum.go')
      answer(trace())
      await running
      expect(state()).toMatchObject({ phase: 'done', stale: true })
      vi.setSystemTime(Date.now() + 1000)
      await run('s')
      expect(state().stale).toBe(false)
    } finally { vi.useRealTimers() }
  })
})
