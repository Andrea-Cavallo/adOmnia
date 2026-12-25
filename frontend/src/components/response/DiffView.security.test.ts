// @vitest-environment happy-dom
import { describe, expect, it, vi } from 'vitest'
import { computeLineDiff } from './DiffView'

vi.mock('@/stores/tabs', () => ({ useTabsStore: {} }))
vi.mock('@/stores/collections', () => ({ useCollectionsStore: {} }))
vi.mock('@/lib/uiI18n', () => ({ useUiTranslation: () => (key: string) => key }))

describe('diff view security regressions', () => {
  it('caps both inputs before building an attacker-sized diff', () => {
    const removed = computeLineDiff(new Array(20_001).fill('left'), [])
    expect(removed).toHaveLength(20_000)
    expect(removed[0]).toMatchObject({ kind: 'removed', leftIdx: 1 })
    expect(removed[removed.length - 1]).toMatchObject({ kind: 'removed', leftIdx: 20_000 })

    const added = computeLineDiff([], new Array(20_001).fill('right'))
    expect(added).toHaveLength(20_000)
    expect(added[0]).toMatchObject({ kind: 'added', rightIdx: 1 })
    expect(added[added.length - 1]).toMatchObject({ kind: 'added', rightIdx: 20_000 })
  })

  it('uses the bounded fallback when the LCS table would exceed four million cells', () => {
    const entries = computeLineDiff(new Array(2001).fill('a'), new Array(2001).fill('b'))
    expect(entries).toHaveLength(4002)
    expect(entries[0]).toMatchObject({ kind: 'removed', leftIdx: 1 })
    expect(entries[entries.length - 1]).toMatchObject({ kind: 'added', rightIdx: 2001 })
  })
})
