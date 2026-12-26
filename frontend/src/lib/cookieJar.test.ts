import { beforeEach, describe, expect, it } from 'vitest'
import { useSettingsStore } from '@/stores/settings'
import { useTabsStore } from '@/stores/tabs'
import { useCookieJarStore } from './cookieJar'

describe('cookie jar capture (F-553777e4f2)', () => {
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

  it('still captures ordinary cookies over plain http', () => {
    useCookieJarStore.getState().capture('http://example.com/login', ['theme=dark; Path=/'])
    expect(useCookieJarStore.getState().entries).toHaveLength(1)
    expect(useCookieJarStore.getState().entries[0]).toMatchObject({ name: 'theme', value: 'dark', secure: false })
  })

  it('discards a Secure cookie captured from a plain-http response', () => {
    useCookieJarStore.getState().capture('http://example.com/login', ['sid=abc; Secure; Path=/'])
    expect(useCookieJarStore.getState().entries).toHaveLength(0)
    // The same cookie over https is still captured.
    useCookieJarStore.getState().capture('https://example.com/login', ['sid=abc; Secure; Path=/'])
    expect(useCookieJarStore.getState().entries).toHaveLength(1)
    expect(useCookieJarStore.getState().entries[0]).toMatchObject({ name: 'sid', value: 'abc', secure: true })
  })

  it('refuses to replace an existing Secure cookie from a plain-http response', () => {
    useCookieJarStore.getState().capture('https://example.com/', ['sid=secure-value; Secure; Path=/'])
    useCookieJarStore.getState().capture('http://example.com/', ['sid=evil; Path=/'])
    const entries = useCookieJarStore.getState().entries
    expect(entries).toHaveLength(1)
    expect(entries[0]).toMatchObject({ name: 'sid', value: 'secure-value', secure: true })
  })

  it('refuses to delete an existing Secure cookie from a plain-http response', () => {
    useCookieJarStore.getState().capture('https://example.com/', ['sid=secure-value; Secure; Path=/'])
    useCookieJarStore.getState().capture('http://example.com/', ['sid=gone; Max-Age=0; Path=/'])
    const entries = useCookieJarStore.getState().entries
    expect(entries).toHaveLength(1)
    expect(entries[0].value).toBe('secure-value')
  })

  it('still replaces a Secure cookie from an https response', () => {
    useCookieJarStore.getState().capture('https://example.com/', ['sid=one; Secure; Path=/'])
    useCookieJarStore.getState().capture('https://example.com/', ['sid=two; Secure; Path=/'])
    const entries = useCookieJarStore.getState().entries
    expect(entries).toHaveLength(1)
    expect(entries[0].value).toBe('two')
  })
})
