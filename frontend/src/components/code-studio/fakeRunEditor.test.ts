// @vitest-environment happy-dom
import { beforeEach, describe, expect, it, vi } from 'vitest'

const mocks = vi.hoisted(() => ({ symbols: vi.fn(), openDocument: vi.fn(), toolWindow: vi.fn() }))
// Il runtime Wails interroga il suo server già all'import: qui non c'è.
vi.hoisted(() => { vi.stubGlobal('fetch', () => new Promise(() => {})) })
vi.mock('@/lib/code-studio-lsp-api', () => ({ requestDocumentSymbols: mocks.symbols }))
vi.mock('./codeStudioLspSync', () => ({ flushCodeStudioDocument: async () => 1 }))
vi.mock('@/stores/codeStudioLsp', () => ({ useCodeStudioLspStore: { getState: () => ({ showToolWindow: mocks.toolWindow }) } }))
vi.mock('./useExplainTarget', async () => {
  const { explainTargetAt } = await import('@/lib/code-studio/explainTarget')
  return { scopedTargetAt: (symbols: never[], _line: number, _column: number, buffer: string, language: string) => {
    const found = explainTargetAt(symbols, buffer.split('\n'), language)
    return found && { ...found, scope: `${found.name}#0` }
  } }
})
vi.mock('./codeStudioLanguageFeatures', async () => {
  const { useCodeStudioStore } = await import('@/stores/codeStudio')
  const { editorModelUri } = await import('./codeStudioModelUri')
  return { documentForModel: (model: { uri: { toString: () => string } }) => useCodeStudioStore.getState().documents.find((item) => editorModelUri(item.document) === model.uri.toString()) ?? null }
})
vi.mock('@/stores/codeStudio', async () => {
  const { create } = await import('zustand')
  return { useCodeStudioStore: create(() => ({ sessions: [], documents: [] })) }
})

import type { FakeRunTrace } from '@/lib/code-studio/fakeRunTypes'
import { useCodeStudioStore } from '@/stores/codeStudio'
import { useFakeRunStore } from '@/stores/codeStudioFakeRun'
import { registerCodeStudioEditor } from './codeStudioEditorRegistry'
import { editorModelUri } from './codeStudioModelUri'
import { NEEDS_TRUST } from './fakeRunTrust'
import { NO_FUNCTION, clearFakeRunLookup, highlightFakeRunStep, openFakeRunAtCaret, openFakeRunStepFile, showFakeRun, useFakeRunLookup } from './fakeRunEditor'

const ADD = 'func Add() {\n\treturn\n}'
const document = (path: string, buffer = ADD) => ({ document: { id: path, sessionId: 's', uri: `file:///shop/${path}`, relativePath: path, language: 'go' }, buffer })
const setFiles = (...documents: ReturnType<typeof document>[]) => useCodeStudioStore.setState({ documents } as never)
const step = (path: string, line: number) => ({ path, line, function: 'Add', note: '', stack: [], variables: [] })
const trace: FakeRunTrace = { steps: [step('add.go', 2), step('b.go', 2)], returns: [], panic: null, assumptions: [] }
const setRun = (at = 0) => useFakeRunStore.setState({ runs: { s: { sessionId: 's', documentId: 'add.go', relativePath: 'add.go', phase: 'done', trace, step: at, sources: ['add.go', 'b.go'].map((path) => ({ path, name: 'Add', startLine: 1, code: ADD })) } as never } })

function fakeEditor(path: string) {
  let shown = path
  let marks: { range: { startLineNumber: number } }[] = []
  const listeners = new Set<() => void>()
  const reveal = vi.fn()
  const focus = vi.fn()
  const editor = {
    getModel: () => ({ uri: { toString: () => editorModelUri(document(shown).document) } }),
    getPosition: () => ({ lineNumber: 2, column: 1 }),
    createDecorationsCollection: () => ({ set: (next: typeof marks) => { marks = next }, clear: () => { marks = [] } }),
    onDidChangeModel: (listener: () => void) => { listeners.add(listener); return { dispose: () => listeners.delete(listener) } },
    revealLineInCenterIfOutsideViewport: reveal, focus,
  }
  return { editor: editor as never, reveal, focus, listeners, lines: () => marks.map(({ range }) => range.startLineNumber), show: (next: string) => { shown = next; listeners.forEach((listener) => listener()) } }
}

beforeEach(() => {
  vi.resetAllMocks()
  vi.stubGlobal('requestAnimationFrame', (run: () => void) => { run(); return 1 })
  useCodeStudioStore.setState({ sessions: [{ id: 's', project: { realPath: '/shop', authorization: 'tooling-permitted' } }], activeSessionId: 's', activeDocumentBySession: { s: 'add.go' }, previewDocumentBySession: {}, openDocument: mocks.openDocument } as never)
  setFiles(document('add.go'), document('b.go'))
  useFakeRunLookup.setState({ lookups: {}, focus: null })
  setRun()
})

describe('highlightFakeRunStep', () => {
  it('marks the line in every editor that shows the file, follows edits above and clears everything', () => {
    const first = fakeEditor('add.go')
    const second = fakeEditor('other.go')
    const leave = [registerCodeStudioEditor(first.editor), registerCodeStudioEditor(second.editor)]
    const clear = highlightFakeRunStep('s', trace, 0, true)
    expect([first.lines(), second.lines()]).toEqual([[2], []])
    expect(first.reveal).toHaveBeenCalledWith(2)
    setFiles(document('add.go', `\n\n${ADD}`))
    expect(first.lines()).toEqual([4])
    expect(first.reveal).toHaveBeenCalledTimes(1)
    second.show('add.go')
    expect(second.lines()).toEqual([4])
    // Il codice del passo è cambiato: nessuna riga, non una sbagliata.
    setFiles(document('add.go', ADD.replace('return', 'panic(1)')))
    expect(first.lines()).toEqual([])
    setFiles(document('add.go'))
    clear()
    expect([first.lines(), second.lines(), first.listeners.size]).toEqual([[], [], 0])
    setFiles(document('add.go'))
    expect(first.lines()).toEqual([])
    expect(first.focus).not.toHaveBeenCalled()
    leave.forEach((unregister) => unregister())
  })

  it('marks an editor opened later, and does not scroll when nobody is stepping', () => {
    const clear = highlightFakeRunStep('s', trace, 0, false)
    const late = fakeEditor('add.go')
    const leave = registerCodeStudioEditor(late.editor)
    expect(late.lines()).toEqual([2])
    expect(late.reveal).not.toHaveBeenCalled()
    clear()
    leave()
  })
})

describe('openFakeRunStepFile', () => {
  it('opens the file as a preview, without closing the one of the function', async () => {
    await openFakeRunStepFile('s', trace)
    expect(mocks.openDocument).not.toHaveBeenCalled()
    useCodeStudioStore.setState({ previewDocumentBySession: { s: 'add.go' } })
    setRun(1)
    await openFakeRunStepFile('s', trace)
    expect(mocks.openDocument).toHaveBeenCalledExactlyOnceWith('b.go', { preview: true })
    expect(useCodeStudioStore.getState().previewDocumentBySession.s).toBeNull()
  })

  it('shows the last step asked when a file opens late', async () => {
    setRun(1)
    mocks.openDocument.mockImplementationOnce(async () => { setRun(0); useCodeStudioStore.setState({ activeDocumentBySession: { s: 'b.go' } }) })
    await openFakeRunStepFile('s', trace)
    expect(mocks.openDocument.mock.calls.map(([path]) => path)).toEqual(['b.go', 'add.go'])
  })

  it('never switches files in another project', async () => {
    useCodeStudioStore.setState({ activeSessionId: 'other' })
    setRun(1)
    await openFakeRunStepFile('s', trace)
    expect(mocks.openDocument).not.toHaveBeenCalled()
  })
})

describe('openFakeRunAtCaret', () => {
  it('in a project that is not trusted asks for that, and does not wait for a server that cannot start', async () => {
    useCodeStudioStore.setState({ sessions: [{ id: 's', project: { realPath: '/shop', authorization: 'restricted' } }] } as never)
    await openFakeRunAtCaret('s')
    expect(useFakeRunLookup.getState().lookups.s).toEqual({ searching: false, problem: NEEDS_TRUST })
    expect(mocks.toolWindow).toHaveBeenCalledWith('fakerun')
    expect(mocks.symbols).not.toHaveBeenCalled()
  })

  const range = { startLine: 1, startColumn: 1, endLine: 3, endColumn: 2 }
  const symbols = [{ name: 'Add', kind: 12, range, selectionRange: { startLine: 1, startColumn: 6, endLine: 1, endColumn: 9 } }]
  const problem = () => useFakeRunLookup.getState().lookups.s
  const withEditor = async (work: () => Promise<void>) => {
    const leave = registerCodeStudioEditor(fakeEditor('add.go').editor)
    await work()
    leave()
  }

  it('opens the panel on the function around the caret', () => withEditor(async () => {
    useFakeRunStore.setState({ runs: {} })
    mocks.symbols.mockResolvedValue({ symbols })
    await openFakeRunAtCaret('s')
    expect(mocks.toolWindow).toHaveBeenCalledWith('fakerun')
    expect(useFakeRunStore.getState().runs.s).toMatchObject({ phase: 'ready', target: { name: 'Add' } })
    expect(problem()).toBeUndefined()
  }))

  it('says why there is no function, and keeps the run it had', () => withEditor(async () => {
    const before = useFakeRunStore.getState().runs.s
    mocks.symbols.mockResolvedValue({ symbols: [] })
    await openFakeRunAtCaret('s')
    expect(problem()).toEqual({ searching: false, problem: NO_FUNCTION })
    mocks.symbols.mockRejectedValue(new Error('no server'))
    await openFakeRunAtCaret('s')
    expect(problem()).toMatchObject({ problem: expect.stringContaining('language server') })
    expect(useFakeRunStore.getState().runs.s).toBe(before)
  }))

  it('showFakeRun opens the known function, takes the focus and the old problem away', () => {
    useFakeRunLookup.setState({ lookups: { s: { searching: false, problem: NO_FUNCTION } } })
    showFakeRun(document('add.go') as never, { name: 'Add', scope: 'Add#0', kind: 'function', line: 1, column: 6, startLine: 1, endLine: 3, body: ADD })
    expect(useFakeRunStore.getState().runs.s).toMatchObject({ relativePath: 'add.go', target: { name: 'Add' } })
    expect(mocks.toolWindow).toHaveBeenCalledWith('fakerun')
    expect(useFakeRunLookup.getState()).toMatchObject({ lookups: { s: undefined }, focus: 's' })
  })

  it('a cleared lookup never replaces the function shown', () => withEditor(async () => {
    const before = useFakeRunStore.getState().runs.s
    mocks.symbols.mockImplementation(async () => { clearFakeRunLookup('s'); return { symbols } })
    await openFakeRunAtCaret('s')
    expect(useFakeRunStore.getState().runs.s).toBe(before)
    expect(problem()).toBeUndefined()
  }))

  it('without an editor asks to choose a function', async () => {
    await openFakeRunAtCaret('s')
    expect(problem()).toEqual({ searching: false, problem: NO_FUNCTION })
  })

  it('does not use symbols older than the text', () => withEditor(async () => {
    mocks.symbols.mockImplementation(async () => { setFiles(document('add.go', `${ADD}\n`)); return { symbols } })
    await openFakeRunAtCaret('s')
    expect(problem()).toMatchObject({ problem: expect.stringContaining('changed') })
  }))
})
