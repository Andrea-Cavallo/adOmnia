import type { LoadTestWorkload } from '@/lib/loadtest-api'

export type LoadMode = 'burst' | 'gap' | 'load' | 'rate'

export interface LoadInputs {
  concurrency: number
  totalReqs: number
  durationS: number
  useDuration: boolean
  warmupReqs: number
  rampUpS: number
  thinkTimeMs: number
  burst: number
  gapRequests: number
  gapMs: number
  rps: number
  maxVUs: number
}

/** Engine limits (internal/loadtest/scenario.go). */
export const MAX_VUS = 2000
export const MAX_PROBE = 2000
export const MAX_RPS = 100_000
const MAX_DURATION_S = 24 * 60 * 60

const clamp = (n: number, min: number, max: number) => Math.max(min, Math.min(max, Math.round(Number.isFinite(n) ? n : min)))

export function validateLoadInputs(mode: LoadMode, input: LoadInputs): string | undefined {
  const fields: Array<[string, number, number, number, boolean?]> = []
  if (mode === 'burst') fields.push(['Parallel requests', input.burst, 1, MAX_PROBE, true])
  if (mode === 'gap') fields.push(['Requests', input.gapRequests, 2, 50, true], ['Gap (ms)', input.gapMs, 0, 60000, true])
  if (mode === 'load') {
    fields.push(['Virtual users', input.concurrency, 1, MAX_VUS, true], ['Think time (ms)', input.thinkTimeMs, 0, 60000, true])
    if (input.useDuration) fields.push(['Duration (s)', input.durationS, 1, MAX_DURATION_S, true], ['Ramp-up (s)', input.rampUpS, 0, MAX_DURATION_S, true])
    else fields.push(['Requests', input.totalReqs, 1, 10_000_000, true])
    if (!(input.useDuration && input.rampUpS > 0)) fields.push(['Warm-up requests', input.warmupReqs, 0, 100000, true])
  }
  if (mode === 'rate') fields.push(['Requests/s', input.rps, 0.1, MAX_RPS], ['Max VUs', input.maxVUs, 1, MAX_VUS, true], ['Duration (s)', input.durationS, 1, MAX_DURATION_S, true], ['Ramp-up (s)', input.rampUpS, 0, MAX_DURATION_S, true])
  for (const [name, value, min, max, integer] of fields) {
    if (!Number.isFinite(value) || value < min || value > max || (integer && !Number.isInteger(value))) return `${name} must be ${integer ? 'a whole number' : 'a number'} between ${min.toLocaleString()} and ${max.toLocaleString()}.`
  }
}

/**
 * The engine workload for each drawer mode. Burst/gap are probes: every request is measured.
 * Load is the closed model: VUs repeat the request for N iterations or for a duration, with
 * an optional ramp-up (a first stage from 0 to the target VUs) and think time.
 */
export function buildLoadPlan(mode: LoadMode, input: LoadInputs): LoadTestWorkload {
  if (mode === 'burst') return { executor: 'probe', count: clamp(input.burst, 1, MAX_PROBE) }
  if (mode === 'gap') return { executor: 'probe', count: clamp(input.gapRequests, 2, 50), gapMs: clamp(input.gapMs, 0, 60000) }
  if (mode === 'rate') return ratePlan(input)

  const vus = clamp(input.concurrency, 1, MAX_VUS)
  const thinkTimeMs = clamp(input.thinkTimeMs, 0, 60000)
  const common = { executor: 'vus', ...(thinkTimeMs > 0 ? { thinkTimeMs } : {}) }
  if (!input.useDuration) {
    const iterations = clamp(input.totalReqs, 1, 10_000_000)
    // The warm-up must leave something to measure.
    const warmupIterations = Math.min(clamp(input.warmupReqs, 0, 100_000), iterations - 1)
    return { ...common, vus, iterations, ...(warmupIterations > 0 ? { warmupIterations } : {}) }
  }
  const durationS = clamp(input.durationS, 1, MAX_DURATION_S)
  const rampUpS = clamp(input.rampUpS, 0, MAX_DURATION_S)
  if (rampUpS === 0) {
    const warmupIterations = clamp(input.warmupReqs, 0, 100_000)
    return { ...common, vus, durationS, ...(warmupIterations > 0 ? { warmupIterations } : {}) }
  }
  // With a ramp the warm-up is the ramp itself: it is sent, not measured.
  return { ...common, stages: [{ durationS: rampUpS, targetVUs: vus, unmeasured: true }, { durationS, targetVUs: vus }] }
}

/**
 * Open model: iterations start at `rps` per second whatever the target does, from a pool of
 * up to `maxVUs`. A ramp-up is a first, unmeasured stage from 0 to the rate.
 */
function ratePlan(input: LoadInputs): LoadTestWorkload {
  const rps = Math.max(0.1, Math.min(MAX_RPS, Number.isFinite(input.rps) ? input.rps : 1))
  const maxVUs = clamp(input.maxVUs, 1, MAX_VUS)
  const durationS = clamp(input.durationS, 1, MAX_DURATION_S)
  const rampUpS = clamp(input.rampUpS, 0, MAX_DURATION_S)
  if (rampUpS === 0) return { executor: 'arrival-rate', rps, durationS, maxVUs }
  return { executor: 'arrival-rate', maxVUs, stages: [{ durationS: rampUpS, targetRps: rps, unmeasured: true }, { durationS, targetRps: rps }] }
}
