/** Dal risultato del backend al verdetto da mostrare. */
import type { GoIDEVerifyResult } from '@/lib/code-studio-debug-api'
import type { FakeRunTrace } from '@/lib/code-studio/fakeRunTypes'
import type { Verdict } from './FakeRunVerdict'

/** Il messaggio senza ciò che cambia da come lo si scrive: "panic: " davanti, virgolette intorno. */
const panicMessage = (text: string): string => text.trim().replace(/^panic:\s*/, '').replace(/^(["`])([\s\S]*)\1$/, '$2').trim()
/** Due panic sono lo stesso risultato solo se dicono la stessa cosa. */
const samePanic = (simulated: string, real: string): boolean => panicMessage(simulated) !== '' && panicMessage(simulated) === panicMessage(real)

const panicText = (message: string) => `panic: ${message}`

function verdictRows({ outcome, values, panic: realPanic }: GoIDEVerifyResult, { returns, panic }: FakeRunTrace): Verdict['rows'] {
  if (realPanic || (panic === null ? outcome === 'different' && values.length === 0 : outcome === 'matches')) {
    return [{ label: 'Result', simulated: panic === null ? returns.join(', ') || 'Returns normally' : panicText(panic), real: panicText(realPanic), matches: panic !== null && (samePanic(panic, realPanic) || null) }]
  }
  if (panic !== null && outcome === 'different') {
    return [{ label: 'Result', simulated: panicText(panic), real: values.map(({ text }) => text).join(', ') || 'Returned normally', matches: false }]
  }
  return values.map(({ type, text, expected, matches, rounded }, index) => ({
    label: values.length > 1 ? `Return ${index + 1}` : 'Return', type, simulated: expected || 'Unknown', real: text, matches, rounded,
  }))
}

// Solo parole comuni: il nome di una funzione o di un servizio resta com'è scritto.
const SENTENCE_START = /^(?:an?|another|cannot|choose|could|empty|files|generic|invalid|line|no|not|nothing|only|returned|stopped|temporary|the|this|too|unsaved|unsupported)\b/

/** I testi del backend cominciano in minuscolo e scrivono "30s", "5m0s". */
export const readable = (text: string): string => text
  .replace(/^stopped after (\d+)(?:s|m0s)\b/, (match, amount: string) => `stopped after ${amount} ${match.endsWith('m0s') ? 'min' : 's'}`)
  .replace(SENTENCE_START, (word) => word[0].toUpperCase() + word.slice(1))

function verdictNote(result: GoIDEVerifyResult, { panic }: FakeRunTrace): string | null {
  if (result.error) return readable(result.error)
  if (panic !== null && result.outcome === 'matches') return samePanic(panic, result.panic) ? null : 'Both end in a panic, but the messages are not the same. Compare them here.'
  if (result.outcome === 'not-comparable') return 'At least one value could not be compared.'
  return null
}

/** Un esito che non si conosce, o due panic diversi, non sono un confronto riuscito. */
function outcomeOf({ outcome, panic }: GoIDEVerifyResult, trace: FakeRunTrace): Verdict['outcome'] {
  if (outcome === 'matches') return trace.panic === null || samePanic(trace.panic, panic) ? 'matches' : 'not-comparable'
  return outcome === 'different' ? 'different' : 'not-comparable'
}

export function verdictOf(result: GoIDEVerifyResult, trace: FakeRunTrace): Verdict {
  return {
    outcome: outcomeOf(result, trace),
    rows: verdictRows(result, trace),
    note: verdictNote(result, trace),
    location: result.errorPath ? { path: result.errorPath, line: Math.max(1, result.errorLine) } : null,
    output: result.output,
  }
}
