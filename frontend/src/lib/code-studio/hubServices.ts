/** The project's services the Hub shows as running: Code Studio Run/Debug executions mapped to their unit. */

export interface HubServiceUnit { root: string; name?: string }
export interface HubServiceExecution { sessionId: string; kind: string; status: string; workingDirectory: string; command: string }

export interface HubServices {
  /** Names of the running services, one per unit (or per command outside every unit). */
  running: string[]
  /** Units of the project, or the running count when more services run than units exist. */
  total: number
}

/** Long-running kinds: a build, a test run or `make` is not a service. */
const SERVICE_KINDS = new Set(['run', 'debug', 'docker-run', 'docker-compose'])

// Windows paths: separators and case do not distinguish folders.
const normalized = (path: string) => path.replace(/\\/g, '/').replace(/\/+$/, '').toLowerCase()

function within(directory: string, root: string): boolean {
  return directory === root || directory.startsWith(root + '/')
}

const lastSegment = (path: string) => path.replace(/\\/g, '/').replace(/\/+$/, '').split('/').pop() || path

/** The unit owning a directory: the deepest root containing it, so nested units win over the project root. */
function unitOf(units: HubServiceUnit[], directory: string): HubServiceUnit | undefined {
  const target = normalized(directory)
  return units
    .filter(unit => within(target, normalized(unit.root)))
    .sort((a, b) => normalized(b.root).length - normalized(a.root).length)[0]
}

export function hubServices(units: HubServiceUnit[], executions: HubServiceExecution[], sessionId: string | null): HubServices {
  const running = new Set<string>()
  for (const execution of executions) {
    if (execution.sessionId !== sessionId || execution.status !== 'running' || !SERVICE_KINDS.has(execution.kind)) continue
    const unit = unitOf(units, execution.workingDirectory)
    running.add(unit ? unit.name || lastSegment(unit.root) : execution.command.split(' ')[0] || execution.kind)
  }
  const names = [...running]
  return { running: names, total: Math.max(units.length, names.length) }
}
