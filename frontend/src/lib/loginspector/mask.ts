import type { LogEvent } from './types'

export const REDACTED = '[redacted]'

/** Substrings that mark a field name as sensitive (case-insensitive). */
export const DEFAULT_SENSITIVE_FIELDS = [
  'authorization', 'token', 'password', 'passwd', 'secret', 'cookie',
  'apikey', 'api_key', 'api-key', 'credential', 'private_key', 'privatekey',
  'session', 'fiscalcode', 'fiscal_code', 'codice_fiscale', 'iban', 'dean',
  'pan', 'card_number', 'phone', 'telephone', 'mobile', 'telefono',
]

const BEARER_RE = /\b(bearer|basic)\s+[A-Za-z0-9._~+/=-]+/gi
// Candidate `key:` / `key=` pairs; the value is scanned separately so a
// non-sensitive key never swallows a nested sensitive pair.
const KEY_RE = /(["']?)([A-Za-z_][\w.-]*)\1(\s*[:=]\s*)/g
const QUOTED_VALUE_RE = /^"([^"]*)"|^'([^']*)'/
const BARE_VALUE_RE = /^[^\s,;}&{"'\[]+/

function isSensitiveKey(key: string, terms: string[]): boolean {
  const lower = key.toLowerCase()
  return terms.some((term) => term && lower.includes(term))
}

/**
 * Key check for free text (F-76e9ba3ad3): a term matches as a whole
 * `/[^a-z0-9]+/`-separated segment of the key, or — for terms of at least 4
 * characters — anywhere inside the normalized key. Short terms such as `pan`
 * only match as a whole segment so ordinary words (`company`, `panel`) are
 * not redacted.
 */
function isSensitiveTextKey(key: string): boolean {
  const lower = key.toLowerCase()
  const normalized = lower.replace(/[^a-z0-9]/g, '')
  const segments = lower.split(/[^a-z0-9]+/)
  return DEFAULT_SENSITIVE_FIELDS.some((term) => {
    if (!term) return false
    if (segments.includes(term)) return true
    const flat = term.replace(/[^a-z0-9]/g, '')
    return flat.length >= 4 && normalized.includes(flat)
  })
}

/** Redact values whose key looks sensitive. Returns new values; never mutates. */
export function maskJsonValue(value: unknown, terms: string[], keyIsSensitive = false): unknown {
  if (keyIsSensitive && (value === null || typeof value !== 'object')) return REDACTED
  if (Array.isArray(value)) return value.map((item) => maskJsonValue(item, terms, keyIsSensitive))
  if (value && typeof value === 'object') {
    const out: Record<string, unknown> = {}
    for (const [key, child] of Object.entries(value as Record<string, unknown>)) {
      out[key] = maskJsonValue(child, terms, keyIsSensitive || isSensitiveKey(key, terms))
    }
    return out
  }
  if (typeof value === 'string') return maskText(value)
  return value
}

/** Redact secrets embedded in free text (`Bearer …`, `password=…`, `"token":"…"`). */
export function maskText(text: string): string {
  if (!text) return text
  const bearerMasked = text.replace(BEARER_RE, (_match, scheme: string) => `${scheme} ${REDACTED}`)
  let out = ''
  let cursor = 0
  KEY_RE.lastIndex = 0
  let match: RegExpExecArray | null
  while ((match = KEY_RE.exec(bearerMasked)) !== null) {
    if (!isSensitiveTextKey(match[2])) continue
    const valueStart = match.index + match[0].length
    const rest = bearerMasked.slice(valueStart)
    const quoted = QUOTED_VALUE_RE.exec(rest)
    const bare = quoted ? null : BARE_VALUE_RE.exec(rest)
    // No scalar value (object/array/empty): leave the pair untouched.
    if (!quoted && !bare) continue
    const valueEnd = valueStart + (quoted ? quoted[0].length : bare![0].length)
    const quote = quoted ? quoted[0][0] : ''
    out += bearerMasked.slice(cursor, valueStart) + quote + REDACTED + quote
    cursor = valueEnd
    KEY_RE.lastIndex = valueEnd
  }
  return out + bearerMasked.slice(cursor)
}

/**
 * Produce a masked copy of a parsed batch. The original events stay intact so
 * masking can be toggled off without re-importing.
 *
 * SECURITY(F-52fce370e8): prima venivano mascherati solo message/raw/stack/json/
 * extra/decoded. Campi come prefix (testo libero prima del JSON), parseError
 * (messaggio di errore che può contenere snippet dell'input), tsRaw, levelRaw e
 * normalizedRequestBody/normalizedResponseBody passavano verbatim nel bundle
 * "redacted" esportato, leakando credenziali.
 */
export function maskEvents(events: LogEvent[], extraFields: string[] = []): LogEvent[] {
  const terms = [...DEFAULT_SENSITIVE_FIELDS, ...extraFields.map((f) => f.trim().toLowerCase())].filter(Boolean)
  return events.map((event) => ({
    ...event,
    message: maskText(event.message),
    raw: maskText(event.raw),
    stack: maskText(event.stack),
    prefix: event.prefix ? maskText(event.prefix) : event.prefix,
    parseError: event.parseError ? maskText(event.parseError) : event.parseError,
    tsRaw: event.tsRaw ? maskText(event.tsRaw) : event.tsRaw,
    levelRaw: event.levelRaw ? maskText(event.levelRaw) : event.levelRaw,
    normalizedRequestBody: event.normalizedRequestBody ? maskJsonValue(event.normalizedRequestBody, terms) : event.normalizedRequestBody,
    normalizedResponseBody: event.normalizedResponseBody ? maskJsonValue(event.normalizedResponseBody, terms) : event.normalizedResponseBody,
    json: event.json ? maskJsonValue(event.json, terms) : null,
    extra: maskJsonValue(event.extra, terms) as Record<string, unknown>,
    decoded: maskJsonValue(event.decoded, terms) as Record<string, unknown>,
  }))
}

/** Remove configured noisy keys from a value shown in the detail tree. */
export function hideJsonFields(value: unknown, hiddenFields: string[]): unknown {
  const hidden = new Set(hiddenFields.map((field) => field.trim().toLowerCase()).filter(Boolean))
  if (hidden.size === 0) return value
  return hideValue(value, hidden)
}

function hideValue(value: unknown, hidden: Set<string>): unknown {
  if (Array.isArray(value)) return value.map((item) => hideValue(item, hidden))
  if (!value || typeof value !== 'object') return value
  const out: Record<string, unknown> = {}
  for (const [key, child] of Object.entries(value as Record<string, unknown>)) {
    if (!hidden.has(key.toLowerCase())) out[key] = hideValue(child, hidden)
  }
  return out
}
