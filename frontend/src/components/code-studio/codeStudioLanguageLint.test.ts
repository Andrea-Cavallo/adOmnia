import { beforeEach, describe, expect, it, vi } from 'vitest'

const api = vi.hoisted(() => ({
  lint: vi.fn(), commands: vi.fn(), preview: vi.fn(), apply: vi.fn(), discard: vi.fn(async () => undefined), toast: vi.fn(), filesChanged: vi.fn(),
  documents: [] as unknown[], sessions: [{ id: 's1' }] as Array<{ id: string }>, listeners: new Set<(state: unknown) => void>(),
}))
vi.mock('@/lib/code-studio-lsp-api', async (original) => ({
  ...await original<typeof import('@/lib/code-studio-lsp-api')>(),
  lintLanguageProject: api.lint, languageLintFixCommands: api.commands, previewLanguageLintFix: api.preview, applyLanguageLintFix: api.apply, discardLanguageLintFix: api.discard,
}))
vi.mock('@/stores/codeStudioToast', () => ({ studioToast: api.toast }))
vi.mock('@/stores/codeStudio', () => {
  const getState = () => ({ documents: api.documents, sessions: api.sessions, activeSessionId: 's1', layout: { bottomOpen: true }, updateLayout: () => undefined, handleFilesChanged: api.filesChanged })
  const subscribe = (listener: (state: unknown) => void) => { api.listeners.add(listener); return () => { api.listeners.delete(listener) } }
  return { useCodeStudioStore: Object.assign(() => undefined, { getState, subscribe }) }
})

const { useCodeStudioLspStore } = await import('@/stores/codeStudioLsp')
const { cancelLanguageLint, lintLanguage, previewLintFix, useLanguageLintStore } = await import('./codeStudioLanguageLint')

/** A request like those of Wails: a promise with cancel(). */
function request<T>(value: Promise<T>) {
  return Object.assign(value, { cancel: vi.fn() })
}
function pending<T>() {
  let resolve: (value: T) => void = () => undefined
  const promise = new Promise<T>((done) => { resolve = done })
  return { request: request(promise), resolve }
}
const report = (uri: string, message: string) => ({ uri, path: uri, relativePath: uri, diagnostics: [{ range: { startLine: 1, startColumn: 1, endLine: 1, endColumn: 2 }, severity: 2, message, source: 'blood lint' }] })
const found = (...reports: ReturnType<typeof report>[]) => ({ language: 'blood', issueCount: reports.length, truncated: false, reports })
const unsaved = (relativePath: string, language = 'blood') => ({ dirty: true, document: { sessionId: 's1', language, relativePath } })
const problems = () => Object.values(useCodeStudioLspStore.getState().lint.s1?.reports ?? {}).flatMap((item) => item.diagnostics.map((diagnostic) => diagnostic.message))
const status = () => useLanguageLintStore.getState().status.s1?.blood
const fix = { id: 'fix-1', change: { label: 'Fix Blood lint problems', files: [{ uri: 'a', path: '/a.blood', relativePath: 'a.blood', edits: [], originalContent: 'one\ntwo\n', newContent: 'one\nthree\n' }] } }

beforeEach(() => {
  vi.clearAllMocks()
  api.commands.mockImplementation(() => request(Promise.resolve([{ folder: '.', command: 'cargo clippy' }])))
  api.documents = []
  api.sessions = [{ id: 's1' }]
  useCodeStudioLspStore.setState({ lint: {}, diagnostics: {}, pendingChange: null, pendingChangeApply: null, toolWindow: 'run', pendingChangeOnCancel: null, message: null })
  useLanguageLintStore.setState({ status: {} })
})

describe('lintLanguage', () => {
  it('shows the findings in Problems and replaces only its own on the next run', async () => {
    useCodeStudioLspStore.getState().handleEvent({ version: 1, type: 'build.diagnostics', sessionId: 's1', sequence: 1, timestamp: '', payload: { reports: [report('a', 'build error')] } })
    useCodeStudioLspStore.getState().setLanguageLintReports('s1', 'rust', [report('r', 'clippy')] as never)
    api.lint.mockReturnValueOnce(request(Promise.resolve(found(report('a', 'unused'), report('b', 'other')))))
    await lintLanguage('s1', 'blood')
    expect(api.lint).toHaveBeenCalledWith('s1', 'blood')
    expect(useCodeStudioLspStore.getState().toolWindow).toBe('problems')
    expect(problems().sort((a, b) => a.localeCompare(b))).toEqual(['build error', 'clippy', 'other', 'unused'])
    expect(api.toast).not.toHaveBeenCalled()

    api.lint.mockReturnValueOnce(request(Promise.resolve(found())))
    await lintLanguage('s1', 'blood')
    expect(problems()).toEqual(['build error', 'clippy'])
    expect(api.toast).toHaveBeenCalledWith('No lint problems')
  })

  it('keeps the findings when the next build ends', async () => {
    api.lint.mockReturnValueOnce(request(Promise.resolve(found(report('a', 'unused')))))
    await lintLanguage('s1', 'blood')
    useCodeStudioLspStore.getState().handleEvent({ version: 1, type: 'build.diagnostics', sessionId: 's1', sequence: 1, timestamp: '', payload: { reports: [] } })
    expect(problems()).toEqual(['unused'])
  })

  it('shows the error of the compiler instead of a clean result, and drops the old findings', async () => {
    useCodeStudioLspStore.getState().setLanguageLintReports('s1', 'blood', [report('a', 'old')] as never)
    api.lint.mockReturnValueOnce(request(Promise.reject(new Error('main.blood:2:5: unknown name y'))))
    await lintLanguage('s1', 'blood')
    expect(status()).toMatchObject({ running: null, error: 'main.blood:2:5: unknown name y' })
    expect(problems()).toEqual([])
    expect(api.toast).not.toHaveBeenCalled()

    api.lint.mockReturnValueOnce(request(Promise.resolve({ ...found(), error: 'apps/b: unknown name z' })))
    await lintLanguage('s1', 'blood')
    expect(status()?.error).toBe('apps/b: unknown name z')
    expect(api.toast).not.toHaveBeenCalled()
  })

  it('stops, and ignores the answer of a stopped run', async () => {
    useCodeStudioLspStore.getState().setLanguageLintReports('s1', 'blood', [report('a', 'old')] as never)
    const slow = pending<ReturnType<typeof found>>()
    api.lint.mockReturnValueOnce(slow.request)
    const run = lintLanguage('s1', 'blood')
    expect(status()?.running).toBe('lint')
    cancelLanguageLint('s1', 'blood')
    expect(slow.request.cancel).toHaveBeenCalledOnce()
    expect(status()).toMatchObject({ running: null, error: null })
    slow.resolve(found())
    await run
    expect(problems()).toEqual(['old'])
    expect(api.toast).not.toHaveBeenCalled()
  })

  it('stops with the project', async () => {
    const slow = pending<ReturnType<typeof found>>()
    api.lint.mockReturnValueOnce(slow.request)
    const run = lintLanguage('s1', 'blood')
    for (const listener of api.listeners) listener({ sessions: [] })
    expect(slow.request.cancel).toHaveBeenCalledOnce()
    slow.resolve(found(report('a', 'late')))
    await run
    expect(useLanguageLintStore.getState().status.s1).toBeUndefined()
    expect(problems()).toEqual([])
    expect(api.listeners.size).toBe(0)
  })

  it('says that unsaved files were linted as last saved', async () => {
    api.documents = [unsaved('a.blood'), unsaved('b.go', 'go')]
    api.lint.mockReturnValueOnce(request(Promise.resolve(found())))
    await lintLanguage('s1', 'blood')
    expect(status()?.notice).toBe('1 unsaved Blood file was linted as last saved.')
  })
})

describe('previewLintFix', () => {
  it('writes only when the preview is confirmed, then lints again', async () => {
    api.preview.mockReturnValueOnce(request(Promise.resolve(fix)))
    await previewLintFix('s1', 'blood')
    const { pendingChange, pendingChangeApply } = useCodeStudioLspStore.getState()
    expect(pendingChange?.files[0].edits).toEqual([{ range: { startLine: 2, startColumn: 1, endLine: 3, endColumn: 1 }, text: 'three\n' }])
    expect(pendingChangeApply?.change).toBe(pendingChange)
    expect(api.apply).not.toHaveBeenCalled()

    api.apply.mockResolvedValueOnce({ files: ['a.blood'], withoutHistory: [] })
    api.lint.mockReturnValueOnce(request(Promise.resolve(found())))
    await pendingChangeApply!.apply()
    expect(api.apply).toHaveBeenCalledWith('s1', 'blood', 'fix-1')
    expect(api.filesChanged).toHaveBeenCalledWith('s1', { changes: [{ path: '/a.blood', relativePath: 'a.blood', kind: 2 }], overflow: false, limited: false })
    expect(api.lint).toHaveBeenCalledOnce()
  })

  it('never replaces an open preview, and frees its own', async () => {
    const other = { label: 'Rename', files: [] }
    useCodeStudioLspStore.setState({ pendingChange: other })
    await previewLintFix('s1', 'blood')
    expect(api.preview).not.toHaveBeenCalled()
    expect(status()?.error).toContain('Apply or close the open preview first')

    useCodeStudioLspStore.setState({ pendingChange: null })
    const slow = pending<typeof fix>()
    api.preview.mockReturnValueOnce(slow.request)
    const run = previewLintFix('s1', 'blood')
    const onCancel = vi.fn()
    useCodeStudioLspStore.setState({ pendingChange: other, pendingChangeOnCancel: onCancel })
    slow.resolve(fix)
    await run
    expect(useCodeStudioLspStore.getState()).toMatchObject({ pendingChange: other, pendingChangeOnCancel: onCancel, pendingChangeApply: null })
    expect(api.discard).toHaveBeenCalledWith('s1', 'blood', 'fix-1')
  })

  it('frees the preview when it is closed', async () => {
    api.preview.mockReturnValueOnce(request(Promise.resolve(fix)))
    await previewLintFix('s1', 'blood')
    expect(api.discard).not.toHaveBeenCalled()
    useCodeStudioLspStore.getState().pendingChangeOnCancel?.()
    expect(api.discard).toHaveBeenCalledWith('s1', 'blood', 'fix-1')
  })

  it('says which files Local History could not keep', async () => {
    api.preview.mockReturnValueOnce(request(Promise.resolve(fix)))
    await previewLintFix('s1', 'blood')
    api.apply.mockResolvedValueOnce({ files: ['a.blood'], withoutHistory: ['a.blood'] })
    api.lint.mockReturnValueOnce(request(Promise.resolve(found())))
    await useCodeStudioLspStore.getState().pendingChangeApply!.apply()
    expect(useCodeStudioLspStore.getState().message).toBe('The fixes are written, but Local History does not have the previous version of a.blood.')
  })

  it('waits for unsaved files, before the preview and before writing', async () => {
    api.documents = [unsaved('src/a.blood')]
    await previewLintFix('s1', 'blood')
    expect(api.preview).not.toHaveBeenCalled()
    expect(status()?.error).toBe('Save src/a.blood first: fixes change the saved files.')

    api.documents = []
    api.preview.mockReturnValueOnce(request(Promise.resolve(fix)))
    await previewLintFix('s1', 'blood')
    api.documents = [unsaved('src/a.blood')]
    await useCodeStudioLspStore.getState().pendingChangeApply!.apply()
    expect(api.apply).not.toHaveBeenCalled()
    expect(status()?.error).toContain('Save src/a.blood first')
  })

  it('says when there is nothing to fix, and shows the error of a refused fix', async () => {
    api.preview.mockReturnValueOnce(request(Promise.resolve({ id: '', change: { files: [] } })))
    await previewLintFix('s1', 'blood')
    expect(useCodeStudioLspStore.getState().pendingChange).toBeNull()
    expect(api.toast).toHaveBeenCalledWith('No lint problems that Blood can fix', 'info')

    api.preview.mockReturnValueOnce(request(Promise.resolve(fix)))
    await previewLintFix('s1', 'blood')
    api.apply.mockRejectedValueOnce(new Error('main.blood: the file changed after the preview'))
    await useCodeStudioLspStore.getState().pendingChangeApply!.apply()
    expect(status()?.error).toContain('changed after the preview')
    expect(api.lint).not.toHaveBeenCalled()
  })

  it('runs a tool that compiles the project only after the user agrees', async () => {
    const refuse = vi.fn(() => Promise.resolve(false))
    await previewLintFix('s1', 'rust', refuse)
    expect(refuse).toHaveBeenCalledWith([{ folder: '.', command: 'cargo clippy' }])
    expect(api.preview).not.toHaveBeenCalled()

    api.commands.mockReturnValueOnce(request(Promise.reject(new Error('the toolchain is not installed'))))
    await previewLintFix('s1', 'rust', refuse)
    expect(refuse).toHaveBeenCalledOnce()
    expect(useLanguageLintStore.getState().status.s1.rust.error).toBe('the toolchain is not installed')

    const slow = pending<typeof fix>()
    api.preview.mockReturnValueOnce(slow.request)
    const before = Date.now()
    const run = previewLintFix('s1', 'rust', () => Promise.resolve(true))
    await vi.waitFor(() => expect(api.preview).toHaveBeenCalledWith('s1', 'rust'))
    expect(useLanguageLintStore.getState().status.s1.rust.startedAt).toBeGreaterThanOrEqual(before)
    slow.resolve(fix)
    await run
    expect(useLanguageLintStore.getState().status.s1.rust).toMatchObject({ running: null, startedAt: null })
  })

  it('says which fixes are left out, in the preview or when it is empty', async () => {
    const notes = ['No fixes for bad: the code, or a dependency, does not compile.']
    api.preview.mockReturnValueOnce(request(Promise.resolve({ id: '', change: { files: [] }, notes })))
    await previewLintFix('s1', 'rust', () => Promise.resolve(true))
    expect(useLanguageLintStore.getState().status.s1.rust.notice).toBe(`No lint problems that Rust can fix.\n${notes[0]}`)
    expect(api.toast).not.toHaveBeenCalled()

    api.preview.mockReturnValueOnce(request(Promise.resolve({ ...fix, notes })))
    await previewLintFix('s1', 'rust', () => Promise.resolve(true))
    expect(useCodeStudioLspStore.getState().pendingChangeApply?.notes).toEqual([...notes, expect.stringContaining('breaks the build shows up in Problems')])
  })

  it('waits for an unsaved manifest before it asks anything', async () => {
    api.documents = [unsaved('crates/a/Cargo.toml', 'toml')]
    const agree = vi.fn(() => Promise.resolve(true))
    await previewLintFix('s1', 'rust', agree)
    expect(agree).not.toHaveBeenCalled()
    expect(useLanguageLintStore.getState().status.s1.rust.error).toBe('Save crates/a/Cargo.toml first: fixes change the saved files.')
  })
})
