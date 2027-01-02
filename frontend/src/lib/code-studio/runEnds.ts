import { subscribeGoIDEEvents } from '@/lib/code-studio-api'

export interface RunEnds {
  stop: () => void
  /** Whether the run succeeded, or undefined while it has not ended. */
  ended: (id: string) => boolean | undefined
  /** Calls done once, now or when the run ends, and stops listening. */
  when: (id: string, done: (succeeded: boolean) => void) => void
}

/** Listens before the command starts: a quick one can end before its run id is known here. */
export function watchRunEnds(): RunEnds {
  const ended = new Map<string, boolean>()
  let wanted: { id: string; done: (succeeded: boolean) => void } | null = null
  const settle = () => {
    const succeeded = wanted ? ended.get(wanted.id) : undefined
    if (!wanted || succeeded === undefined) return
    stop()
    wanted.done(succeeded)
  }
  const stop = subscribeGoIDEEvents((event) => {
    if (event.type !== 'run.finished') return
    const finished = event.payload as { id?: string; exitCode?: number | null; status?: string }
    if (!finished.id) return
    ended.set(finished.id, runSucceeded(finished))
    settle()
  })
  return {
    stop,
    ended: (id) => ended.get(id),
    when: (id, done) => {
      wanted = { id, done }
      settle()
    },
  }
}

export function runSucceeded(execution: { exitCode?: number | null; status?: string }): boolean {
  return execution.exitCode === 0 || execution.status === 'exited'
}
