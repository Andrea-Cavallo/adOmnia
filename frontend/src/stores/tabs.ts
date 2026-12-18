import { create } from 'zustand'
import type { Tab, RequestItem, RequestHistoryEntry, ResponseData, HttpMethod, ToolTabId } from '@/lib/types'
import { TOOL_TAB_LABELS } from '@/lib/types'
import { dropRedundantBodyBase64, responseWeight, trimHistoryByWeight } from '@/lib/responseMemory'
import { uid, blankRequest } from '@/lib/types'
import { debouncedSave } from '@/lib/storeSave'
import { safeStorageGet, safeStoragePut } from '@/lib/wailsStorage'
import { decodePersistedJSON } from '@/lib/persistedJson'
import { spillHistory, spillResponseMap, spillTabs } from '@/lib/responseSpill'
import { useSettingsStore } from '@/stores/settings'
import { useCollectionsStore } from '@/stores/collections'
import { recordDailyRequest } from '@/lib/dailyStats'

const BUCKET = 'tabs'
const LEGACY_KEY = 'session-v1'
const CRITICAL_KEY = 'session-v3'
const DEFERRED_KEY = 'session-v3-deferred'

type LegacyPersistedTabsState = {
  version: 1 | 2
  tabs: Tab[]
  activeTabId: string | null
  responseHistory: Array<RequestHistoryEntry | ResponseData>
}

type CriticalPersistedTabsState = {
  version: 3
  tabs: Tab[]
  activeTabId: string | null
}

type DeferredPersistedTabsState = {
  version: 1
  responses: Record<string, ResponseData>
  responseHistory: RequestHistoryEntry[]
}

type PersistedTabsState = LegacyPersistedTabsState | CriticalPersistedTabsState

export type ComposerSection = 'overview' | 'params' | 'headers' | 'auth' | 'cookies' | 'body' | 'scripts' | 'tests' | 'psd2'
export type ResponseSection = 'body' | 'headers' | 'contract' | 'assertions'
export type ResponseBodyView = 'pretty' | 'raw' | 'graph'
export type TabDropPosition = 'before' | 'after'

export interface TabViewState {
  composerSection: ComposerSection
  composerScrollTop: number
  composerContentScrollTop: Partial<Record<ComposerSection, number>>
  responseSection: ResponseSection
  responseBodyView: ResponseBodyView
  responseScrollTop: Partial<Record<ResponseSection, number>>
  responseGraphExpanded: string[]
}

interface TabsState {
  tabs: Tab[]
  activeTabId: string | null
  responseHistory: RequestHistoryEntry[]
  viewStateByTabId: Record<string, TabViewState>
  detachedTabIds: Record<string, true>
  loaded: boolean
  loadError: boolean
  deferredLoaded: boolean
  load: (rawOverride?: unknown) => Promise<void>
  loadDeferred: () => Promise<void>
  save: () => void
  activateWorkspace: (workspaceId: string) => void
  deleteWorkspaceTabs: (workspaceId: string) => void
  moveCollectionTabs: (collectionId: string, targetWorkspaceId: string) => void
  openTab: (request: RequestItem, collectionId?: string, preview?: boolean) => void
  keepTab: (id: string) => void
  closeTab: (id: string) => void
  closeRequestTabs: (requestId: string) => void
  renameRequestTabs: (requestId: string, name: string) => void
  closeTabsToRight: (id: string, scope?: (tab: Tab) => boolean) => void
  closeTabsToLeft: (id: string, scope?: (tab: Tab) => boolean) => void
  closeAllTabs: (scope?: (tab: Tab) => boolean) => void
  reorderTab: (fromId: string, toId: string, position: TabDropPosition) => void
  setActiveTab: (id: string) => void
  newTab: (method?: HttpMethod) => void
  openToolTab: (tool: ToolTabId) => void
  /** One Performance Lab tab per API: focuses the existing one or opens a new tab on a copy of the request. */
  openPerformanceTab: (request: RequestItem, collectionId?: string) => void
  duplicateTab: (id: string) => void
  togglePinned: (id: string) => void
  updateRequest: (tabId: string, request: RequestItem) => void
  setLoading: (tabId: string, loading: boolean) => void
  setResponse: (tabId: string, response: ResponseData | null) => void
  openHistoryEntry: (entryId: string) => void
  removeHistoryEntry: (entryId: string) => void
  clearResponseHistory: () => void
  markClean: (tabId: string) => void
  getViewState: (tabId: string) => TabViewState
  updateViewState: (tabId: string, patch: Partial<TabViewState>) => void
  setDetached: (tabId: string, detached: boolean) => void
  replaceTabSnapshot: (tab: Tab, viewState?: TabViewState) => void
}

/**
 * Budget della history: per numero **e** per peso. "Ultime N risposte" non protegge la memoria
 * (N body da 50 MB sono gigabyte), quindi le voci vecchie escono anche solo per byte occupati.
 */
function historyBudget(): { maxEntries: number; maxBytes: number } {
  const requests = useSettingsStore.getState().settings.requests
  return {
    maxEntries: Math.max(0, requests.maxResponseHistoryPerTab || 0),
    maxBytes: Math.max(1, requests.maxResponseHistoryMB || 16) * 1024 * 1024,
  }
}

function trimHistory(entries: RequestHistoryEntry[]): RequestHistoryEntry[] {
  return trimHistoryByWeight(entries, historyBudget(), (entry) => responseWeight(entry.response))
}

function shouldSaveResponses(): boolean {
  return useSettingsStore.getState().settings.requests.saveResponsesToHistory
}

function cleanLoadedTab(tab: Tab): Tab {
  // Early tool tabs were persisted without the request placeholder. Every tab
  // reader still relies on it, including request-only UI paths reached during
  // startup, so repair the legacy shape before exposing it to the app.
  const request = tab.request && typeof tab.request === 'object'
    ? tab.request
    : blankRequest('GET', tab.tool ? TOOL_TAB_LABELS[tab.tool] : 'Recovered Request')
  return {
    ...tab,
    request,
    workspaceId: tab.workspaceId ?? useCollectionsStore.getState().activeWorkspaceId,
    loading: false,
    // Le sessioni vecchie possono portare il doppione base64 dei body testuali: si perde in lettura.
    response: tab.response ? dropRedundantBodyBase64(tab.response) : tab.response,
  }
}

function activeWorkspaceId(): string {
  return useCollectionsStore.getState().activeWorkspaceId
}

function belongsToWorkspace(tab: Tab, workspaceId = activeWorkspaceId()): boolean {
  return (tab.workspaceId ?? workspaceId) === workspaceId
}

function canCloseTab(tab: Tab): boolean {
  return tab.pinned !== true
}

function isHistoryEntry(value: RequestHistoryEntry | ResponseData): value is RequestHistoryEntry {
  return 'response' in value
}

function cloneForHistory<T>(value: T): T {
  // Copia profonda di richiesta e risposta (body compreso: il budget per peso della history
  // è ciò che li limita, non la copia stessa).
  return structuredClone(value)
}

function normalizeHistoryEntries(history: Array<RequestHistoryEntry | ResponseData> | undefined): RequestHistoryEntry[] {
  return (history ?? []).map((item) => {
    const entry = isHistoryEntry(item) ? item : { id: uid(), recordedAt: null, response: item }
    // Le versioni vecchie portano anche il doppione base64 dei body testuali: si perde in lettura.
    return { ...entry, response: dropRedundantBodyBase64(entry.response) }
  })
}

function defaultViewState(): TabViewState {
  return {
    composerSection: 'body',
    composerScrollTop: 0,
    composerContentScrollTop: {},
    responseSection: 'body',
    responseBodyView: 'pretty',
    responseScrollTop: {},
    responseGraphExpanded: ['$'],
  }
}

function retainViewStates(
  viewStateByTabId: Record<string, TabViewState>,
  tabs: Tab[],
): Record<string, TabViewState> {
  return Object.fromEntries(
    tabs.flatMap((tab) => viewStateByTabId[tab.id] ? [[tab.id, viewStateByTabId[tab.id]]] : []),
  )
}

export function splitTabsForPersistence(
  tabs: Tab[],
  activeTabId: string | null,
  responseHistory: RequestHistoryEntry[],
): { critical: CriticalPersistedTabsState; deferred: DeferredPersistedTabsState } {
  const responses = Object.fromEntries(
    tabs.flatMap((tab) => tab.response ? [[tab.id, tab.response]] : []),
  )
  return {
    critical: {
      version: 3,
      activeTabId,
      tabs: tabs.map((tab) => tab.id === activeTabId ? tab : { ...tab, response: null }),
    },
    deferred: {
      version: 1,
      responses,
      responseHistory,
    },
  }
}

let deferredLoadPromise: Promise<void> | null = null

export const useTabsStore = create<TabsState>((set, get) => ({
  tabs: [],
  activeTabId: null,
  responseHistory: [],
  viewStateByTabId: {},
  detachedTabIds: {},
  loaded: false,
  loadError: false,
  deferredLoaded: false,

  load: async (rawOverride) => {
    try {
      let raw = rawOverride
      if (raw === undefined) {
        raw = await safeStorageGet(BUCKET, CRITICAL_KEY)
        if (!raw) raw = await safeStorageGet(BUCKET, LEGACY_KEY)
      }
      const settings = useSettingsStore.getState().settings
      if (!raw) {
        set({ loaded: true, loadError: false, deferredLoaded: true })
        return
      }
      const parsed = decodePersistedJSON<PersistedTabsState>(raw)
      const progressive = parsed.version === 3
      const restoredTabs = settings.general.restoreTabsOnStartup
        ? (parsed.tabs ?? []).map(cleanLoadedTab)
        : []
      const activeTabId = restoredTabs.some((t) => t.id === parsed.activeTabId && belongsToWorkspace(t))
        ? parsed.activeTabId
        : restoredTabs.find((tab) => belongsToWorkspace(tab))?.id ?? null
      set({
        tabs: restoredTabs,
        activeTabId,
        responseHistory: progressive
          ? []
          : trimHistory(normalizeHistoryEntries(parsed.responseHistory)),
        loaded: true,
        loadError: false,
        deferredLoaded: !progressive,
      })
      if (!progressive) get().save()
    } catch (e) {
      console.error('Failed to restore tabs:', e)
      set({ loaded: true, loadError: true, deferredLoaded: true })
    }
  },

  loadDeferred: async () => {
    if (get().deferredLoaded) return
    if (deferredLoadPromise) return deferredLoadPromise

    deferredLoadPromise = (async () => {
      try {
        const raw = await safeStorageGet(BUCKET, DEFERRED_KEY)
        if (raw) {
          const parsed = JSON.parse(raw) as DeferredPersistedTabsState
          if (parsed.version !== 1) throw new Error(`Unsupported deferred tabs version: ${parsed.version}`)
          set((state) => {
            const currentHistoryIds = new Set(state.responseHistory.map((entry) => entry.id))
            return {
              tabs: state.tabs.map((tab) => (
                tab.response === null && parsed.responses?.[tab.id]
                  ? { ...tab, response: parsed.responses[tab.id] }
                  : tab
              )),
              responseHistory: trimHistory([
                ...state.responseHistory,
                ...normalizeHistoryEntries(parsed.responseHistory)
                  .filter((entry) => !currentHistoryIds.has(entry.id)),
              ]),
              deferredLoaded: true,
            }
          })
        } else {
          set({ deferredLoaded: true })
        }
      } catch (error) {
        console.error('Failed to restore deferred tab data:', error)
        set({ deferredLoaded: true })
      } finally {
        deferredLoadPromise = null
      }
    })()
    return deferredLoadPromise
  },

  save: () => {
    const s = get()
    if (!s.loaded || s.loadError) return
    if (!s.deferredLoaded) {
      void s.loadDeferred().then(() => get().save())
      return
    }
    const { tabs, activeTabId, responseHistory } = s
    const legacyPayload: LegacyPersistedTabsState = {
      version: 2,
      tabs: useSettingsStore.getState().settings.general.restoreTabsOnStartup ? tabs.map(cleanLoadedTab) : [],
      activeTabId,
      responseHistory: trimHistory(responseHistory),
    }
    const { critical, deferred } = splitTabsForPersistence(
      legacyPayload.tabs,
      activeTabId,
      trimHistory(responseHistory),
    )
    debouncedSave('tabs', async () => {
      // Bodies above the threshold live outside the session JSON; the saved
      // response keeps a preview and a reference and loads the text on reopen.
      const [criticalTabs, legacyTabs, deferredResponses, deferredHistory, legacyHistory] = await Promise.all([
        spillTabs(critical.tabs),
        spillTabs(legacyPayload.tabs),
        spillResponseMap(deferred.responses),
        spillHistory(deferred.responseHistory),
        spillHistory(legacyPayload.responseHistory as RequestHistoryEntry[]),
      ])
      await Promise.all([
        safeStoragePut(BUCKET, CRITICAL_KEY, JSON.stringify({ ...critical, tabs: criticalTabs })),
        safeStoragePut(BUCKET, DEFERRED_KEY, JSON.stringify({ ...deferred, responses: deferredResponses, responseHistory: deferredHistory })),
        // Keep the previous payload current for downgrade compatibility.
        safeStoragePut(BUCKET, LEGACY_KEY, JSON.stringify({ ...legacyPayload, tabs: legacyTabs, responseHistory: legacyHistory })),
      ])
    })
  },

  activateWorkspace: (workspaceId) => {
    set((s) => ({
      activeTabId: s.tabs.find((tab) => belongsToWorkspace(tab, workspaceId))?.id ?? null,
    }))
    get().save()
  },

  deleteWorkspaceTabs: (workspaceId) => {
    set((s) => {
      const tabs = s.tabs.filter((tab) => tab.workspaceId !== workspaceId)
      const activeTabId = tabs.some((tab) => tab.id === s.activeTabId)
        ? s.activeTabId
        : tabs.find((tab) => belongsToWorkspace(tab))?.id ?? null
      return {
        tabs,
        activeTabId,
        viewStateByTabId: retainViewStates(s.viewStateByTabId, tabs),
      }
    })
    get().save()
  },

  moveCollectionTabs: (collectionId, targetWorkspaceId) => {
    const sourceWorkspaceId = activeWorkspaceId()
    set((s) => {
      const tabs = s.tabs.map((tab) => (
        tab.collectionId === collectionId && belongsToWorkspace(tab, sourceWorkspaceId)
          ? { ...tab, workspaceId: targetWorkspaceId }
          : tab
      ))
      const activeTabMoved = s.tabs.some((tab) => (
        tab.id === s.activeTabId &&
        tab.collectionId === collectionId &&
        belongsToWorkspace(tab, sourceWorkspaceId)
      ))
      return {
        tabs,
        activeTabId: activeTabMoved
          ? tabs.find((tab) => belongsToWorkspace(tab) && tab.collectionId !== collectionId)?.id ?? null
          : s.activeTabId,
      }
    })
    get().save()
  },

  keepTab: (id) => {
    set(s => ({ tabs: s.tabs.map(t => t.id === id ? { ...t, preview: false } : t) }))
    get().save()
  },

  openTab: (request, collectionId, preview = false) => {
    const workspaceId = activeWorkspaceId()
    const existing = get().tabs.find((t) => t.request.id === request.id && belongsToWorkspace(t, workspaceId))
    if (existing) {
      if (!preview) get().keepTab(existing.id)
      set({ activeTabId: existing.id })
      get().save()
      return
    }
    const tab: Tab = {
      id: uid(),
      request: { ...request },
      collectionId,
      workspaceId,
      dirty: false,
      response: null,
      loading: false,
      preview,
    }
    set((s) => {
      const replace = preview ? s.tabs.find(t => t.preview && belongsToWorkspace(t, workspaceId) && !t.dirty && !t.loading && !t.pinned && !s.detachedTabIds[t.id]) : undefined
      const tabs = replace ? s.tabs.map(t => t.id === replace.id ? tab : t) : [...s.tabs, tab]
      return { tabs, activeTabId: tab.id, viewStateByTabId: retainViewStates(s.viewStateByTabId, tabs) }
    })
    get().save()
  },

  closeTab: (id) => {
    set((s) => {
      const closing = s.tabs.find((t) => t.id === id)
      if (closing && !canCloseTab(closing)) return s
      const filtered = s.tabs.filter((t) => t.id !== id)
      let activeTabId = s.activeTabId
      if (activeTabId === id) {
        const visibleTabs = s.tabs.filter((tab) => belongsToWorkspace(tab))
        const idx = visibleTabs.findIndex((t) => t.id === id)
        const remainingVisibleTabs = filtered.filter((tab) => belongsToWorkspace(tab))
        activeTabId = remainingVisibleTabs[Math.min(idx, remainingVisibleTabs.length - 1)]?.id ?? null
      }
      return { tabs: filtered, activeTabId }
    })
    set((s) => ({ viewStateByTabId: retainViewStates(s.viewStateByTabId, s.tabs) }))
    get().save()
  },

  closeRequestTabs: (requestId) => {
    set((s) => {
      const tabs = s.tabs.filter((tab) => tab.request.id !== requestId || !canCloseTab(tab))
      const activeTabId = tabs.some((tab) => tab.id === s.activeTabId)
        ? s.activeTabId
        : tabs.find((tab) => belongsToWorkspace(tab))?.id ?? null
      return {
        tabs,
        activeTabId,
        viewStateByTabId: retainViewStates(s.viewStateByTabId, tabs),
      }
    })
    get().save()
  },

  renameRequestTabs: (requestId, name) => {
    set((s) => ({
      tabs: s.tabs.map((tab) => (
        tab.request.id === requestId ? { ...tab, preview: false, request: { ...tab.request, name } } : tab
      )),
    }))
    get().save()
  },

  closeTabsToRight: (id, scope) => {
    set((s) => {
      const inScope = (tab: Tab) => belongsToWorkspace(tab) && (!scope || scope(tab))
      const workspaceTabs = s.tabs.filter(inScope)
      const idx = workspaceTabs.findIndex((t) => t.id === id)
      if (idx === -1) return s
      const removeIds = new Set(workspaceTabs.slice(idx + 1).filter(canCloseTab).map((tab) => tab.id))
      const filtered = s.tabs.filter((tab) => !removeIds.has(tab.id))
      const activeTabStillExists = filtered.some((t) => t.id === s.activeTabId)
      const remainingWorkspaceTabs = filtered.filter(inScope)
      return {
        tabs: filtered,
        activeTabId: activeTabStillExists ? s.activeTabId : remainingWorkspaceTabs[remainingWorkspaceTabs.length - 1]?.id ?? null,
        viewStateByTabId: retainViewStates(s.viewStateByTabId, filtered),
      }
    })
    get().save()
  },

  closeTabsToLeft: (id, scope) => {
    set((s) => {
      const inScope = (tab: Tab) => belongsToWorkspace(tab) && (!scope || scope(tab))
      const workspaceTabs = s.tabs.filter(inScope)
      const idx = workspaceTabs.findIndex((t) => t.id === id)
      if (idx === -1) return s
      const removeIds = new Set(workspaceTabs.slice(0, idx).filter(canCloseTab).map((tab) => tab.id))
      const filtered = s.tabs.filter((tab) => !removeIds.has(tab.id))
      const activeTabStillExists = filtered.some((t) => t.id === s.activeTabId)
      return {
        tabs: filtered,
        activeTabId: activeTabStillExists ? s.activeTabId : filtered.find(inScope)?.id ?? null,
        viewStateByTabId: retainViewStates(s.viewStateByTabId, filtered),
      }
    })
    get().save()
  },

  closeAllTabs: (scope) => {
    set((s) => {
      const inScope = (tab: Tab) => belongsToWorkspace(tab) && (!scope || scope(tab))
      const removeIds = new Set(s.tabs.filter(inScope).filter(canCloseTab).map((tab) => tab.id))
      const filtered = s.tabs.filter((tab) => !removeIds.has(tab.id))
      const activeTabStillExists = filtered.some((t) => t.id === s.activeTabId)
      return {
        tabs: filtered,
        activeTabId: activeTabStillExists ? s.activeTabId : filtered.find(inScope)?.id ?? null,
        viewStateByTabId: retainViewStates(s.viewStateByTabId, filtered),
      }
    })
    get().save()
  },

  reorderTab: (fromId, toId, position) => {
    if (fromId === toId) return
    set((s) => {
      const moving = s.tabs.find((tab) => tab.id === fromId)
      if (!moving || !s.tabs.some((tab) => tab.id === toId)) return s
      const reordered = s.tabs.filter((tab) => tab.id !== fromId)
      const targetIndex = reordered.findIndex((tab) => tab.id === toId)
      const insertIndex = targetIndex + (position === 'after' ? 1 : 0)
      reordered.splice(insertIndex, 0, moving)
      return { tabs: reordered }
    })
    get().save()
  },

  setActiveTab: (id) => {
    set({ activeTabId: id })
    get().save()
  },

  newTab: (method) => {
    const effectiveMethod = method ?? (useSettingsStore.getState().settings.requests.defaultHttpMethod as HttpMethod) ?? 'GET'
    const request = blankRequest(effectiveMethod)
    const requestSettings = useSettingsStore.getState().settings.requests
    request.timeout = requestSettings.defaultTimeoutMs
    request.followRedirects = requestSettings.followRedirects
    const tab: Tab = {
      id: uid(),
      request,
      workspaceId: activeWorkspaceId(),
      dirty: false,
      response: null,
      loading: false,
    }
    set((s) => ({ tabs: [...s.tabs, tab], activeTabId: tab.id }))
    get().save()
  },

  // Focus an existing tab for this tool rather than stacking duplicates: the
  // panels are single-instance (one JSON Studio, one API Docs), so a second
  // "open in new tab" should bring you back to the one you already have.
  openToolTab: (tool) => {
    const existing = get().tabs.find((t) => t.tool === tool)
    if (existing) {
      set({ activeTabId: existing.id })
      get().save()
      return
    }
    const request = blankRequest('GET')
    request.name = TOOL_TAB_LABELS[tool]
    const tab: Tab = {
      id: uid(),
      tool,
      request,
      workspaceId: activeWorkspaceId(),
      dirty: false,
      response: null,
      loading: false,
    }
    set((s) => ({ tabs: [...s.tabs, tab], activeTabId: tab.id }))
    get().save()
  },

  openPerformanceTab: (request, collectionId) => {
    const existing = get().tabs.find((t) => t.tool === 'performance' && t.request.id === request.id)
    if (existing) {
      // Refresh scripts from the API tab while retaining lab-only headers.
      set(state => ({
        activeTabId: existing.id,
        tabs: state.tabs.map(tab => tab.id === existing.id
          ? { ...tab, request: { ...tab.request, scripts: structuredClone(request.scripts) } }
          : tab),
      }))
      get().save()
      return
    }
    // A copy: headers changed in the lab (Header Manager) never touch the saved request.
    const tab: Tab = {
      id: uid(),
      tool: 'performance',
      request: structuredClone(request),
      collectionId,
      workspaceId: activeWorkspaceId(),
      dirty: false,
      response: null,
      loading: false,
    }
    set((s) => ({ tabs: [...s.tabs, tab], activeTabId: tab.id }))
    get().save()
  },

  duplicateTab: (id) => {
    const src = get().tabs.find((t) => t.id === id)
    if (!src) return
    const newRequest = {
      ...src.request,
      id: uid(),
      name: src.request.name ? `${src.request.name} (Copy)` : 'Copy',
    }
    const newTab: Tab = {
      id: uid(),
      request: newRequest,
      collectionId: src.collectionId,
      workspaceId: src.workspaceId ?? activeWorkspaceId(),
      dirty: true,
      response: null,
      loading: false,
    }
    const idx = get().tabs.findIndex((t) => t.id === id)
    set((s) => {
      const updated = [...s.tabs]
      updated.splice(idx + 1, 0, newTab)
      return { tabs: updated, activeTabId: newTab.id }
    })
    get().save()
  },

  togglePinned: (id) => {
    set((s) => ({
      tabs: s.tabs.map((tab) => (tab.id === id ? { ...tab, pinned: !tab.pinned, preview: false } : tab)),
    }))
    get().save()
  },

  updateRequest: (tabId, request) => {
    set((s) => ({
      tabs: s.tabs.map((t) => (t.id === tabId ? { ...t, request, dirty: true, preview: false } : t)),
    }))
    get().save()
  },

  setLoading: (tabId, loading) => {
    set((s) => ({
      tabs: s.tabs.map((t) => (t.id === tabId ? { ...t, loading, preview: loading ? false : t.preview } : t)),
    }))
    get().save()
  },

  setResponse: (tabId, response) => {
    if (response) recordDailyRequest(!!response.error || response.status >= 400)
    set((s) => {
      const tab = s.tabs.find((current) => current.id === tabId)
      const entry: RequestHistoryEntry | null = response && tab && shouldSaveResponses()
        ? {
            id: uid(),
            recordedAt: new Date().toISOString(),
            request: cloneForHistory(tab.request),
            response: cloneForHistory(response),
          }
        : null
      return {
        tabs: s.tabs.map((current) => (current.id === tabId ? { ...current, response, loading: false } : current)),
        responseHistory: entry
          ? trimHistory([entry, ...s.responseHistory])
          : s.responseHistory,
      }
    })
    get().save()
  },

  openHistoryEntry: (entryId) => {
    const entry = get().responseHistory.find((candidate) => candidate.id === entryId)
    if (!entry?.request) return
    const request = cloneForHistory(entry.request)
    request.id = uid()
    const tab: Tab = {
      id: uid(),
      request,
      workspaceId: activeWorkspaceId(),
      dirty: false,
      response: cloneForHistory(entry.response),
      loading: false,
    }
    set((s) => ({ tabs: [...s.tabs, tab], activeTabId: tab.id }))
    get().save()
  },

  removeHistoryEntry: (entryId) => {
    set((s) => ({ responseHistory: s.responseHistory.filter((entry) => entry.id !== entryId) }))
    get().save()
  },

  clearResponseHistory: () => {
    set({ responseHistory: [] })
    get().save()
  },

  markClean: (tabId) => {
    set((s) => ({
      tabs: s.tabs.map((t) => (t.id === tabId ? { ...t, dirty: false } : t)),
    }))
    get().save()
  },

  getViewState: (tabId) => get().viewStateByTabId[tabId] ?? defaultViewState(),

  updateViewState: (tabId, patch) => {
    set((s) => ({
      viewStateByTabId: {
        ...s.viewStateByTabId,
        [tabId]: { ...(s.viewStateByTabId[tabId] ?? defaultViewState()), ...patch },
      },
    }))
  },

  setDetached: (tabId, detached) => {
    set((s) => {
      const detachedTabIds = { ...s.detachedTabIds }
      if (detached) detachedTabIds[tabId] = true
      else delete detachedTabIds[tabId]
      return { detachedTabIds, tabs: detached ? s.tabs.map(tab => tab.id === tabId ? { ...tab, preview: false } : tab) : s.tabs }
    })
  },

  replaceTabSnapshot: (tab, viewState) => {
    set((s) => ({
      tabs: s.tabs.some((candidate) => candidate.id === tab.id)
        ? s.tabs.map((candidate) => candidate.id === tab.id ? tab : candidate)
        : [...s.tabs, tab],
      viewStateByTabId: viewState
        ? { ...s.viewStateByTabId, [tab.id]: viewState }
        : s.viewStateByTabId,
    }))
    get().save()
  },
}))
