import { describe, expect, it } from 'vitest'
import { FREE_AI_PROVIDERS, freeAIProviderFor } from './freeAIProviders'

describe('free AI providers', () => {
  it('lists unique HTTPS hosts without placeholders', () => {
    const ids = new Set(FREE_AI_PROVIDERS.map((provider) => provider.id))
    expect(ids.size).toBe(FREE_AI_PROVIDERS.length)
    for (const provider of FREE_AI_PROVIDERS) {
      expect(provider.baseURL).toMatch(/^https:\/\/[^{}\s]+[^/]$/)
      expect(provider.keyURL).toMatch(/^https:\/\//)
    }
  })

  it('recognizes a configured preset by base URL, tolerating a trailing slash', () => {
    expect(freeAIProviderFor('https://api.groq.com/openai/v1/')?.id).toBe('groq')
    expect(freeAIProviderFor('http://localhost:1234/v1')).toBeUndefined()
  })
})
