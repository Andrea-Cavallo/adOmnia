/**
 * The project's services the Hub shows as running: the live services the backend tracks (the same
 * list as the Code Studio workspace bar, already named after their module), plus Docker runs mapped
 * to their unit.
 */

export interface HubServiceUnit { root: string; name?: string }
export interface HubServiceExecution { sessionId: string; kind: string; status: string; workingDirectory: string; command: string }

export interface HubServices {
  /** Names of the running services, one per unit (or per command outside every unit). */
  running: string[]
  /** Units of the project, or the running count when more services run than units exist. */
  total: number
}

/**
 * Docker runs are not live sessions; every other long-running kind (go run, spring-boot:run,
 * uvicorn…) arrives already decided by the backend in `liveServices`.
 */
const DOCKER_KINDS = new Set(['docker-run', 'docker-compose'])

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

export function hubServices(units: HubServiceUnit[], executions: HubServiceExecution[], sessionId: string | null, liveServices: readonly string[] = []): HubServices {
  const running = new Set<string>(liveServices)
  for (const execution of executions) {
    if (execution.sessionId !== sessionId || execution.status !== 'running' || !DOCKER_KINDS.has(execution.kind)) continue
    const unit = unitOf(units, execution.workingDirectory)
    running.add(unit ? unit.name || lastSegment(unit.root) : execution.command.split(' ')[0] || execution.kind)
  }
  const names = [...running]
  return { running: names, total: Math.max(units.length, names.length) }
}
