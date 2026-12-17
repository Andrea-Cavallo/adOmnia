import { describe, expect, it } from 'vitest'
import { HUB_PHRASES } from './hubPhrases'

describe('Hub phrases', () => {
  it('keeps the original set and adds distinct, complete greetings', () => {
    expect(HUB_PHRASES.length).toBeGreaterThanOrEqual(42)
    expect(new Set(HUB_PHRASES.map(pair => pair.title)).size).toBe(HUB_PHRASES.length)
    for (const phrase of HUB_PHRASES) {
      expect(phrase.title.trim()).not.toBe('')
      expect(phrase.subtitle.trim()).not.toBe('')
    }
  })
})
