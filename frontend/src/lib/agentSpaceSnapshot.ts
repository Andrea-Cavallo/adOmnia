// What a named session remembers of the app: open requests, filters, environment, module and IDE files.
// Restoring only fills the stores: it sends no request and runs no query.
import { exportSessionView, importSessionView } from '@/lib/sessionViewState'
import { useModuleEpochStore } from '@/lib/moduleRouting'
import { normalizeRailItem } from '@/lib/navigation'
import { safeStorageGet, safeStoragePut } from '@/lib/wailsStorage'
import type { RequestItem, Tab } from '@/lib/types'
import { useAppStore } from '@/stores/app'
import { useCollectionsStore } from '@/stores/collections'
import { useEnvironmentsStore } from '@/stores/environments'
import { useTabsStore, type TabViewState } from '@/stores/tabs'

const REDACTED = '***REDACTED***'

interface Snapshot {
  version: 1
  tabs: Tab[]
  activeTabId: string | null
  views: Record<string, TabViewState>
  environmentId: string | null
  rail: string
  filters: Record<string, unknown>
  /** Query tabs, connection and row limit of Database Studio: text only, no result. */
  database?: unknown
  code: { root: string; files: string[]; active: string } | null
}

export interface RestoreReport { missing: string[] }

/** Puts back the secrets the saved copy does not hold, from the same request in this app; else empty. */
export function refillSecrets<T>(saved: T, live: unknown): T {
  if (saved === REDACTED) return (typeof live === 'string' ? live : '') as T
  if (Array.isArray(saved)) {
    const source = Array.isArray(live) ? live : []
    return saved.map((item, index) => {
      const same = source[index] as { key?: unknown } | undefined
      const matches = (item as { key?: unknown } | null)?.key === same?.key
      return refillSecrets(item as unknown, matches ? same : undefined)
    }) as T
  }
  if (saved && typeof saved === 'object') {
    const source = (live && typeof live === 'object' ? live : {}) as Record<string, unknown>
    return Object.fromEntries(Object.entries(saved).map(([key, value]) => [key, refillSecrets(value as unknown, source[key])])) as T
  }
  return saved
}

// The store and keys of Database Studio, repeated here so that its module stays out of this one.
const DATABASE_BUCKET = 'database'
const DATABASE_WORKSPACE = 'query-workspace-v1'

async function captureDatabase(): Promise<unknown> {
  try { return JSON.parse(await safeStorageGet(DATABASE_BUCKET, DATABASE_WORKSPACE) || 'null') as unknown } catch { return null }
}

async function captureCode(): Promise<Snapshot['code']> {
  const { useCodeStudioStore } = await import('@/stores/codeStudio')
  const state = useCodeStudioStore.getState()
  const session = state.sessions.find((item) => item.id === state.activeSessionId)
  if (!session) return null
  const open = state.documents.map((item) => item.document).filter((item) => item.sessionId === session.id)
  const active = open.find((item) => item.id === state.activeDocumentBySession[session.id])
  return { root: session.project.rootPath, files: open.map((item) => item.relativePath), active: active?.relativePath ?? '' }
}

export async function captureSnapshot(): Promise<string> {
  const { tabs, activeTabId, viewStateByTabId } = useTabsStore.getState()
  const snapshot: Snapshot = {
    version: 1,
    tabs: tabs.map((tab) => ({ ...tab, response: null, loading: false })),
    activeTabId,
    views: viewStateByTabId,
    environmentId: useEnvironmentsStore.getState().activeEnvId,
    rail: useAppStore.getState().activeRail,
    filters: exportSessionView(),
    database: await captureDatabase(),
    code: await captureCode(),
  }
  return JSON.stringify(snapshot)
}

export async function restoreSnapshot(state: string): Promise<RestoreReport> {
  const missing: string[] = []
  if (!state) return { missing }
  const saved = JSON.parse(state) as Snapshot
  const collections = useCollectionsStore.getState()
  collections.hydrateNow()
  const before = useTabsStore.getState().tabs
  const tabs = saved.tabs.map((tab) => {
    const live: RequestItem | undefined = before.find((item) => item.id === tab.id)?.request ?? collections.hydratedRequest(tab.request.id) ?? undefined
    return { ...tab, request: refillSecrets(tab.request, live), response: null, loading: false }
  })
  useTabsStore.setState({ tabs, activeTabId: tabs.some((tab) => tab.id === saved.activeTabId) ? saved.activeTabId : tabs[0]?.id ?? null, viewStateByTabId: saved.views ?? {} })
  useTabsStore.getState().save()
  importSessionView(saved.filters ?? {})
  if (saved.database) {
    await safeStoragePut(DATABASE_BUCKET, DATABASE_WORKSPACE, JSON.stringify(saved.database))
    useModuleEpochStore.getState().bump('database') // a panel already open reads its tabs again
  }
  const environments = useEnvironmentsStore.getState()
  if (saved.environmentId) {
    if (environments.environments.some((item) => item.id === saved.environmentId)) environments.setActiveEnv(saved.environmentId)
    else missing.push('environment')
  }
  if (saved.code?.root) {
    try { await restoreCode(saved.code) } catch { missing.push(saved.code.root) }
  }
  return { missing }
}

async function restoreCode(code: NonNullable<Snapshot['code']>): Promise<void> {
  const { useCodeStudioStore } = await import('@/stores/codeStudio')
  const studio = () => useCodeStudioStore.getState()
  // ponytail: only a project already open here gets its files back; opening one may start its language
  // server, which stays the user's choice in Code Studio.
  const session = studio().sessions.find((item) => item.project.rootPath === code.root)
  if (!session) throw new Error('project not open')
  await studio().selectSession(session.id)
  for (const file of [...code.files.filter((item) => item !== code.active), code.active]) {
    if (file) await studio().openDocument(file)
  }
}

/** The module the session was left on. */
export function snapshotRail(state: string) {
  try { return normalizeRailItem((JSON.parse(state) as Snapshot).rail) } catch { return null }
}
