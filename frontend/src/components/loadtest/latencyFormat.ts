/** Latenza leggibile senza appiattire i servizi locali: µs sotto 1 ms, due decimali sotto 10 ms, uno sopra. */
export function formatLatency(ms: number): string {
  if (!Number.isFinite(ms)) return '—'
  if (ms < 1) return `${Math.round(ms * 1000)} µs`
  return `${ms.toFixed(ms < 10 ? 2 : 1)} ms`
}
