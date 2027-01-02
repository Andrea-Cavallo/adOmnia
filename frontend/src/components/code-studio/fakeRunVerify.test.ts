import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

const mocks = vi.hoisted(() => ({ preview: vi.fn(), run: vi.fn(), stop: vi.fn(), events: new Set<(event: object) => void>() }))
vi.mock('@/lib/code-studio-debug-api', () => ({ previewGoIDEVerification: mocks.preview, runGoIDEVerification: mocks.run, stopGoIDEVerification: mocks.stop }))
vi.mock('@/lib/code-studio-api', () => ({ subscribeGoIDEEvents: (listener: (event: object) => void) => { mocks.events.add(listener) } }))
vi.mock('./fakeRunEngine', () => ({ prepareFakeRun: vi.fn(), simulateFakeRun: vi.fn() }))
vi.mock('@/stores/codeStudio', async () => {
  const { create } = await import('zustand')
  return { useCodeStudioStore: create(() => ({ sessions: [], documents: [] })) }
})

import type { GoIDEVerifyResult } from '@/lib/code-studio-debug-api'
import { queueBufferSync } from '@/lib/code-studio/codeStudioBufferSync'
import type { ScopedExplainTarget } from '@/lib/code-studio/explainTarget'
import type { FakeRunTrace } from '@/lib/code-studio/fakeRunTypes'
import { useCodeStudioStore, type GoIDEEditorDocument } from '@/stores/codeStudio'
import { openFakeRun, setInputs, useFakeRunStore, type FakeRunState } from '@/stores/codeStudioFakeRun'
import { confirmVerification, declineVerification, goCodeChanged, previewVerification, stopVerification, useFakeRunVerifyStore, verifyRequest } from './fakeRunVerify'

const BODY = 'func (c *Cart) Add(receiver string, n int) (int, error) {\n\treturn n, nil\n}'
const target: ScopedExplainTarget = { name: 'Add', scope: 'Add#0', kind: 'method', line: 3, column: 16, startLine: 3, endLine: 5, body: BODY }
const trace: FakeRunTrace = { steps: [{ path: 'cart.go', line: 3, function: 'Add', note: '', stack: [], variables: [] }], returns: ['2', 'nil'], panic: null, assumptions: [] }
const inputs = [{ name: 'receiver', type: '*Cart', value: '&Cart{}' }, { name: 'receiver', type: 'string', value: '"a"' }, { name: 'n', type: 'int', value: '2' }]
const PREVIEW = { source: 'package shop // test', blocked: '', hasTestMain: false }
const result = (changes: Partial<GoIDEVerifyResult> = {}): GoIDEVerifyResult => ({ outcome: 'matches', values: [], panic: '', error: '', errorPath: '', errorLine: 0, output: '', durationMs: 1, ...changes })
const doc = (path: string, changes: { buffer?: string; savedContent?: string; external?: boolean; sessionId?: string } = {}) => {
  const { buffer = 'x', savedContent = buffer, external = false, sessionId = 's' } = changes
  return { document: { id: path, sessionId, relativePath: path, external }, buffer, savedContent, dirty: buffer !== savedContent } as unknown as GoIDEEditorDocument
}
const text = `package shop\n\n${BODY}\n`
const cart = (changes = {}) => doc('cart.go', { buffer: text, ...changes })
const unsavedTax = (buffer = 'new') => doc('tax.go', { buffer, savedContent: 'old' })
const setDocuments = (...documents: GoIDEEditorDocument[]) => useCodeStudioStore.setState({ documents })
const state = () => useFakeRunVerifyStore.getState().verifications.s
const done = () => useFakeRunStore.getState().runs.s as Extract<FakeRunState, { phase: 'done' }>
const showDone = (changes: object = {}) => useFakeRunStore.setState(({ runs }) => ({ runs: { s: { ...runs.s, inputs, phase: 'done', trace, sources: [{ path: 'cart.go', name: 'Add', startLine: 3, code: BODY }], step: 0, error: null, stale: false, ...changes } as never } }))

/** Fino al processo in corso; restituisce come farlo finire. */
async function running() {
  let resolve!: (value: GoIDEVerifyResult) => void
  let reject!: (error: Error) => void
  mocks.run.mockReturnValue(new Promise<GoIDEVerifyResult>((yes, no) => { resolve = yes; reject = no }))
  await previewVerification('s')
  const finished = confirmVerification('s')
  return async (value: GoIDEVerifyResult | Error) => { if (value instanceof Error) reject(value); else resolve(value); await finished }
}

beforeEach(() => {
  mocks.preview.mockResolvedValue(PREVIEW)
  mocks.stop.mockResolvedValue(undefined)
  useCodeStudioStore.setState({ sessions: [{ id: 's', project: { realPath: '/shop' } }], documents: [cart()], error: null } as never)
  openFakeRun('s', 'cart.go', 'cart.go', 'go', target)
  showDone()
})
afterEach(() => {
  useCodeStudioStore.setState({ sessions: [], documents: [] })
  useFakeRunVerifyStore.setState({ verifications: {} })
  vi.resetAllMocks()
})

describe('verifyRequest', () => {
  it('splits the receiver from the arguments and sends only the unsaved Go files of the project', () => {
    const moved = `package shop\n\n// new\n${BODY}\n`
    setDocuments(cart({ buffer: moved, savedContent: text }), unsavedTax(), doc('clean.go'),
      doc('notes.md', { buffer: 'new', savedContent: 'old' }), doc('/go/src/fmt.go', { buffer: 'new', savedContent: 'old', external: true }), doc('other.go', { buffer: 'new', savedContent: 'old', sessionId: 'z' }))
    expect(verifyRequest(done(), useCodeStudioStore.getState().documents)).toEqual({
      relativePath: 'cart.go', line: 4, buffers: { 'cart.go': moved, 'tax.go': 'new' },
      receiver: '&Cart{}', arguments: ['"a"', '2'], expected: ['2', 'nil'], expectedPanic: false,
    })
  })

  it('a parameter called receiver is an argument, and a panic has no expected values', () => {
    showDone({ target: { ...target, kind: 'function' }, trace: { ...trace, panic: 'nil map' } })
    expect(verifyRequest(done(), [])).toMatchObject({ receiver: '', arguments: ['&Cart{}', '"a"', '2'], expected: [], expectedPanic: true })
  })

  it('has no request when the file of the function is closed', async () => {
    setDocuments()
    await previewVerification('s')
    expect(mocks.preview).not.toHaveBeenCalled()
    expect(state()).toMatchObject({ phase: 'refused', reason: expect.stringContaining('Open the file') })
  })
})

describe('verification', () => {
  it('runs nothing until it is confirmed, and nothing when it is refused', async () => {
    await previewVerification('s')
    expect(state()).toMatchObject({ phase: 'confirm', preview: PREVIEW })
    declineVerification('s')
    await confirmVerification('s')
    expect(state()).toBeUndefined()
    expect(mocks.run).not.toHaveBeenCalled()
  })

  it('runs exactly the request and the source that were shown', async () => {
    setDocuments(cart(), unsavedTax())
    mocks.run.mockResolvedValue(result())
    await previewVerification('s')
    await confirmVerification('s')
    const [session, request] = mocks.preview.mock.calls[0]
    expect(mocks.run.mock.calls).toEqual([[session, request, PREVIEW.source]])
    expect(mocks.run.mock.calls[0][1]).toBe(request)
    expect(request.buffers).toEqual({ 'tax.go': 'new' })
    expect(state()).toMatchObject({ phase: 'done', verdict: { outcome: 'matches' } })
  })

  it('reads what is still being typed before it builds the request', async () => {
    setDocuments(cart(), doc('tax.go', { buffer: 'old' }))
    queueBufferSync('tax.go', () => setDocuments(cart(), unsavedTax('typed')), 60_000)
    await previewVerification('s')
    expect(mocks.preview.mock.calls[0][1].buffers).toEqual({ 'tax.go': 'typed' })
  })

  it('keeps the reason of a blocked function, and lets a failed call be tried again', async () => {
    mocks.preview.mockResolvedValueOnce({ source: '', blocked: 'parameter "n" has no value', hasTestMain: false })
    await previewVerification('s')
    expect(state()).toMatchObject({ phase: 'blocked', reason: 'parameter "n" has no value' })
    await previewVerification('s')
    expect(mocks.preview).toHaveBeenCalledTimes(1)
    setInputs('s', inputs.map((item) => ({ ...item })))
    expect(state()).toBeUndefined()

    showDone()
    mocks.preview.mockRejectedValueOnce(new Error('adOmnia is closing'))
    await previewVerification('s')
    expect(state()).toMatchObject({ phase: 'refused', reason: 'adOmnia is closing' })
    await previewVerification('s')
    mocks.run.mockRejectedValue(new Error('review it again'))
    await confirmVerification('s')
    expect(state()).toMatchObject({ phase: 'refused', reason: 'review it again' })
  })

  it('does not start from a simulation of older code', async () => {
    showDone({ stale: true })
    await previewVerification('s')
    expect(mocks.preview).not.toHaveBeenCalled()
  })

  it('after Stop waits for the process and does not use its answer', async () => {
    const finish = await running()
    await stopVerification('s')
    expect(mocks.stop).toHaveBeenCalledWith('s')
    expect(state()?.phase).toBe('stopping')
    await previewVerification('s')
    expect(mocks.preview).toHaveBeenCalledTimes(1)
    await finish(result())
    expect(state()).toMatchObject({ phase: 'refused', reason: 'Stopped. Nothing was compared.' })
  })

  it('says when a process survives the stop, and can stop again when the stop fails', async () => {
    const finish = await running()
    mocks.stop.mockRejectedValueOnce(new Error('no answer'))
    await stopVerification('s')
    expect(state()).toMatchObject({ phase: 'stopping', problem: 'No answer' })
    await stopVerification('s')
    expect(state()).toMatchObject({ phase: 'stopping', problem: null })
    await finish(result({ outcome: 'not-comparable', error: 'stopped before the function returned; some of its processes may still be running: 42' }))
    expect(state()).toMatchObject({ phase: 'refused', reason: expect.stringContaining('may still be running: 42') })
  })

  it('code changed while it runs: stops, and the late answer is not a verdict', async () => {
    const finish = await running()
    setDocuments(cart(), unsavedTax())
    expect(mocks.stop).toHaveBeenCalledTimes(1)
    await finish(result())
    expect(state()).toMatchObject({ phase: 'refused', reason: expect.stringContaining('code changed') })
  })

  it('inputs changed or project closed while it runs: nothing is left', async () => {
    let finish = await running()
    setInputs('s', [])
    expect(mocks.stop).toHaveBeenCalledTimes(1)
    await finish(result())
    expect(state()).toBeUndefined()

    showDone()
    finish = await running()
    useCodeStudioStore.setState({ sessions: [] })
    expect(state()).toBeUndefined()
    await finish(result())
    expect(state()).toBeUndefined()
  })

  const NOT_REMOVED = new Error('could not remove the temporary folder /tmp/adomnia-1: busy')
  it('after Stop says that the temporary folder is still there', async () => {
    const finish = await running()
    await stopVerification('s')
    await finish(NOT_REMOVED)
    expect(state()).toMatchObject({ phase: 'refused', reason: 'Could not remove the temporary folder /tmp/adomnia-1: busy' })
    expect(useCodeStudioStore.getState().error).toBeNull()
  })

  it.each([
    ['the inputs change', () => setInputs('s', [])],
    ['the project closes', () => useCodeStudioStore.setState({ sessions: [] })],
  ])('what is left behind is told also when %s', async (_name, change) => {
    for (const [answer, told] of [[NOT_REMOVED, 'Could not remove the temporary folder'], [result({ error: 'stopped before the function returned; some of its processes may still be running: 42' }), 'may still be running: 42']] as const) {
      useCodeStudioStore.setState({ sessions: [{ id: 's', project: { realPath: '/shop' } }], error: null } as never)
      openFakeRun('s', 'cart.go', 'cart.go', 'go', target)
      showDone()
      // oxlint-disable-next-line eslint/no-await-in-loop -- one run after the other
      const finish = await running()
      change()
      // oxlint-disable-next-line eslint/no-await-in-loop -- one run after the other
      await finish(answer)
      expect(state()).toBeUndefined()
      expect(useCodeStudioStore.getState().error).toContain(told)
    }
  })

  it('does not look at a file outside the project', async () => {
    showDone({ relativePath: '/go/src/strings/strings.go' })
    await previewVerification('s')
    expect(mocks.preview).not.toHaveBeenCalled()
  })

  it('a test that is ready after the panel was hidden is not shown', async () => {
    useCodeStudioStore.setState({ layout: { bottomOpen: true } } as never)
    let resolve!: (value: typeof PREVIEW) => void
    mocks.preview.mockReturnValueOnce(new Promise((yes) => { resolve = yes }))
    const asked = previewVerification('s')
    useCodeStudioStore.setState({ layout: { bottomOpen: false } } as never)
    resolve(PREVIEW)
    await asked
    expect(state()).toBeUndefined()
  })

  it.each([
    ['a closed Go file', { changes: [{ relativePath: 'tax.go' }], overflow: false }, false],
    ['a folder', { changes: [{ relativePath: 'tax', kind: 3 }], overflow: false }, false],
    ['too many files', { changes: [], overflow: true }, false],
    ['an open file, which the editor reloads', { changes: [{ relativePath: 'cart.go' }], overflow: false }, true],
    ['another kind of file', { changes: [{ relativePath: 'notes.md' }], overflow: false }, true],
  ])('a change on disk of %s', async (_name, payload, kept) => {
    mocks.run.mockResolvedValue(result())
    await previewVerification('s')
    await confirmVerification('s')
    const emit = (sessionId: string) => mocks.events.forEach((listener) => listener({ type: 'files.changed', sessionId, payload }))
    emit('other')
    expect(state()?.phase).toBe('done')
    emit('s')
    expect(state()?.phase).toBe(kept ? 'done' : undefined)
  })

  it('code changed while it prepares or asks: the shown test is no longer valid', async () => {
    let resolve!: (value: typeof PREVIEW) => void
    mocks.preview.mockReturnValueOnce(new Promise((yes) => { resolve = yes }))
    const asked = previewVerification('s')
    setDocuments(cart(), unsavedTax())
    resolve(PREVIEW)
    await asked
    expect(state()?.phase).toBe('refused')
    await previewVerification('s')
    expect(state()?.phase).toBe('confirm')
    setDocuments(cart(), unsavedTax('newer'))
    await confirmVerification('s')
    expect(mocks.run).not.toHaveBeenCalled()
    expect(state()?.phase).toBe('refused')
  })

  it.each([
    ['the inputs', () => setInputs('s', [])],
    ['the simulation', () => showDone({ trace: { ...trace } })],
    ['the code', () => setDocuments(cart({ buffer: `${text}// more\n` }))],
  ])('a verdict disappears when it is about other values: %s', async (_name, change) => {
    mocks.run.mockResolvedValue(result())
    await previewVerification('s')
    await confirmVerification('s')
    showDone({ step: 0 })
    expect(state()?.phase).toBe('done')
    change()
    expect(state()).toBeUndefined()
  })
})

it('goCodeChanged: saving, opening and closing keep the code, editing and discarding change it', () => {
  const clean = doc('tax.go', { buffer: 'old' })
  expect(goCodeChanged('s', [unsavedTax()], [doc('tax.go', { buffer: 'new' })])).toBe(false)
  expect(goCodeChanged('s', [], [clean])).toBe(false)
  expect(goCodeChanged('s', [clean], [])).toBe(false)
  expect(goCodeChanged('s', [], [doc('notes.md', { buffer: 'new', savedContent: 'old' })])).toBe(false)
  expect(goCodeChanged('s', [clean], [unsavedTax()])).toBe(true)
  expect(goCodeChanged('s', [unsavedTax()], [])).toBe(true)
})
