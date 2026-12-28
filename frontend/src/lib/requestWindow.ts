import { EventsOn } from '@/wailsjs/runtime/runtime'
import { DetachRequest } from '@/wailsjs/go/main/App'
import { useTabsStore, type TabViewState } from '@/stores/tabs'
import { useEnvironmentsStore } from '@/stores/environments'
import type { Tab } from '@/lib/types'

export type RequestWindowSession = {
  tabId: string
  snapshot: string
}

export type RequestWindowSnapshot = {
  tab: Tab
  viewState?: TabViewState
  environmentId?: string | null
}

export async function detachApiTab(tabId: string, compact: boolean, fallback = 'API Request') {
  const tabs = useTabsStore.getState()
  const tab = tabs.tabs.find(item => item.id === tabId)
  if (!tab) throw new Error('Request tab was closed')
  const snapshot = JSON.stringify({
    tab, compact, viewState: tabs.getViewState(tabId),
    environmentId: useEnvironmentsStore.getState().activeEnvId,
  })
  tabs.setDetached(tabId, true)
  try {
    await DetachRequest(tabId, snapshot, tab.request.name || tab.request.url || fallback)
  } catch (error) {
    if (!tabs.detachedTabIds[tabId]) tabs.setDetached(tabId, false)
    throw error
  }
}

// The API workspace may never mount when a route is opened from Code Studio.
export function listenForRequestWindows() {
  function apply(value: unknown, attached: boolean) {
    const session = value as RequestWindowSession
    if (!session?.tabId || typeof session.snapshot !== 'string') return
    const tabs = useTabsStore.getState()
    try {
      const snapshot = JSON.parse(session.snapshot) as RequestWindowSnapshot
      if (snapshot?.tab?.id !== session.tabId) return
      tabs.replaceTabSnapshot(snapshot.tab, snapshot.viewState)
      if (attached) {
        if ('environmentId' in snapshot) useEnvironmentsStore.getState().setActiveEnv(snapshot.environmentId ?? null)
        tabs.setActiveTab(session.tabId)
      }
    } catch {
      // Ignore malformed snapshots without stranding a closed window's tab.
    } finally {
      if (attached) tabs.setDetached(session.tabId, false)
    }
  }
  const updated = EventsOn('request-window:updated', value => apply(value, false))
  const attached = EventsOn('request-window:attached', value => apply(value, true))
  return () => { updated(); attached() }
}
