import { describe, expect, it, vi } from 'vitest'

const completeMock = vi.hoisted(() => vi.fn())

vi.mock('@/wailsjs/go/main/AIEngine', () => ({
  Complete: completeMock,
}))

vi.mock('@/lib/aiEngine', () => ({
  ensureAIConfigured: vi.fn(),
}))

import { runAiCommitAnalysis } from './aiCommitAnalysis'

describe('runAiCommitAnalysis', () => {
  it('redacts secrets in commit metadata before prompting and restores them in the answer', async () => {
    completeMock.mockImplementation(async (_system: string, user: string) => {
      const placeholder = user.match(/ADOMNIA_REDACTED_\d+/)?.[0] ?? 'the credential'
      return `Remember to rotate ${placeholder} after this change.`
    })

    const result = await runAiCommitAnalysis('ai.explain', {
      hash: 'abc123',
      author: 'dev <dev@example.test>',
      subject: 'token = supersecrettokenvalue',
      body: 'password: "hunter2hunter2"',
      diff: 'diff --git a/app.ts b/app.ts\n+const enabled = true',
    })

    const user = completeMock.mock.calls[0][1] as string
    expect(user).not.toContain('supersecrettokenvalue')
    expect(user).not.toContain('hunter2hunter2')
    expect(user).toContain('abc123')
    expect(user).toContain('dev <dev@example.test>')
    expect(result).toContain('supersecrettokenvalue')
  })
})
