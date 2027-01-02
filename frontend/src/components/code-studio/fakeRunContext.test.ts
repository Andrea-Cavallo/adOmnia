import { beforeEach, describe, expect, it, vi } from 'vitest'

const mocks = vi.hoisted(() => ({ excluded: vi.fn(), prepare: vi.fn(), expand: vi.fn(), preview: vi.fn(), flush: vi.fn(), used: vi.fn(), store: { sessions: [] as unknown[], documents: [] as unknown[] } }))
vi.mock('@/lib/code-studio-api', () => ({ listGoIDEAIExcludedPaths: mocks.excluded }))
vi.mock('@/lib/code-studio-lsp-api', () => ({ requestPrepareHierarchy: mocks.prepare, requestExpandHierarchy: mocks.expand, requestHierarchyPreview: mocks.preview, requestUsedDefinitions: mocks.used }))
vi.mock('./codeStudioLspSync', () => ({ flushCodeStudioDocument: mocks.flush }))
vi.mock('@/stores/codeStudio', () => ({ useCodeStudioStore: { getState: () => mocks.store } }))

import { queueBufferSync } from '@/lib/code-studio/codeStudioBufferSync'
import { STANDARD_LIBRARY } from '@/lib/code-studio/fakeRunParse'
import { TYPES_UNKNOWN } from './fakeRunDeclarations'
import { CALLS_UNKNOWN, CONTEXT_TIMEOUT_MS, EXCLUDED_FUNCTION, collectFakeRunContext } from './fakeRunContext'

interface Fn { path: string; line?: number; code?: string; calls?: string[]; truncated?: boolean }
let project: Record<string, Fn>
const code = (name: string) => `func ${name}() {\n}`
/** name è anche il token; relativePath è volutamente quello di un'unità, non del progetto. */
const item = (name: string) => {
  const { path, line = 1 } = project[name]
  const range = { startLine: line, startColumn: 6, endLine: line, endColumn: 9 }
  return { name, token: name, kind: 12, location: { uri: '', path: path.startsWith('/') ? path : `/shop/${path}`, relativePath: 'unit.go', external: path.startsWith('/'), range } }
}
const input = {
  sessionId: 's', documentId: 'd', relativePath: 'main.go', language: 'go', local: false,
  target: { name: 'Main', scope: 'Main#0', kind: 'function' as const, line: 1, column: 6, startLine: 1, endLine: 2, body: code('Main') },
}
const names = (context: { called: { name: string }[] }) => context.called.map(({ name }) => name)

beforeEach(() => {
  vi.resetAllMocks()
  project = { Main: { path: 'main.go', calls: ['Quote'] }, Quote: { path: 'pricing.go', line: 4 } }
  mocks.store.sessions = [{ id: 's', project: { realPath: '/shop' } }]
  mocks.store.documents = []
  mocks.excluded.mockImplementation(async (_session: string, paths: string[]) => paths.filter((path) => path.startsWith('secret/')))
  mocks.used.mockResolvedValue([])
  mocks.prepare.mockImplementation(async () => [item('Main')])
  mocks.expand.mockImplementation(async (_session: string, _direction: string, token: string) => (project[token].calls ?? []).map((name) => item(name)))
  mocks.preview.mockImplementation(async (_session: string, token: string) => ({ found: true, code: project[token].code ?? code(token), startLine: project[token].line ?? 1, truncated: project[token].truncated ?? false }))
})

describe('collectFakeRunContext', () => {
  it('reads two levels of calls and names the third', async () => {
    project.Quote.calls = ['VAT']
    project.VAT = { path: 'tax/vat.go', calls: ['Deep'] }
    project.Deep = { path: 'deep.go' }
    const context = await collectFakeRunContext(input)
    expect(context).toEqual({
      language: 'go', target: { path: 'main.go', name: 'Main', startLine: 1, code: code('Main') },
      called: [{ path: 'pricing.go', name: 'Quote', startLine: 4, code: code('Quote') }, { path: 'tax/vat.go', name: 'VAT', startLine: 1, code: code('VAT') }],
      declared: [],
      unread: ['Deep'],
    })
    expect(mocks.expand).toHaveBeenCalledWith('s', 'outgoing', 'Quote')
  })

  it('reads recursion and diamonds once', async () => {
    Object.assign(project, { Main: { path: 'main.go', calls: ['Main', 'A', 'B'] }, A: { path: 'a.go', calls: ['C', 'Main'] }, B: { path: 'b.go', calls: ['C'] }, C: { path: 'c.go', calls: ['A'] } })
    const context = await collectFakeRunContext(input)
    expect(names(context)).toEqual(['A', 'B', 'C'])
    expect(context.unread).toEqual([])
  })

  it('never lets an excluded function out, and asks once per level with project paths', async () => {
    Object.assign(project, { Main: { path: 'main.go', calls: ['Hidden', 'Quote', 'Other'] }, Hidden: { path: 'secret/key.go' }, Other: { path: 'pricing.go', line: 9 } })
    const context = await collectFakeRunContext(input)
    expect(mocks.excluded.mock.calls).toEqual([['s', ['secret/key.go', 'pricing.go'], false]])
    expect(context.unread).toEqual([EXCLUDED_FUNCTION])
    expect(JSON.stringify(context)).not.toMatch(/Hidden|secret/)
    expect(mocks.preview).not.toHaveBeenCalledWith('s', 'Hidden')
  })

  it('names libraries without their path, and truncated functions', async () => {
    Object.assign(project, { Main: { path: 'main.go', calls: ['Sprintf', 'Long'] }, Sprintf: { path: '/home/me/go/fmt.go' }, Long: { path: 'long.go', truncated: true } })
    const context = await collectFakeRunContext(input)
    expect(context).toMatchObject({ called: [], unread: ['Sprintf', 'Long'] })
    expect(JSON.stringify(context)).not.toContain('/home/me')
  })

  it.each([['/usr/local/go/src/fmt/print.go'], ['/home/me/go/pkg/mod/golang.org/toolchain@v0.0.1-go1.27.5.linux-amd64/src/fmt/print.go'], ['C:\\Program Files\\Go\\src\\net\\http\\server.go']])('says once that the standard library is not read: %s', async (path) => {
    Object.assign(project, { Main: { path: 'main.go', calls: ['Sprintf', 'Errorf', 'Query'] }, Sprintf: { path: '/x' }, Errorf: { path: '/x', line: 9 }, Query: { path: '/home/me/go/pkg/mod/github.com/lib/pq@v1.0.0/src/pq/conn.go', line: 2 } })
    mocks.expand.mockResolvedValueOnce(['Sprintf', 'Errorf', 'Query'].map((name) => (name === 'Query' ? item(name) : { ...item(name), location: { ...item(name).location, path } })))
    const context = await collectFakeRunContext(input)
    expect(context.unread).toEqual([STANDARD_LIBRARY, 'Query'])
  })

  it('reads the declarations after the calls, and says what it did not read in another language', async () => {
    const order = { found: true, truncated: false, code: 'type Order struct {\n}', startLine: 9, location: { path: '/shop/pricing.go', range: { startLine: 9, startColumn: 6 } } }
    mocks.used.mockImplementation(async (_session: string, path: string) => (path === 'pricing.go' ? [order] : []))
    project.Quote.code = 'func Quote(o Order) {\n}'
    expect((await collectFakeRunContext(input)).declared).toEqual([{ path: 'pricing.go', name: 'Order', startLine: 9, code: order.code }])
    mocks.used.mockClear()
    const other = await collectFakeRunContext({ ...input, language: 'python' })
    expect(other).toMatchObject({ declared: [], unread: [TYPES_UNKNOWN] })
    expect(mocks.used).not.toHaveBeenCalled()
  })

  it('keeps the calls when only the declarations are late', async () => {
    vi.useFakeTimers()
    try {
      mocks.used.mockReturnValue(new Promise(() => {}))
      const running = collectFakeRunContext(input)
      await vi.advanceTimersByTimeAsync(CONTEXT_TIMEOUT_MS)
      const context = await running
      expect(names(context)).toEqual(['Quote'])
      expect(context.unread).toEqual([TYPES_UNKNOWN])
    } finally { vi.useRealTimers() }
  })

  it('does not name a function when its file cannot be checked', async () => {
    mocks.expand.mockResolvedValueOnce([{ ...item('Quote'), location: { ...item('Quote').location, path: '/link/pricing.go' } }])
    const context = await collectFakeRunContext(input)
    expect(JSON.stringify(context)).not.toContain('Quote')
    expect(context.unread).toHaveLength(1)
  })

  it('stops at twelve functions and 24 000 characters', async () => {
    const calls = Array.from({ length: 14 }, (_, index) => `F${index}`)
    Object.assign(project, { Main: { path: 'main.go', calls: ['Huge', ...calls] }, Huge: { path: 'huge.go', code: 'x'.repeat(24_000) } })
    for (const name of calls) project[name] = { path: `${name}.go` }
    const context = await collectFakeRunContext(input)
    expect(context.called).toHaveLength(11)
    expect(context.unread).toEqual(['Huge', 'F11', 'F12', 'F13'])
    await expect(collectFakeRunContext({ ...input, target: { ...input.target, body: 'x'.repeat(24_001) } })).rejects.toThrow('longer than 24000')
  })

  it('does not send again a function inside the code already sent', async () => {
    Object.assign(project, { Main: { path: 'main.go', calls: ['inner'] }, inner: { path: 'main.go', line: 2, calls: ['Quote'] } })
    expect(names(await collectFakeRunContext(input))).toEqual(['Quote'])
  })

  it('sends the unsaved text of every open file first, and refuses an old preview', async () => {
    const open = (id: string, relativePath: string, buffer: string, sessionId = 's') => ({ document: { id, sessionId, relativePath }, buffer, dirty: true })
    mocks.store.documents = [open('d', 'main.go', code('Main')), open('p', 'pricing.go', `\n\n\n${code('Quote')} // end`), open('z', 'main.go', '', 'other')]
    expect((await collectFakeRunContext(input)).called[0].code).toBe(`${code('Quote')} // end`)
    expect(mocks.flush.mock.calls).toEqual([['d'], ['p']])
    expect(mocks.flush.mock.invocationCallOrder[1]).toBeLessThan(mocks.prepare.mock.invocationCallOrder[0])
    mocks.store.documents = [open('p', 'pricing.go', '\n\n\nfunc Quote() {\n\tnewer()\n}')]
    expect(await collectFakeRunContext(input)).toMatchObject({ called: [], unread: ['Quote'] })
  })

  it('includes typing that has not reached the store yet', async () => {
    const document = { document: { id: 'p', sessionId: 's', relativePath: 'pricing.go' }, buffer: `\n\n\n${code('Quote')}` }
    mocks.store.documents = [document]
    queueBufferSync('p', () => { mocks.store.documents = [{ ...document, buffer: '\n\n\nfunc Quote() {\n\tnewer()\n}' }] })
    expect(await collectFakeRunContext(input)).toMatchObject({ called: [], unread: ['Quote'] })
  })

  it('does not follow the calls of another function', async () => {
    Object.assign(project, { Near: { path: 'main.go', line: 7, calls: ['Quote'] } })
    mocks.prepare.mockResolvedValue([item('Near')])
    expect(await collectFakeRunContext(input)).toMatchObject({ called: [], unread: [CALLS_UNKNOWN] })
    mocks.prepare.mockResolvedValue([item('Near'), item('Main')])
    expect(names(await collectFakeRunContext(input))).toEqual(['Quote'])
  })

  it('keeps only the file name of a library function', async () =>
    expect((await collectFakeRunContext({ ...input, relativePath: '/home/me/lib/add.go' })).target.path).toBe('add.go'))

  it.each([
    ['is missing', () => mocks.prepare.mockRejectedValue(new Error('no server'))],
    ['knows nothing', () => mocks.prepare.mockResolvedValue([])],
    ['cannot list the calls', () => mocks.expand.mockRejectedValue(new Error('-32601'))],
  ])('goes on with the function alone when the server %s', async (_case, arrange) => {
    arrange()
    expect(await collectFakeRunContext(input)).toMatchObject({ called: [], unread: [CALLS_UNKNOWN] })
  })

  it('goes on with the function alone after ten seconds', async () => {
    vi.useFakeTimers()
    try {
      mocks.expand.mockReturnValue(new Promise(() => {}))
      const running = collectFakeRunContext(input)
      await vi.advanceTimersByTimeAsync(CONTEXT_TIMEOUT_MS)
      expect(await running).toMatchObject({ called: [], unread: [CALLS_UNKNOWN, TYPES_UNKNOWN] })
    } finally { vi.useRealTimers() }
  })

  it('fails when the project rules cannot be read', async () => {
    mocks.excluded.mockRejectedValue(new Error('policy unreadable'))
    await expect(collectFakeRunContext(input)).rejects.toThrow('policy unreadable')
  })
})
