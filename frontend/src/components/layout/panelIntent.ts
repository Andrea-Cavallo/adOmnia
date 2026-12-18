import type { RailItem } from '@/stores/app'
import { markStartup } from '@/lib/startupPerformance'

// Share the in-flight import with React.lazy. A failed speculative fetch must be retryable.
export function cachedImport<T>(load: () => Promise<T>) {
  let pending: Promise<T> | undefined
  return () => pending ??= load().catch(error => {
    pending = undefined
    throw error
  })
}

export const panelLoaders = {
  collections: cachedImport(() => {
    markStartup('startup:workspace-bundle-requested')
    return import('@/components/layout/MainArea').then(module => {
      markStartup('startup:workspace-bundle-loaded')
      return { default: module.RequestWorkspace }
    })
  }),
  welcome: cachedImport(() => import('@/components/layout/WelcomePanel').then(m => ({ default: m.WelcomePanel }))),
  broker: cachedImport(() => import('@/components/kafka/BrokerStudioPanel').then(m => ({ default: m.BrokerStudioPanel }))),
  database: cachedImport(() => import('@/components/database/DatabasePanel').then(m => ({ default: m.DatabasePanel }))),
  codestudio: cachedImport(() => import('@/components/code-studio/CodeStudioPanel').then(m => ({ default: m.CodeStudioPanel }))),
  history: cachedImport(() => import('@/components/history/RequestHistoryPanel').then(m => ({ default: m.RequestHistoryPanel }))),
}

const timers = new WeakMap<EventTarget, ReturnType<typeof setTimeout>>()

function cancel({ currentTarget }: { currentTarget: EventTarget }) {
  clearTimeout(timers.get(currentTarget))
  timers.delete(currentTarget)
}

// Ignore pointer travel across the rail and rapid keyboard traversal.
export function panelIntent(rail?: RailItem) {
  if (!rail || !Object.prototype.hasOwnProperty.call(panelLoaders, rail)) return {}
  const load = panelLoaders[rail as keyof typeof panelLoaders]
  function schedule({ currentTarget }: { currentTarget: HTMLElement }) {
    cancel({ currentTarget })
    timers.set(currentTarget, setTimeout(() => {
      timers.delete(currentTarget)
      if (currentTarget.isConnected) void load().catch(() => undefined)
    }, 90))
  }
  return { onPointerEnter: schedule, onPointerLeave: cancel, onFocus: schedule, onBlur: cancel, onPointerDown: cancel }
}
