import { describe, expect, it } from 'vitest'
import { expectedStatusMatches } from './flowMermaid'

describe('flow Mermaid status pattern security regressions', () => {
  it('rejects an unknown single token instead of recursing forever', () => {
    expect(expectedStatusMatches('not-a-status', 200)).toBe(false)
  })

  it('still evaluates valid items around unknown list entries', () => {
    expect(expectedStatusMatches('unknown,200', 200)).toBe(true)
    expect(expectedStatusMatches('200,unknown', 200)).toBe(true)
    expect(expectedStatusMatches('unknown,also-unknown', 200)).toBe(false)
  })
})
