import { useEffect, useState } from 'react'
import { findRoute, type RouteMatch } from './routeMatch'

/**
 * The handler that serves a request, from the Developer Context of one project:
 * the one of the live service when known, otherwise the project active in Code
 * Studio. Other open projects are never searched. Loaded lazily: the API workspace never pulls Code Studio
 * into its own bundle.
 */
export function useRouteForRequest(method: string, resolvedUrl: string, liveSessionId?: string): RouteMatch | null {
  const [match, setMatch] = useState<RouteMatch | null>(null)
  useEffect(() => {
    if (!resolvedUrl) return
    let cancelled = false
    let unsubscribe = () => {}
    void Promise.all([import('@/stores/devcontext'), import('@/stores/codeStudio')]).then(([{ useDevContextStore }, { useCodeStudioStore }]) => {
      if (cancelled) return
      const scope = () => liveSessionId || useCodeStudioStore.getState().activeSessionId
      const compute = () => {
        const sessionId = scope()
        setMatch(sessionId ? findRoute(useDevContextStore.getState().snapshots, method, resolvedUrl, sessionId) : null)
      }
      const load = () => {
        const sessionId = scope()
        if (sessionId) void useDevContextStore.getState().ensure(sessionId)
        compute()
      }
      const offContext = useDevContextStore.subscribe(compute)
      const offStudio = useCodeStudioStore.subscribe((state, previous) => {
        if (state.activeSessionId !== previous.activeSessionId) load()
      })
      unsubscribe = () => { offContext(); offStudio() }
      load()
    }).catch(() => undefined)
    return () => {
      cancelled = true
      unsubscribe()
    }
  }, [method, resolvedUrl, liveSessionId])
  return resolvedUrl ? match : null
}
