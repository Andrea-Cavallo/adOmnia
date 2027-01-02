import { describe, expect, it } from 'vitest'
import { HUB_PHRASES } from './hubPhrases'
import welcomePanelSource from './WelcomePanel.tsx?raw'

describe('Hub phrases', () => {
  it('keeps the original set and adds distinct, complete greetings', () => {
    expect(HUB_PHRASES.length).toBeGreaterThanOrEqual(42)
    expect(new Set(HUB_PHRASES.map(pair => pair.title)).size).toBe(HUB_PHRASES.length)
    for (const phrase of HUB_PHRASES) {
      expect(phrase.title.trim()).not.toBe('')
      expect(phrase.subtitle.trim()).not.toBe('')
    }
  })

  it('drives the Hub hero once something was opened; the first run shows the slogan', () => {
    expect(welcomePanelSource).toContain('useState(loadHubPhrase)')
    expect(welcomePanelSource).toContain("firstRun ? HUB_SLOGAN[italian ? 'it' : 'en'] : phrase")
    expect(welcomePanelSource).toContain('{headline.title}')
    expect(welcomePanelSource).toContain('{headline.subtitle}')
  })
})
