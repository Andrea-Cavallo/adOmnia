import { describe, expect, it } from 'vitest'
import { waveAt } from './DotMatrixWave'

describe('waveAt', () => {
  it('stays in 0..1 and loops every 10 s without a visible reset', () => {
    for (const [x, y, t] of [[0, 0, 0], [120, 40, 3.3], [600, 200, 9.9]]) {
      const lit = waveAt(x, y, t)
      expect(lit).toBeGreaterThanOrEqual(0)
      expect(lit).toBeLessThanOrEqual(1)
      expect(waveAt(x, y, t + 10)).toBeCloseTo(lit, 6)
    }
  })

  it('is a narrow band: most of the matrix rests dim', () => {
    const samples = Array.from({ length: 64 }, (_, i) => waveAt(i * 10, 0, 0))
    expect(samples.filter((v) => v > 0.5).length).toBeLessThan(samples.length / 3)
  })
})
