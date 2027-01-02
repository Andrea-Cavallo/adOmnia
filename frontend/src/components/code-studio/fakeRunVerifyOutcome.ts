/** Dal risultato del backend al verdetto da mostrare. */
import type { GoIDEVerifyResult } from '@/lib/code-studio-debug-api'
import type { FakeRunTrace } from '@/lib/code-studio/fakeRunTypes'
import type { Verdict } from './FakeRunVerdict'

const panicText = (message: string) => `panic: ${message}`

function verdictRows({ outcome, values, panic: realPanic }: GoIDEVerifyResult, { returns, panic }: FakeRunTrace): Verdict['rows'] {
  // Due panic: conta l'esito, non il messaggio, che può essere vuoto e non si confronta.
  if (realPanic || (panic === null ? outcome === 'different' && values.length === 0 : outcome === 'matches')) {
    return [{ label: 'Result', simulated: panic === null ? returns.join(', ') || 'Returns normally' : panicText(panic), real: panicText(realPanic), matches: panic === null ? false : null }]
  }
  if (panic !== null && outcome === 'different') {
    return [{ label: 'Result', simulated: panicText(panic), real: values.map(({ text }) => text).join(', ') || 'Returned normally', matches: false }]
  }
  return values.map(({ type, text, expected, matches, rounded }, index) => ({
    label: values.length > 1 ? `Return ${index + 1}` : 'Return', type, simulated: expected || 'Unknown', real: text, matches, rounded,
  }))
}

/** I testi del backend cominciano in minuscolo e scrivono "30s", "5m0s". */
export const readable = (text: string): string => text
  .replace(/^stopped after (\d+)(?:s|m0s)\b/, (match, amount: string) => `stopped after ${amount} ${match.endsWith('m0s') ? 'min' : 's'}`)
  .replace(/^(?:stopped|returned|the)\b/, (word) => word[0].toUpperCase() + word.slice(1))

function verdictNote(result: GoIDEVerifyResult, { panic }: FakeRunTrace): string | null {
  if (result.error) return readable(result.error)
  if (panic !== null && result.outcome === 'matches') return 'Both end in a panic. The two messages are not compared.'
  if (result.outcome === 'not-comparable') return 'At least one value could not be compared.'
  return null
}

export function verdictOf(result: GoIDEVerifyResult, trace: FakeRunTrace): Verdict {
  return {
    // Un esito che non si conosce non è un confronto riuscito.
    outcome: result.outcome === 'matches' || result.outcome === 'different' ? result.outcome : 'not-comparable',
    rows: verdictRows(result, trace),
    note: verdictNote(result, trace),
    location: result.errorPath ? { path: result.errorPath, line: Math.max(1, result.errorLine) } : null,
    output: result.output,
  }
}
