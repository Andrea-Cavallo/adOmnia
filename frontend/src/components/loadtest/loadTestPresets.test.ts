import { describe, expect, it } from 'vitest'
import { LOAD_PRESETS, workloadSummary } from './loadTestPresets'

describe('load test presets', () => {
  it('ships the six JMeter-style plans with gates', () => {
    expect(LOAD_PRESETS.map((preset) => preset.id)).toEqual(['smoke', 'load', 'stress', 'spike', 'soak', 'breakpoint'])
    for (const preset of LOAD_PRESETS) expect(preset.gates).toBeTruthy()
  })

  it('summarises stages and flat workloads', () => {
    const stress = LOAD_PRESETS.find((preset) => preset.id === 'stress')!
    expect(workloadSummary(stress.workload)).toContain('200 users for 90 s')
    expect(workloadSummary(LOAD_PRESETS[0].workload)).toBe('10 requests across 1 user.')
    expect(workloadSummary(LOAD_PRESETS.find((preset) => preset.id === 'breakpoint')!.workload)).toContain('1000 req/s for 10 min')
  })
})
