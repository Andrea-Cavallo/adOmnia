/**
 * Lettura di un Exchange Apache Camel da una sessione di debug Java in pausa. Tutto passa da espressioni Java valutate
 * nel frame (DAP evaluate): nessuna dipendenza aggiunta al progetto, funziona con Quarkus, Spring Boot e Camel Main.
 * Le espressioni non consumano il body (niente `getBody(String.class)`, che svuoterebbe uno stream).
 */

/** Separatore delle chiavi di header/property: non compare nei nomi reali. */
export const KEY_SEPARATOR = '|~|'
/** Oltre questo numero di chiavi l'Exchange si legge comunque, ma la lista viene tagliata. */
export const MAX_KEYS = 60

const EXCHANGE_TYPE = /(^|[.$])(Default|Extended|Abstract|Pooled)?Exchange$/
const IDENTIFIER = /^[A-Za-z_$][\w$]*(\.[A-Za-z_$][\w$]*)*$/

export interface DebugVariableLike {
  name: string
  type?: string
  value: string
}

/** Le variabili del frame che sono un Exchange Camel (parametro di un Processor, di un bean, di una lambda…). */
export function exchangeVariables(variables: readonly DebugVariableLike[]): string[] {
  const names = variables
    .filter((variable) => IDENTIFIER.test(variable.name) && (EXCHANGE_TYPE.test(variable.type ?? '') || /^(Default|Extended)?Exchange@/.test(variable.value)))
    .map((variable) => variable.name)
  return [...new Set(names)]
}

export type ExchangeField = 'exchangeId' | 'routeId' | 'pattern' | 'messageId' | 'bodyType' | 'body' | 'exception'

/** Le espressioni dei campi singoli, per una variabile Exchange del frame. */
export function exchangeFieldExpressions(exchange: string): Map<ExchangeField, string> {
  const message = `${exchange}.getMessage()`
  return new Map<ExchangeField, string>([
    ['exchangeId', `${exchange}.getExchangeId()`],
    ['routeId', `String.valueOf(${exchange}.getFromRouteId())`],
    ['pattern', `String.valueOf(${exchange}.getPattern())`],
    ['messageId', `String.valueOf(${message}.getMessageId())`],
    ['bodyType', `${message}.getBody() == null ? "null" : ${message}.getBody().getClass().getName()`],
    ['body', `String.valueOf(${message}.getBody())`],
    ['exception', `${exchange}.getException() == null ? "" : String.valueOf(${exchange}.getException())`],
  ])
}

export type ExchangeMap = 'headers' | 'properties' | 'variables'

/** La mappa di un Exchange: header del messaggio, property dell'exchange, variable (Camel 4.4+). */
export function exchangeMapExpression(exchange: string, map: ExchangeMap): string {
  if (map === 'headers') return `${exchange}.getMessage().getHeaders()`
  if (map === 'properties') return `${exchange}.getProperties()`
  return `${exchange}.getVariables()`
}

/** Le chiavi della mappa in una sola valutazione, senza lambda (non tutti i debugger Java le valutano). */
export function mapKeysExpression(mapExpression: string): string {
  return `String.join("${KEY_SEPARATOR}", ${mapExpression}.keySet())`
}

/** Il valore di una chiave della mappa, come testo. */
export function mapValueExpression(mapExpression: string, key: string): string {
  return `String.valueOf(${mapExpression}.get(${javaStringLiteral(key)}))`
}

export function javaStringLiteral(value: string): string {
  return `"${value.replace(/\\/g, '\\\\').replace(/"/g, '\\"').replace(/\n/g, '\\n').replace(/\r/g, '\\r')}"`
}

/** Il debugger Java restituisce le stringhe tra virgolette ed escapate: si torna al testo. */
export function javaStringValue(result: string): string {
  const trimmed = result.trim()
  if (trimmed.length < 2 || !trimmed.startsWith('"') || !trimmed.endsWith('"')) return trimmed
  return trimmed.slice(1, -1).replace(/\\(u[0-9a-fA-F]{4}|.)/g, (_match, escape: string) => {
    if (escape.length === 5) return String.fromCharCode(Number.parseInt(escape.slice(1), 16))
    return ({ n: '\n', r: '\r', t: '\t' } as Record<string, string>)[escape] ?? escape
  })
}

export function splitKeys(result: string): { keys: string[]; truncated: boolean } {
  const text = javaStringValue(result)
  const keys = text ? text.split(KEY_SEPARATOR) : []
  return { keys: keys.slice(0, MAX_KEYS), truncated: keys.length > MAX_KEYS }
}

const SENSITIVE = /(authorization|cookie|token|secret|password|passwd|pwd|api[-_]?key|credential|private[-_]?key|session)/i

/** Header e property con segreti: valore oscurato finché l'utente non lo chiede (AC-15). */
export function isSensitiveKey(key: string): boolean {
  return SENSITIVE.test(key)
}

export type BodyFormat = 'json' | 'xml' | 'text'

/** Il body come lo si legge meglio: JSON indentato, XML e testo così come sono. */
export function formatBody(body: string): { format: BodyFormat; text: string } {
  const trimmed = body.trim()
  if ((trimmed.startsWith('{') && trimmed.endsWith('}')) || (trimmed.startsWith('[') && trimmed.endsWith(']'))) {
    try {
      return { format: 'json', text: JSON.stringify(JSON.parse(trimmed), null, 2) }
    } catch {
      // un Map.toString() o un array Java: si mostra com'è
    }
  }
  if (trimmed.startsWith('<') && trimmed.endsWith('>')) return { format: 'xml', text: trimmed }
  return { format: 'text', text: body }
}
