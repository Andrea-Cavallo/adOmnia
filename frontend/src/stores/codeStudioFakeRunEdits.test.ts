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

import { queueBufferSync } from '@/lib/code-studio/codeStudioBufferSync'
import type { ScopedExplainTarget } from '@/lib/code-studio/explainTarget'
import { useCodeStudioStore } from './codeStudio'
import { openFakeRun, prepareInputs, run, setDescription, setHttp, setInputs, useFakeRunStore } from './codeStudioFakeRun'

const BODY = 'func Add(a, b int) int {\n\treturn a + b\n}'
const target: ScopedExplainTarget = { name: 'Add', scope: 'Add#0', kind: 'function', line: 1, column: 6, startLine: 1, endLine: 3, body: BODY }
const state = () => useFakeRunStore.getState().runs.s
const setFiles = (files: Record<string, string>) => useCodeStudioStore.setState({
  documents: Object.entries(files).map(([relativePath, buffer]) => ({ document: { id: relativePath, sessionId: 's', relativePath }, buffer, savedContent: buffer })),
} as never)
const open = (next = target, documentId = 'add.go') => openFakeRun('s', documentId, 'add.go', 'go', next)
const trace = (line = 2, extra = {}) => JSON.stringify({ steps: [1, line].map((at) => ({ path: 'add.go', line: at, function: 'Add', note: 'Adds', stack: [], variables: [] })), returns: ['3'], panic: null, assumptions: [], ...extra })
const sent = (call = 0) => String(mocks.complete.mock.calls[call][1])
beforeEach(() => {
  vi.resetAllMocks()
  mocks.ai = { provider: 'openai', model: 'm', baseURL: '' }
  mocks.excluded.mockResolvedValue([])
  mocks.prepare.mockResolvedValue([])
  mocks.complete.mockResolvedValue(trace())
  useFakeRunStore.setState({ runs: {} })
  useCodeStudioStore.setState({ sessions: [{ id: 's', project: { realPath: '/shop' } }] } as never)
  setFiles({ 'add.go': BODY })
  open()
})

/** Il language server trova Add alla riga 1 del testo modificato. */
const serverFindsAdd = () => mocks.symbols.mockResolvedValue({ symbols: [{ name: 'Add', kind: 12, range: { startLine: 1, startColumn: 1, endLine: 3, endColumn: 2 }, selectionRange: { startLine: 1, startColumn: 6, endLine: 1, endColumn: 9 } }] })
const CALLED = 'func sum() {\n}'

/** Una simulazione finita che ha letto anche sum.go. */
async function runWithCall(): Promise<void> {
  const item = (name: string, path: string) => ({ name, token: name, location: { path: `/shop/${path}`, external: false, range: { startLine: 1, startColumn: 6 } } })
  mocks.prepare.mockResolvedValue([item('Add', 'add.go')])
  mocks.expand.mockImplementation(async (_id: string, _direction: string, token: string) => (token === 'Add' ? [item('sum', 'sum.go')] : []))
  mocks.preview.mockResolvedValue({ found: true, code: CALLED, startLine: 1, truncated: false })
  setFiles({ 'add.go': BODY, 'sum.go': CALLED })
  await run('s')
}

describe('secrets across requests', () => {
  it('does not spread a word the redactor took by mistake', async () => {
    const body = 'func Add(\n\tpassword: string\n) {\n\tvar x string\n}'
    setFiles({ 'add.go': body })
    openFakeRun('s', 'add.go', 'add.go', 'typescript', { ...target, scope: 'T#0', body })
    mocks.complete.mockImplementation(async (_system: string, user: string) => JSON.stringify({ inputs: [{ name: 'password', type: 'string', value: /ADOMNIA_REDACTED_\d+/.exec(user)?.[0] }] }))
    await prepareInputs('s')
    expect(state().phase).toBe('ready')
    mocks.complete.mockResolvedValue(trace())
    await run('s')
    expect(sent(1)).toContain('var x string')
  })

  it('remembers only the secrets that came back to the user', async () => {
    setDescription('s', 'password: hunter2222')
    mocks.complete.mockImplementation(async (_system: string, user: string) => JSON.stringify({ inputs: [{ name: 'a', type: 'int', value: '1' }, { name: 'b', type: 'int', value: '2' }], note: /ADOMNIA_REDACTED_\d+/.exec(user)?.[0] }))
    await prepareInputs('s')
    expect(state()).toMatchObject({ phase: 'ready', secrets: [] })
  })

  it('says in the assumptions that values were hidden, only when they were', async () => {
    await run('s')
    expect(state().trace?.assumptions).toEqual(['Not read: the functions it calls, because the language server did not list them'])
    setInputs('s', [{ name: 'a', type: 'int', value: 'f("x", password: "hunter2222")' }, { name: 'b', type: 'int', value: '2' }])
    await run('s')
    expect(state().trace?.assumptions).toContain('Some values were hidden from the AI')
  })

  it('restores the type the AI proposed when the signature is not readable', async () => {
    const body = 'func odd'
    setFiles({ 'add.go': body })
    open({ ...target, scope: 'O#0', body })
    setDescription('s', 'password: hunter2222')
    mocks.complete.mockImplementation(async (_system: string, user: string) => JSON.stringify({ inputs: [{ name: 'a', type: /ADOMNIA_REDACTED_\d+/.exec(user)?.[0], value: '1' }] }))
    await prepareInputs('s')
    expect(state().inputs[0].type).toBe('hunter2222')
    mocks.complete.mockResolvedValue(trace())
    await run('s')
    expect(mocks.complete).toHaveBeenCalledTimes(2)
    expect(sent(1)).not.toContain('hunter2222')
  })
})

describe('preparedFrom', () => {
  const http = { method: 'GET', path: '/', headers: {}, body: '' }
  const inputs = JSON.stringify({ inputs: [{ name: 'a', type: 'int', value: '1' }, { name: 'b', type: 'int', value: '2' }] })
  const prepare = async () => {
    setDescription('s', 'one and two')
    mocks.complete.mockResolvedValueOnce(inputs)
    await prepareInputs('s')
  }

  it('is the description the AI used, and stays through edits, runs and failures', async () => {
    expect(state().preparedFrom).toBeNull()
    await prepare()
    expect(state()).toMatchObject({ phase: 'ready', preparedFrom: 'one and two' })
    setDescription('s', 'three')
    setInputs('s', state().inputs)
    await run('s')
    expect(state()).toMatchObject({ phase: 'done', description: 'three', preparedFrom: 'one and two' })
    mocks.complete.mockResolvedValueOnce('Sure!')
    await prepareInputs('s')
    expect(state()).toMatchObject({ phase: 'error', preparedFrom: 'one and two' })
  })

  it('is forgotten when the function was edited', async () => {
    await prepare()
    open()
    expect(state().preparedFrom).toBe('one and two')
    open({ ...target, body: BODY.replace('+', '-') })
    expect(state()).toMatchObject({ description: 'one and two', preparedFrom: null })
  })

  it('is forgotten between parameters and a request, not when a request is edited', async () => {
    await prepare()
    setHttp('s', http)
    expect(state().preparedFrom).toBeNull()
    mocks.complete.mockResolvedValueOnce('{"method":"GET","path":"/x"}')
    await prepareInputs('s')
    setHttp('s', { ...http, path: '/y' })
    expect(state().preparedFrom).toBe('one and two')
    setHttp('s', null)
    expect(state().preparedFrom).toBeNull()
  })

  it('makes Run the next action after a saved request, Prepare after an empty one', () => {
    setHttp('s', http)
    expect(state().phase).toBe('ready')
    setHttp('s', null)
    setHttp('s', http, false)
    expect(state().phase).toBe('inputs')
  })
})

describe('edits', () => {
  it('is no longer stale after an undo while the other file is closed', async () => {
    await runWithCall()
    setFiles({ 'add.go': BODY.replace('+', '-') })
    expect(state()).toMatchObject({ phase: 'done', stale: true })
    setFiles({ 'add.go': BODY })
    expect(state().stale).toBe(false)
  })

  it('still remembers the change of a file closed after the edit', async () => {
    await runWithCall()
    setFiles({ 'add.go': BODY, 'sum.go': 'func sum() { x() }' })
    setFiles({ 'add.go': BODY.replace('+', '-') })
    setFiles({ 'add.go': BODY })
    expect(state().stale).toBe(true)
  })

  it.each(['prepare', 'run'])('realigns the inputs when the parameters change in HTTP mode: %s', async (action) => {
    setInputs('s', [{ name: 'a', type: 'int', value: '1' }, { name: 'b', type: 'int', value: '2' }])
    setHttp('s', { method: 'GET', path: '/', headers: {}, body: '' })
    setFiles({ 'add.go': BODY.replace('b int', 'c int') })
    serverFindsAdd()
    mocks.complete.mockResolvedValue(action === 'run' ? trace(2, { returns: ['200', ''] }) : '{"method":"GET","path":"/x"}')
    await (action === 'run' ? run('s') : prepareInputs('s'))
    expect(state()).toMatchObject({ phase: action === 'run' ? 'done' : 'ready', http: { method: 'GET' } })
    expect(state().inputs.map(({ name, value }) => `${name}=${value}`)).toEqual(['a=1', 'c='])
  })

  it('simulates typing that has not reached the store yet', async () => {
    const edited = BODY.replace('a + b', 'a * b')
    serverFindsAdd()
    queueBufferSync('add.go', () => setFiles({ 'add.go': edited }))
    await run('s')
    expect(sent()).toContain('return a * b')
  })

  it('marks an answer as old when the last typing comes with it', async () => {
    mocks.complete.mockImplementation(async () => { queueBufferSync('add.go', () => setFiles({ 'add.go': BODY.replace('+', '*') }), 60_000); return trace() })
    await run('s')
    expect(state()).toMatchObject({ phase: 'done', stale: true })
  })

  it('follows a file closed and opened again', async () => {
    await run('s')
    open(target, 'reopened')
    expect(state()).toMatchObject({ phase: 'done', documentId: 'reopened' })
  })
})
