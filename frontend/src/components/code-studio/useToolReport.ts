import { useCallback, useEffect, useRef, useState } from 'react'
import { runningGoIDETasks, useCodeStudioTasksStore } from '@/stores/codeStudioTasks'

type TasksState = Parameters<typeof runningGoIDETasks>[0]

/**
 * What a dialog about the tools of a project reads from the backend. It is read again when one of `tasks` ends,
 * also when the command started somewhere else. `read` and `tasks` must be stable.
 */
export function useToolReport<T>(read: (sessionId: string) => Promise<T>, tasks: ReadonlySet<string>) {
  const [sessionId, setSessionId] = useState<string | null>(null)
  const [report, setReport] = useState<T | null>(null)
  const [error, setError] = useState('')
  const request = useRef(0)

  const load = useCallback(async (id: string) => {
    const current = ++request.current
    setError('')
    try {
      const loaded = await read(id)
      if (current === request.current) setReport(loaded)
    } catch (reason) {
      if (current === request.current) setError(reason instanceof Error ? reason.message : String(reason))
    }
  }, [read])

  const open = useCallback((id: string) => {
    setSessionId(id)
    setReport(null)
    void load(id)
  }, [load])

  const close = useCallback(() => {
    request.current++
    setSessionId(null)
  }, [])

  const running = (state: TasksState) => sessionId ? runningGoIDETasks(state, sessionId).find((task) => tasks.has(task.id)) : undefined
  const busy = useCodeStudioTasksStore(running)
  useEffect(() => {
    if (!sessionId) return
    const runs = (state: TasksState) => runningGoIDETasks(state, sessionId).some((task) => tasks.has(task.id))
    return useCodeStudioTasksStore.subscribe((state, previous) => {
      if (runs(previous) && !runs(state)) void load(sessionId)
    })
  }, [sessionId, tasks, load])

  return { sessionId, report, error, busy, open, close, reload: () => { if (sessionId) void load(sessionId) } }
}
