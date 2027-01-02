// @vitest-environment happy-dom
import { beforeEach, describe, expect, it, vi } from 'vitest'

const mocks = vi.hoisted(() => ({ complete: vi.fn(), excluded: vi.fn(), policy: vi.fn(), lineHistory: vi.fn(), configure: vi.fn(), headText: vi.fn(), ai: { provider: 'ollama', model: 'm', baseURL: '' } }))
vi.mock('../../../bindings/github.com/Andrea-Cavallo/adOmnia/aiengine', () => ({ Complete: mocks.complete }))
vi.mock('@/lib/code-studio-api', () => ({
  listGoIDEAIExcludedPaths: mocks.excluded, getGoIDEAIPolicy: mocks.policy, isLocalAIProvider: (ai: { provider: string }) => ai.provider === 'ollama',
}))
vi.mock('@/lib/code-studio-vcs-api', () => ({ getGoIDELineHistory: mocks.lineHistory, getGoIDEFileAtRevision: mocks.headText }))
vi.mock('@/lib/aiEngine', () => ({ ensureAIConfigured: mocks.configure }))
vi.mock('@/stores/settings', () => ({ useSettingsStore: { getState: () => ({ settings: { ai: mocks.ai } }) } }))

import type { GoIDEHierarchyItem } from '@/lib/code-studio-lsp-api'
import { EXPLAIN_CACHE_KEY, readExplanation } from '@/lib/code-studio/explainCache'
import { explainKey } from '@/lib/code-studio/explainTarget'
import { CALLERS_TIMEOUT_MS, explainFunction, type ExplainInput } from './explainFunction'

const { complete, excluded, policy, lineHistory, configure, headText } = mocks
const caller = (relativePath: string, name: string): GoIDEHierarchyItem => ({
  name, kind: 12, token: name, location: { uri: '', path: relativePath ? `/shop/${relativePath}` : '/home/me/go/lib.go', relativePath, external: !relativePath },
}) as unknown as GoIDEHierarchyItem
const withBody = (body: string, comment = '// Adds two numbers.'): Pick<ExplainInput, 'lines' | 'target'> => {
  const code = body.split('\n')
  return {
    lines: [comment, ...code],
    target: { name: 'Add', scope: 'Add#0', kind: 'function', line: 2, column: 6, startLine: 2, endLine: 1 + code.length, body },
  }
}
const input: ExplainInput = {
  sessionId: 's', projectPath: '/shop', relativePath: 'math/add.go', language: 'go',
  ...withBody('func Add(a, b int) int {\n\treturn a + b\n}'),
  callerItems: Promise.resolve([caller('secret/a.go', 'Hidden'), caller('api/order.go', 'Total')]),
}
const sentPrompt = () => String(complete.mock.calls[0][1])

beforeEach(() => {
  vi.resetAllMocks()
  localStorage.clear()
  excluded.mockImplementation(async (_session: string, paths: string[]) => paths.filter((path) => path.startsWith('secret/')))
  policy.mockResolvedValue('allowed')
  lineHistory.mockResolvedValue([{ message: 'Support totals' }])
  headText.mockResolvedValue(input.lines.join('\n'))
  mocks.ai = { provider: 'ollama', model: 'm', baseURL: '' }
  configure.mockResolvedValue(undefined)
  complete.mockResolvedValue('WHAT: Adds.\nWHY: Totals need it.')
})

describe('explainFunction', () => {
  it('sends the code with its evidence and caches the answer', async () => {
    await expect(explainFunction(input)).resolves.toEqual({ what: 'Adds.', why: 'Totals need it.' })
    for (const part of ['return a + b', 'Adds two numbers.', 'api/order.go: Total', 'Support totals', 'File: math/add.go']) expect(sentPrompt()).toContain(part)
    expect(lineHistory).toHaveBeenCalledWith('s', 'math/add.go', 2, 4)
    expect(excluded).toHaveBeenCalledWith('s', ['math/add.go'], true)
    expect(readExplanation(explainKey('/shop', 'math/add.go', input.target))).toEqual({ what: 'Adds.', why: 'Totals need it.' })
  })

  it('sends nothing for a folder opened over SSH', async () => {
    await expect(explainFunction({ ...input, sessionId: 'ssh~host~1' })).rejects.toThrow('opened over SSH')
    expect(complete).not.toHaveBeenCalled()
  })

  it('sends nothing when policy blocks the file', async () => {
    await expect(explainFunction({ ...input, relativePath: 'secret/add.go' })).rejects.toThrow('excluded from AI')
    expect(complete).not.toHaveBeenCalled()
  })

  it.each([0, 1])('sends nothing when policy lookup %i fails', async (succeeding) => {
    for (let index = 0; index < succeeding; index++) excluded.mockResolvedValueOnce([])
    excluded.mockRejectedValueOnce(new Error('policy unreadable'))
    await expect(explainFunction(input)).rejects.toThrow('policy unreadable')
    expect(complete).not.toHaveBeenCalled()
  })

  it('drops callers in excluded files', async () => {
    await explainFunction(input)
    expect(sentPrompt()).toContain('api/order.go')
    expect(sentPrompt()).not.toContain('secret/a.go')
  })

  it('checks callers on their project path when the server works in a subfolder', async () => {
    const inUnit = (path: string, relativePath: string, name: string) => ({ ...caller(relativePath, name), location: { path, relativePath, external: false } }) as unknown as GoIDEHierarchyItem
    await explainFunction({ ...input, callerItems: Promise.resolve([inUnit('/shop/secret/a.py', 'a.py', 'Hidden'), inUnit('/shop/pay/b.py', 'b.py', 'Visible'), inUnit('/elsewhere/c.py', 'c.py', 'Unmapped')]) })
    expect(excluded).toHaveBeenCalledWith('s', ['secret/a.py', 'pay/b.py'], true)
    expect(sentPrompt()).toContain('pay/b.py: Visible')
    expect(sentPrompt()).not.toMatch(/Hidden|a\.py|Unmapped/)
  })

  it('sends at most ten callers and five commits, none from outside the project', async () => {
    lineHistory.mockResolvedValue(Array.from({ length: 7 }, (_, index) => ({ message: `commit-${index}` })))
    await explainFunction({ ...input, callerItems: Promise.resolve([caller('', 'Outside'), ...Array.from({ length: 12 }, (_, index) => caller(`api/f${index}.go`, 'Use'))]) })
    expect(sentPrompt().match(/: Use$/gm)).toHaveLength(10)
    expect(sentPrompt().match(/commit-/g)).toHaveLength(5)
    expect(sentPrompt()).not.toContain('Outside')
  })

  it('never sends the absolute path of a library file', async () => {
    await explainFunction({ ...input, relativePath: '/home/me/go/pkg/mod/lib/add.go' })
    expect(sentPrompt()).toContain('File: add.go')
    expect(sentPrompt()).not.toContain('/home/me')
  })

  it('redacts secrets and never stores them', async () => {
    complete.mockImplementation(async (_system: string, user: string) => `WHAT: Uses ${/ADOMNIA_REDACTED_\d+/.exec(user)?.[0]}.\nWHY: UNKNOWN`)
    lineHistory.mockResolvedValue([{ message: 'PASSWORD=commit-secret' }])
    const code = withBody('func Add() {\n\tpassword := "hunter2222"\n}', '// PASSWORD=comment-secret')
    headText.mockResolvedValue(code.lines.join('\n'))
    await explainFunction({ ...input, ...code })
    expect(sentPrompt()).toContain('- PASSWORD=ADOMNIA_REDACTED_')
    for (const secret of ['hunter2222', 'commit-secret', 'comment-secret']) expect(sentPrompt()).not.toContain(secret)
    expect(localStorage.getItem(EXPLAIN_CACHE_KEY)).toContain('ADOMNIA_REDACTED_')
    expect(localStorage.getItem(EXPLAIN_CACHE_KEY)).not.toContain('hunter2222')
  })

  it('redacts a secret cut by the length limit', async () => {
    const key = `-----BEGIN PRIVATE KEY-----\n${'MIIsecret\n'.repeat(20)}-----END PRIVATE KEY-----`
    await explainFunction({ ...input, ...withBody(`${'x'.repeat(23_900)}\n${key}`) })
    expect(sentPrompt()).not.toContain('MIIsecret')
  })

  it('works without Git history', async () => {
    lineHistory.mockRejectedValue(new Error('not in a Git repository'))
    await expect(explainFunction(input)).resolves.toMatchObject({ what: 'Adds.' })
  })

  it('asks for the history of the lines the function has in HEAD', async () => {
    headText.mockResolvedValue(`// gone\n// gone too\n${input.lines.join('\n')}`)
    await explainFunction(input)
    expect(lineHistory).toHaveBeenCalledWith('s', 'math/add.go', 4, 6)
    expect(headText).toHaveBeenCalledWith('s', 'math/add.go', 'HEAD')
  })

  it('finds the function by its declaration line, not by the annotation above it', async () => {
    const lines = ['// Adds.', '@Override', 'int add() {', '  return 1;', '}']
    headText.mockResolvedValue(['// gone', ...lines].join('\n'))
    await explainFunction({ ...input, lines, target: { ...input.target, line: 3, startLine: 2, endLine: 5, body: lines.slice(1).join('\n') } })
    expect(lineHistory).toHaveBeenCalledWith('s', 'math/add.go', 4, 6)
  })

  it('keeps the history of an edited function', async () => {
    headText.mockResolvedValue(input.lines.join('\n').replace('a + b', 'b + a'))
    await explainFunction(input)
    expect(lineHistory).toHaveBeenCalledWith('s', 'math/add.go', 2, 4)
  })

  it.each([
    ['a new function', () => headText.mockResolvedValue('func Other() {\n\tother()\n}\n')],
    ['a file absent from HEAD', () => headText.mockResolvedValue('')],
    ['an unreadable HEAD', () => headText.mockRejectedValue(new Error('no HEAD'))],
  ])('sends no commits for %s', async (_case, arrange) => {
    arrange()
    await explainFunction(input)
    expect(lineHistory).not.toHaveBeenCalled()
    expect(sentPrompt()).not.toContain('Recent commits')
  })

  it('waits for the callers', async () => {
    let answer = (_items: GoIDEHierarchyItem[]) => {}
    const running = explainFunction({ ...input, callerItems: new Promise((resolve) => { answer = resolve }) })
    await new Promise((resolve) => setTimeout(resolve, 0))
    expect(complete).not.toHaveBeenCalled()
    answer([caller('api/late.go', 'Late')])
    await running
    expect(sentPrompt()).toContain('api/late.go: Late')
  })

  it('goes on without callers when the lookup fails or never ends, and does not remember that answer', async () => {
    await expect(explainFunction({ ...input, callerItems: Promise.reject(new Error('server stopped')) })).resolves.toMatchObject({ what: 'Adds.' })
    expect(sentPrompt()).not.toContain('Callers')
    vi.useFakeTimers()
    try {
      const running = explainFunction({ ...input, callerItems: new Promise(() => {}) })
      await vi.advanceTimersByTimeAsync(CALLERS_TIMEOUT_MS)
      await running
    } finally { vi.useRealTimers() }
    expect(complete).toHaveBeenCalledTimes(2)
    expect(localStorage.getItem(EXPLAIN_CACHE_KEY)).toBeNull()
    await explainFunction({ ...input, callerItems: Promise.resolve([]) })
    expect(localStorage.getItem(EXPLAIN_CACHE_KEY)).not.toBeNull()
  })

  it.each([{ provider: 'openai' }, { model: 'other' }, { baseURL: 'https://example.com' }])('sends nothing when the AI settings change meanwhile: %o', async (change) => {
    configure.mockImplementation(async () => { mocks.ai = { ...mocks.ai, ...change } })
    await expect(explainFunction(input)).rejects.toThrow('the AI settings changed')
    expect(complete).not.toHaveBeenCalled()
  })

  it('fails on an unreadable answer without caching it', async () => {
    complete.mockResolvedValue('Sure!')
    await expect(explainFunction(input)).rejects.toThrow('The AI answer was not readable. Try again.')
    expect(localStorage.getItem(EXPLAIN_CACHE_KEY)).toBeNull()
  })
})
