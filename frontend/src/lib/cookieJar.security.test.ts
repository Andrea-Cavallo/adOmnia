import { afterEach, beforeEach, describe, expect, it } from 'vitest'
import { useSettingsStore } from '@/stores/settings'
import { useTabsStore } from '@/stores/tabs'
import { useCookieJarStore } from './cookieJar'

describe('cookie jar security regressions', () => {
  beforeEach(() => {
    useCookieJarStore.getState().clearAll()
    useSettingsStore.setState((state) => ({
      settings: {
        ...state.settings,
        requests: { ...state.settings.requests, sendCookiesAutomatically: true, preserveCookiesBetweenTabs: true },
      },
    }))
    useTabsStore.setState({ activeTabId: 'tab-1' })
  })

  afterEach(() => {
    useCookieJarStore.getState().clearAll()
  })

  it('evicts the oldest entries when a response grows the jar beyond its cap', () => {
    const cookies = Array.from({ length: 5001 }, (_, index) => `cookie-${index}=value; Path=/`)
    useCookieJarStore.getState().capture('https://example.com/', cookies)
    const entries = useCookieJarStore.getState().entries
    expect(entries).toHaveLength(5000)
    expect(entries[0].name).toBe('cookie-1')
    expect(entries[entries.length - 1].name).toBe('cookie-5000')
  })
})
