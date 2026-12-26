import { describe, expect, it } from 'vitest'
import type { StressSample } from './flowStressStats'
import { stressCsv } from './flowStressExport'

describe('flow stress CSV security regressions', () => {
  it('neutralizes formulas in sample text before writing CSV cells', () => {
    const sample: StressSample = {
      t: 0,
      vu: 1,
      iteration: 1,
      nodeId: 'node',
      step: ' =cmd',
      status: 'success',
      httpStatus: 200,
      latencyMs: 10,
      stepMs: 12,
      bytes: 100,
      error: '\t@sum',
    }
    const csv = stressCsv([sample])
    expect(csv).toContain("' =cmd")
    expect(csv).toContain("'\t@sum")
  })
})
