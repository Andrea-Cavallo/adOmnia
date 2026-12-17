import raw from '../../../../internal/loadtest/presets.json?raw'
import type { LoadTestGates, LoadTestWorkload } from '@/lib/loadtest-api'

/** A built-in workload with its gates. Same file the engine embeds and the MCP tools offer. */
export interface LoadPreset {
  id: string
  name: string
  description: string
  workload: LoadTestWorkload
  gates?: LoadTestGates
}

export const LOAD_PRESETS: readonly LoadPreset[] = JSON.parse(raw) as LoadPreset[]

const time = (seconds: number) => (seconds >= 120 ? `${Math.round(seconds / 60)} min` : `${seconds} s`)

/** One line for the plan summary: stages as "label: target over time", or the flat workload. */
export function workloadSummary(workload: LoadTestWorkload): string {
  const stages = workload.stages ?? []
  if (stages.length > 0) {
    const unit = workload.executor === 'arrival-rate' ? ' req/s' : ' users'
    const total = stages.reduce((sum, stage) => sum + stage.durationS, 0)
    const steps = stages.map((stage) => `${stage.label ? `${stage.label}: ` : ''}${stage.targetRps || stage.targetVUs}${unit} for ${time(stage.durationS)}${stage.unmeasured ? ' (not measured)' : ''}`)
    return `${steps.join(' → ')}. About ${time(total)} in total.`
  }
  if (workload.executor === 'arrival-rate') return `${workload.rps} req/s for ${time(workload.durationS ?? 0)}, up to ${workload.maxVUs} users.`
  if (workload.iterations) return `${workload.iterations} requests across ${workload.vus} user${workload.vus === 1 ? '' : 's'}.`
  return `${workload.vus} users for ${time(workload.durationS ?? 0)}.`
}
