/**
 * Session-only cookie jar (P1-08).
 * Captures Set-Cookie headers from HTTP responses and replays matching cookies
 * on subsequent requests, respecting domain, path, Secure, and expiry attributes.
 * Data is never persisted — the jar is cleared when the app closes.
 */
import { create } from 'zustand'
import { useSettingsStore } from '@/stores/settings'
import { useTabsStore } from '@/stores/tabs'

export interface JarEntry {
  name: string
  value: string
  domain: string     // effective domain, no leading dot
  path: string
  expires?: number   // Unix ms, undefined = session cookie
  secure: boolean
  httpOnly: boolean
  sameSite: 'Strict' | 'Lax' | 'None' | ''
  ownerTabId?: string // tab that captured the cookie (for preserveCookiesBetweenTabs)
}

interface CookieJarState {
  entries: JarEntry[]
  /** Parse one or more raw Set-Cookie values from a response and store them. */
  capture: (responseUrl: string, rawSetCookies: string[]) => void
  /** Return all valid jar cookies that should be sent for the given request URL. */
  getCookiesForUrl: (url: string) => JarEntry[]
  deleteCookie: (domain: string, name: string) => void
  clearAll: () => void
  clearDomain: (domain: string) => void
}

// ─── helpers ──────────────────────────────────────────────────────────────────

function getHostname(url: string): string {
  try { return new URL(url).hostname.toLowerCase() } catch { return '' }
}

function getPathname(url: string): string {
  try { return new URL(url).pathname || '/' } catch { return '/' }
}

function isHttps(url: string): boolean {
  try { return new URL(url).protocol === 'https:' } catch { return false }
}

/**
 * Parse a single raw Set-Cookie header string.
 * Returns null if the header is malformed or has no name.
 */
function parseSetCookie(raw: string, requestUrl: string): JarEntry | null {
  const [nameValuePart, ...attrParts] = raw.split(';').map((s) => s.trim())
  if (!nameValuePart) return null
  const eqIdx = nameValuePart.indexOf('=')
  if (eqIdx < 1) return null

  const name = nameValuePart.slice(0, eqIdx).trim()
  const value = nameValuePart.slice(eqIdx + 1).trim()
  if (!name) return null

  const attrs: Record<string, string> = {}
  for (const part of attrParts) {
    const aeq = part.indexOf('=')
    const key = (aeq === -1 ? part : part.slice(0, aeq)).trim().toLowerCase()
    const val = aeq === -1 ? '' : part.slice(aeq + 1).trim()
    if (key) attrs[key] = val
  }

  const requestDomain = getHostname(requestUrl)
  let domain = attrs['domain'] ? attrs['domain'].replace(/^\./, '').toLowerCase() : requestDomain

  // SECURITY(F-adeee372d2): RFC 6265 §5.3 domain validation. Prima il Domain
  // attribute veniva accettato verbatim: una risposta da evil.com con
  // "Domain=victim.com" (o "Domain=com") piantava cookie che poi venivano
  // inviati a victim.com (cookie tossing / session fixation).
  // Ora il domain deve essere uguale all'host della request o un suo parent.
  if (attrs['domain']) {
    if (!domain || !requestDomain) return null
    const matches = domain === requestDomain || requestDomain.endsWith('.' + domain)
    if (!matches) return null
    // Rifiuta public suffix comuni (lista minima: TLD generici a singoloラベル).
    // Un domain senza alcun punto (es. "com") è un public suffix.
    if (!domain.includes('.')) return null
  }

  const path = attrs['path'] || getPathname(requestUrl)

  let expires: number | undefined
  if (attrs['max-age'] !== undefined) {
    const maxAge = Number.parseInt(attrs['max-age'], 10)
    if (!Number.isNaN(maxAge)) expires = maxAge <= 0 ? 0 : Date.now() + maxAge * 1000
  } else if (attrs['expires']) {
    const d = new Date(attrs['expires']).getTime()
    if (!Number.isNaN(d)) expires = d
  }

  const secure = 'secure' in attrs
  const httpOnly = 'httponly' in attrs
  const rawSameSite = (attrs['samesite'] || '').toLowerCase()
  const sameSite: JarEntry['sameSite'] =
    rawSameSite === 'strict' ? 'Strict' :
    rawSameSite === 'lax' ? 'Lax' :
    rawSameSite === 'none' ? 'None' : ''

  return { name, value, domain, path, expires, secure, httpOnly, sameSite }
}

function domainMatches(cookieDomain: string, requestHost: string): boolean {
  return requestHost === cookieDomain || requestHost.endsWith(`.${cookieDomain}`)
}

function pathMatches(cookiePath: string, requestPath: string): boolean {
  if (cookiePath === '/') return true
  if (requestPath === cookiePath) return true
  const prefix = cookiePath.endsWith('/') ? cookiePath : `${cookiePath}/`
  return requestPath.startsWith(prefix)
}

// ─── store ────────────────────────────────────────────────────────────────────

export const useCookieJarStore = create<CookieJarState>((set, get) => ({
  entries: [],

  capture: (responseUrl, rawSetCookies) => {
    if (!useSettingsStore.getState().settings.requests.sendCookiesAutomatically) return
    const ownerTabId = useTabsStore.getState().activeTabId ?? undefined
    // SECURITY(F-553777e4f2): a Secure cookie must never be planted, replaced or
    // deleted by a plain-HTTP response — a network attacker could otherwise
    // strip the Secure flag or fixate a session cookie.
    const https = isHttps(responseUrl)
    const incoming = rawSetCookies
      .flatMap((h) => {
        // Some backends join multiple Set-Cookie values with \n
        return h.includes('\n') ? h.split('\n') : [h]
      })
      .map((h) => parseSetCookie(h.trim(), responseUrl))
      .filter((e): e is JarEntry => e !== null && (!e.secure || https))
      .map((e) => ({ ...e, ownerTabId }))
    if (!incoming.length) return
    // Bound the jar: a chatty backend must not grow the session store without limit.
    const MAX_JAR_ENTRIES = 5000

    set((s) => {
      const next = [...s.entries]
      for (const entry of incoming) {
        const idx = next.findIndex((e) => e.domain === entry.domain && e.path === entry.path && e.name === entry.name)
        // A non-HTTPS response must not touch an existing Secure cookie.
        if (idx >= 0 && next[idx].secure && !https) continue
        // Expired max-age=0 means delete
        if (entry.expires !== undefined && entry.expires <= Date.now()) {
          if (idx >= 0) next.splice(idx, 1)
          continue
        }
        if (idx >= 0) next[idx] = entry
        else next.push(entry)
      }
      // Evict the oldest entries beyond the cap (array order is insertion order).
      if (next.length > MAX_JAR_ENTRIES) next.splice(0, next.length - MAX_JAR_ENTRIES)
      return { entries: next }
    })
  },

  getCookiesForUrl: (url) => {
    const reqSettings = useSettingsStore.getState().settings.requests
    if (!reqSettings.sendCookiesAutomatically) return []
    const host = getHostname(url)
    if (!host) return []
    const reqPath = getPathname(url)
    const https = isHttps(url)
    const now = Date.now()
    // When cookies are not preserved between tabs, only replay cookies captured
    // by the active tab (legacy cookies without an owner stay shared).
    const activeTabId = useTabsStore.getState().activeTabId
    const isolateByTab = reqSettings.preserveCookiesBetweenTabs === false
    return get().entries.filter((e) => {
      if (isolateByTab && e.ownerTabId !== undefined && e.ownerTabId !== activeTabId) return false
      if (e.expires !== undefined && e.expires < now) return false
      if (e.secure && !https) return false
      if (!domainMatches(e.domain, host)) return false
      if (!pathMatches(e.path, reqPath)) return false
      return true
    })
  },

  deleteCookie: (domain, name) => {
    set((s) => ({ entries: s.entries.filter((e) => !(e.domain === domain && e.name === name)) }))
  },

  clearAll: () => set({ entries: [] }),

  clearDomain: (domain) => {
    set((s) => ({ entries: s.entries.filter((e) => e.domain !== domain) }))
  },
}))
