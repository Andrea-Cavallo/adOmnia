// Colori per livello nella console Run: i log di Go (log, slog, zap, zerolog, logrus) quasi mai
// emettono ANSI e il pacchetto log scrive su stderr, quindi lo stream da solo non dice se è un errore.

export type ConsoleLogLevel = 'error' | 'warn' | 'info' | 'debug' | 'success'

const LEVEL_WORDS: Array<[RegExp, ConsoleLogLevel]> = [
  [/^(?:fatal|panic|dpanic|crit(?:ical)?|err(?:or|o)?|severe|alert|emerg(?:ency)?)$/i, 'error'],
  [/^(?:warn(?:ing)?|wrn)$/i, 'warn'],
  [/^(?:info|inf|notice)$/i, 'info'],
  [/^(?:debug|dbg|trace|trc)$/i, 'debug'],
]

function levelOf(word: string): ConsoleLogLevel | null {
  for (const [pattern, level] of LEVEL_WORDS) if (pattern.test(word)) return level
  return null
}

// JSON (slog, zap, zerolog) e logfmt: "level":"ERROR", level=warn, severity=info.
const FIELD_LEVEL = /(?:"(?:level|lvl|severity)"\s*:\s*"|\b(?:level|lvl|severity)=)"?([A-Za-z]+)/
// Token di testo: [ERROR], ERROR:, <INFO>, oppure la parola isolata nelle prime colonne (zap console, logrus).
const TOKEN_LEVEL = /(?:^|[\s[(<|])(FATAL|PANIC|DPANIC|CRITICAL|CRIT|ERROR|ERRO|ERR|WARNING|WARN|WRN|INFO|INF|NOTICE|DEBUG|DBG|TRACE|TRC)(?=$|[\s\]):>|,[])/i

/** Livello di una riga di log, oppure null se la riga non ne dichiara uno. */
export function consoleLogLevel(text: string): ConsoleLogLevel | null {
  const trimmed = text.trimStart()
  if (/^(?:panic:|fatal error:|--- FAIL|FAIL\b|goroutine \d+ \[)/.test(trimmed)) return 'error'
  if (/^(?:--- PASS|PASS$|ok\s)/.test(trimmed)) return 'success'
  const field = FIELD_LEVEL.exec(text)
  if (field) return levelOf(field[1])
  const mongo = mongoLogLevel(text)
  if (mongo) return mongo
  // Solo nell'intestazione della riga: "connection error" nel messaggio non fa di un INFO un errore.
  const token = TOKEN_LEVEL.exec(text.slice(0, 48))
  return token ? levelOf(token[1]) : null
}

// Data/ora in testa alla riga: 2026/10/02 08:41:35, 2026-10-02T08:41:35.123Z, 08:41:35.123.
const TIMESTAMP = /^(\d{4}[-/]\d{2}[-/]\d{2}[T ]\d{2}:\d{2}:\d{2}(?:[.,]\d+)?(?:Z|[+-]\d{2}:?\d{2})?|\d{2}:\d{2}:\d{2}(?:[.,]\d+)?)/
// Prefisso di docker compose: "mongo-1   | ".
const SOURCE = /^([\w.-]+\s*\|\s?)/
// Spring/Logback/Log4j dopo il livello: " 12345 --- [app] [  main] c.e.Logger   : ".
const JAVA_HEADER = /^(\s+(?:\d+\s+---\s+)?(?:\[[^\]]*\]+\s*)*)(\S+\s*:\s)/
// MongoDB: "s":"I" (I, W, E, F, D1…D5).
const MONGO_LEVEL = /"s"\s*:\s*"([IWEFD])\d?"/
const MONGO_LEVELS: Record<string, ConsoleLogLevel> = { I: 'info', W: 'warn', E: 'error', F: 'error', D: 'debug' }
const JSON_TOKEN = /("(?:[^"\\]|\\.)*")(\s*:)?|(-?\d+(?:\.\d+)?(?:[eE][+-]?\d+)?)|\b(true|false|null)\b/g

export type ConsoleSegmentKind = 'source' | 'timestamp' | 'level' | 'thread' | 'logger' | 'text' | 'json-key' | 'json-string' | 'json-number' | 'json-literal'

export interface ConsoleSegment {
  text: string
  kind: ConsoleSegmentKind
}

/** Livello dei log MongoDB ("s":"W"), che non usano le parole standard. */
export function mongoLogLevel(text: string): ConsoleLogLevel | null {
  const match = MONGO_LEVEL.exec(text)
  return match ? MONGO_LEVELS[match[1]] : null
}

function jsonSegments(text: string): ConsoleSegment[] {
  const segments: ConsoleSegment[] = []
  let index = 0
  for (const match of text.matchAll(JSON_TOKEN)) {
    const offset = match.index ?? 0
    if (offset > index) segments.push({ text: text.slice(index, offset), kind: 'text' })
    if (match[1] && match[2]) segments.push({ text: match[1], kind: 'json-key' }, { text: match[2], kind: 'text' })
    else if (match[1]) segments.push({ text: match[1], kind: 'json-string' })
    else segments.push({ text: match[0], kind: match[3] ? 'json-number' : 'json-literal' })
    index = offset + match[0].length
  }
  if (index < text.length) segments.push({ text: text.slice(index), kind: 'text' })
  return segments
}

/**
 * Divide la riga in intestazione (prefisso docker compose, timestamp, livello, thread, logger)
 * e messaggio; un messaggio JSON viene colorato per chiavi e valori.
 */
export function consoleSegments(text: string): ConsoleSegment[] {
  const segments: ConsoleSegment[] = []
  let rest = text
  const take = (length: number, kind: ConsoleSegmentKind) => {
    segments.push({ text: rest.slice(0, length), kind })
    rest = rest.slice(length)
  }
  const source = SOURCE.exec(rest)
  if (source) take(source[1].length, 'source')
  const stamp = TIMESTAMP.exec(rest)
  if (stamp) take(stamp[1].length, 'timestamp')
  const token = TOKEN_LEVEL.exec(rest.slice(0, 32))
  if (token && levelOf(token[1])) {
    const start = token.index + token[0].length - token[1].length
    if (start > 0) take(start, 'text')
    take(token[1].length, 'level')
    const java = JAVA_HEADER.exec(rest)
    if (java) {
      if (java[1]) take(java[1].length, 'thread')
      take(java[2].length, 'logger')
    }
  }
  if (rest.trimStart().startsWith('{')) segments.push(...jsonSegments(rest))
  else if (rest) segments.push({ text: rest, kind: 'text' })
  return segments
}

const HEADER_KINDS = new Set<ConsoleSegmentKind>(['source', 'timestamp', 'level', 'thread', 'logger'])

/** Colonne dell'intestazione (fino all'ultimo pezzo di header), per allineare le righe a capo sotto il messaggio. */
export function consoleHeaderWidth(segments: ConsoleSegment[]): number {
  let width = 0
  let header = 0
  for (const segment of segments) {
    width += segment.text.length
    if (HEADER_KINDS.has(segment.kind)) header = width
  }
  return header
}
