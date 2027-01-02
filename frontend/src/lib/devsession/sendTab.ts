import { create } from 'zustand'
import { executeRequest } from '@/lib/executeRequest'
import { validateRequestParams } from '@/lib/requestParamValidation'
import { uid, type EnvVariable, type RequestItem } from '@/lib/types'
import { useDevSessionStore } from '@/stores/devSession'
import { useEnvironmentsStore } from '@/stores/environments'
import { useTabsStore } from '@/stores/tabs'
import { prepareDebugRequest } from './debugRequest'
import { finishLiveSend, prepareLiveSend } from './liveRequest'

export function applyEnvironmentMutations(variables: EnvVariable[], mutations: Record<string, string | null>): EnvVariable[] {
  let next = [...variables]
  for (const [key, value] of Object.entries(mutations)) {
    if (!key) continue
    if (value === null) {
      next = next.filter((v) => v.key !== key)
      continue
    }
    const idx = next.findIndex((v) => v.key === key)
    if (idx >= 0) next[idx] = { ...next[idx], value, enabled: true }
    else next.push({ id: uid(), key, value, enabled: true, type: 'text' })
  }
  return next
}

/**
 * Sends the request of a tab and stores its response there, whether or not the API workspace is on
 * screen. Requests to a live service are registered with its session (correlation id, breakpoints).
 */
export async function sendTabRequest(tabId: string, request: RequestItem, signal: AbortSignal, liveSessionId?: string): Promise<void> {
  const tabs = useTabsStore.getState()
  const { environments, activeEnvId, getResolvedVars, updateVariables } = useEnvironmentsStore.getState()
  tabs.setLoading(tabId, true)
  const live = await prepareLiveSend(tabId, request, getResolvedVars(), liveSessionId)
  const environment = environments.find((env) => env.id === activeEnvId) ?? null
  const result = await executeRequest(live.request, live.vars, { signal, recordingEnvironment: environment })
  void finishLiveSend(live, result.response)
  if (environment && Object.keys(result.mutations).length > 0) {
    updateVariables(environment.id, applyEnvironmentMutations(environment.variables, result.mutations))
  }
  tabs.setResponse(tabId, result.response)
}

/** The request followed by the small card over Code Studio; null when the card is closed. */
export const useDebugPopup = create<{ tabId: string | null }>(() => ({ tabId: null }))

/** Debug Request without leaving the code: the service starts under Delve and a small card follows the request. */
export async function debugTabInPopup(tabId: string): Promise<void> {
  const tab = useTabsStore.getState().tabs.find((item) => item.id === tabId)
  if (!tab || tab.loading) return
  useDebugPopup.setState({ tabId })
  const { setProgress } = useDevSessionStore.getState()
  const controller = new AbortController()
  const onCancel = (event: Event) => { if ((event as CustomEvent<{ tabId: string }>).detail?.tabId === tabId) controller.abort() }
  document.addEventListener('adomnia:cancel-request', onCancel)
  try {
    const issues = validateRequestParams(tab.request)
    if (issues.length > 0) throw new Error('Some parameters need a value: open the request to fill them in.')
    const prepared = await prepareDebugRequest(tabId, tab.request, useEnvironmentsStore.getState().getResolvedVars())
    setProgress(tabId, null)
    await sendTabRequest(tabId, prepared.request, controller.signal, prepared.session.id)
  } catch (error) {
    const current = useDevSessionStore.getState().progress[tabId]
    setProgress(tabId, { step: current?.step ?? 'service', message: current?.message ?? '', error: error instanceof Error ? error.message : String(error) })
    useTabsStore.getState().setLoading(tabId, false)
  } finally {
    document.removeEventListener('adomnia:cancel-request', onCancel)
  }
}
