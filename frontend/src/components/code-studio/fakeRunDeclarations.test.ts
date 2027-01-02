import { beforeEach, describe, expect, it, vi } from 'vitest'

const mocks = vi.hoisted(() => ({ excluded: vi.fn(), used: vi.fn(), store: { documents: [] as unknown[] } }))
vi.mock('@/lib/code-studio-api', () => ({ listGoIDEAIExcludedPaths: mocks.excluded }))
vi.mock('@/lib/code-studio-lsp-api', () => ({ requestUsedDefinitions: mocks.used }))
vi.mock('@/stores/codeStudio', () => ({ useCodeStudioStore: { getState: () => mocks.store } }))

import { EXCLUDED_DECLARATION, TYPES_UNKNOWN, readDeclarations, symbolsIn } from './fakeRunDeclarations'

interface Declared { path: string; line: number; code?: string; truncated?: boolean }
let project: Record<string, Declared>
const QUOTE = 'func Quote(o Order) error { // Secret\n\tif o.Cans > Max { return ErrEmpty }\n\treturn errors.New("Wrong")\n}'
const quote = { path: 'pricing.go', name: 'Quote', startLine: 10, code: QUOTE }
const definition = (name: string) => {
  const at = project[name]
  const location = { path: at ? (at.path.startsWith('/') ? at.path : `/shop/${at.path}`) : '', range: { startLine: at?.line ?? 0, startColumn: 6 } }
  return { found: !!at?.code, code: at?.code ?? '', startLine: at?.code ? at.line : 0, truncated: at?.truncated ?? false, location }
}
const read = (changes: object = {}) => readDeclarations({ sessionId: 's', projectRoot: '/shop', local: false, sources: [quote], room: 10_000, abandoned: () => false, ...changes })

beforeEach(() => {
  vi.resetAllMocks()
  mocks.store.documents = []
  const ORDER = 'type Order struct {\n\tCans int\n\tFor Customer\n}'
  project = {
    Order: { path: 'order.go', line: 4, code: ORDER }, Cans: { path: 'order.go', line: 5 }, Customer: { path: 'order.go', line: 9, code: 'type Customer struct {\n\tPlan Plan\n}' },
    Plan: { path: 'plan.go', line: 1, code: 'type Plan int' }, Max: { path: 'limits.go', line: 2, code: 'const Max = 24' }, ErrEmpty: { path: 'errors.go', line: 3, code: 'var ErrEmpty = errors.New("empty")' },
    o: { path: 'pricing.go', line: 10 }, errors: { path: 'pricing.go', line: 3, code: 'import "errors"' }, New: { path: '/usr/local/go/src/errors/errors.go', line: 60 },
  }
  // Un campo porta al tipo che lo contiene.
  mocks.used.mockImplementation(async (_session: string, _path: string, symbols: { name: string }[]) => symbols.map(({ name }) => (name === 'Cans' ? { ...definition('Order'), location: definition('Cans').location } : definition(name))))
  mocks.excluded.mockImplementation(async (_session: string, paths: string[]) => paths.filter((path) => path.startsWith('secret/')))
})

describe('symbolsIn', () => {
  it('finds every name once with its place, without strings, comments and words of the language', () => {
    expect(symbolsIn(quote).map(({ name, startLine, startColumn }) => [name, startLine, startColumn])).toEqual([
      ['Quote', 10, 6], ['o', 10, 12], ['Order', 10, 14], ['Cans', 11, 7], ['Max', 11, 14], ['ErrEmpty', 11, 27], ['errors', 12, 9], ['New', 12, 16],
    ])
  })
})

describe('readDeclarations', () => {
  it('reads types, constants and variables of the project, and the types they use; further ones are only named', async () => {
    const { declared, unread } = await read()
    expect(declared.map(({ path, name, startLine }) => `${path}:${startLine} ${name}`)).toEqual(['order.go:4 Order', 'limits.go:2 Max', 'errors.go:3 ErrEmpty', 'order.go:9 Customer'])
    expect(unread).toEqual(['Plan'])
  })

  it('never lets an excluded declaration out, not even its name', async () => {
    project.ErrEmpty = { path: 'secret/errors.go', line: 3, code: 'var ErrEmpty = 1' }
    const result = await read()
    expect(result.unread).toContain(EXCLUDED_DECLARATION)
    expect(JSON.stringify(result)).not.toMatch(/ErrEmpty|secret/)
    mocks.excluded.mockRejectedValue(new Error('policy unreadable'))
    await expect(read()).rejects.toThrow('policy unreadable')
  })

  it('stays within the characters left, and names what does not fit or is not whole', async () => {
    project.Max.truncated = true
    const { declared, unread } = await read({ room: 60 })
    expect(declared.map(({ name }) => name)).toEqual(['Order'])
    expect(unread).toEqual(['Max', 'ErrEmpty', 'Customer'])
  })

  it('names a function used as a value, and other modules in one line', async () => {
    project.Max = { path: 'limits.go', line: 2, code: '// Max is high.\nfunc Max() int { return 1 }' }
    project.ErrEmpty = { path: '/home/me/go/pkg/mod/example.com/e@v1/e.go', line: 1 }
    expect((await read()).unread).toEqual(['types and values of other modules', 'Max', 'Plan'])
  })

  it('reads an open file as it is in the editor, and not when the server is behind', async () => {
    mocks.store.documents = [{ document: { id: 'l', sessionId: 's', relativePath: 'limits.go' }, buffer: 'package shop\nconst Max = 24 // cans' }]
    expect((await read()).declared).toContainEqual({ path: 'limits.go', name: 'Max', startLine: 2, code: 'const Max = 24 // cans' })
    mocks.store.documents = [{ document: { id: 'l', sessionId: 's', relativePath: 'limits.go' }, buffer: 'package shop\nconst Max = 25' }]
    expect((await read()).unread).toContain('Max')
  })

  it('says it when the server cannot answer', async () => {
    mocks.used.mockRejectedValue(new Error('gopls is not ready'))
    expect(await read()).toEqual({ declared: [], unread: [TYPES_UNKNOWN] })
  })
})
