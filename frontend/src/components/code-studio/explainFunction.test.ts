// @vitest-environment happy-dom
import { beforeEach, describe, expect, it, vi } from 'vitest'

const mocks = vi.hoisted(() => ({ complete: vi.fn(), excluded: vi.fn(), policy: vi.fn(), lineHistory: vi.fn(), configure: vi.fn() }))
vi.mock('../../../bindings/github.com/Andrea-Cavallo/adOmnia/aiengine', () => ({ Complete: mocks.complete }))
vi.mock('@/lib/code-studio-api', () => ({
  listGoIDEAIExcludedPaths: mocks.excluded, getGoIDEAIPolicy: mocks.policy, isLocalAIProvider: (ai: { provider: string }) => ai.provider === 'ollama',
}))
vi.mock('@/lib/code-studio-vcs-api', () => ({ getGoIDELineHistory: mocks.lineHistory }))
vi.mock('@/lib/aiEngine', () => ({ ensureAIConfigured: mocks.configure }))
vi.mock('@/stores/settings', () => ({ useSettingsStore: { getState: () => ({ settings: { ai: { provider: 'ollama' } } }) } }))

import type { GoIDEHierarchyItem } from '@/lib/code-studio-lsp-api'
import { EXPLAIN_CACHE_KEY, readExplanation } from '@/lib/code-studio/explainCache'
import { explainKey } from '@/lib/code-studio/explainTarget'
import { explainFunction, type ExplainInput } from './explainFunction'

const { complete, excluded, policy, lineHistory, configure } = mocks
const caller = (relativePath: string, name: string): GoIDEHierarchyItem => ({
  name, kind: 12, token: name, location: { uri: '', path: `/home/me/${relativePath}`, relativePath, external: !relativePath },
}) as unknown as GoIDEHierarchyItem
const withBody = (body: string, comment = '// Adds two numbers.'): Pick<ExplainInput, 'lines' | 'target'> => {
  const code = body.split('\n')
  return {
    lines: [comment, ...code],
    target: { name: 'Add', kind: 'function', line: 2, column: 6, startLine: 2, endLine: 1 + code.length, body },
  }
}
const input: ExplainInput = {
  sessionId: 's', projectPath: '/shop', relativePath: 'math/add.go', language: 'go', dirty: false,
  ...withBody('func Add(a, b int) int {\n\treturn a + b\n}'),
  callerItems: [caller('secret/a.go', 'Hidden'), caller('api/order.go', 'Total')],
}
const sentPrompt = () => String(complete.mock.calls[0][1])

beforeEach(() => {
  vi.resetAllMocks()
  localStorage.clear()
  excluded.mockImplementation(async (_session: string, paths: string[]) => paths.filter((path) => path.startsWith('secret/')))
  policy.mockResolvedValue('allowed')
  lineHistory.mockResolvedValue([{ message: 'Support totals' }])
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

  it('sends at most ten callers and five commits, none from outside the project', async () => {
    lineHistory.mockResolvedValue(Array.from({ length: 7 }, (_, index) => ({ message: `commit-${index}` })))
    await explainFunction({ ...input, callerItems: [caller('', 'Outside'), ...Array.from({ length: 12 }, (_, index) => caller(`api/f${index}.go`, 'Use'))] })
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
    lineHistory.mockResolvedValue([{ message: 'set token = "commit-secret"' }])
    await explainFunction({ ...input, ...withBody('func Add() {\n\tpassword := "hunter2222"\n}', '// password: "comment-secret"') })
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

  it('skips history for unsaved files', async () => {
    await explainFunction({ ...input, dirty: true })
    expect(lineHistory).not.toHaveBeenCalled()
    expect(complete).toHaveBeenCalledTimes(1)
  })

  it('fails on an unreadable answer without caching it', async () => {
    complete.mockResolvedValue('Sure!')
    await expect(explainFunction(input)).rejects.toThrow('The AI answer was not readable. Try again.')
    expect(localStorage.getItem(EXPLAIN_CACHE_KEY)).toBeNull()
  })
})
