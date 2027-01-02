import { Suspense, lazy, useCallback, useState } from 'react'
import { useCodeStudioStore } from '@/stores/codeStudio'
import { useCodeStudioLspStore } from '@/stores/codeStudioLsp'
import { useCodeStudioLowResources } from '@/stores/codeStudioLowResources'
import { isBloodRun } from './codeStudioBloodTargets'

const CodeStudioBloodOverlay = lazy(() => import('./CodeStudioBloodOverlay').then((m) => ({ default: m.CodeStudioBloodOverlay })))

/** While a Blood program of this project runs, the IDE bleeds, unless the effect is off in the Blood menu. Stop, or the end of the program, drains it. */
export function CodeStudioBloodRun({ sessionId }: { sessionId: string }) {
  const running = useCodeStudioStore((state) => {
    const project = state.sessions.find((session) => session.id === sessionId)?.project
    return state.executions.some((execution) => execution.sessionId === sessionId && execution.status === 'running' && isBloodRun(execution, project))
  })
  const lowResources = useCodeStudioLowResources((state) => state.restore !== null)
  const enabled = useCodeStudioLspStore((state) => state.preferences.bloodEffect)
  const bleeding = running && enabled && !lowResources
  const [visible, setVisible] = useState(false)
  if (bleeding && !visible) setVisible(true) // stays mounted after Stop, until the blood has drained
  const onDrained = useCallback(() => setVisible(false), [])
  return visible ? <Suspense fallback={null}><CodeStudioBloodOverlay bleeding={bleeding} onDrained={onDrained} /></Suspense> : null
}
