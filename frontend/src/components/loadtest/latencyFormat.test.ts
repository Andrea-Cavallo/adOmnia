import { expect, it } from 'vitest'
import { formatLatency } from './latencyFormat'

it('keeps sub-millisecond precision', () => {
  expect(formatLatency(0.042)).toBe('42 µs')
  expect(formatLatency(0)).toBe('0 µs')
  expect(formatLatency(1.234)).toBe('1.23 ms')
  expect(formatLatency(12.34)).toBe('12.3 ms')
  expect(formatLatency(Number.NaN)).toBe('—')
})
